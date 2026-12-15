package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ryanzhangtianran/Connaio/internal/core"
	"github.com/ryanzhangtianran/Connaio/internal/daemon"
	"github.com/ryanzhangtianran/Connaio/internal/profile"
	"github.com/ryanzhangtianran/Connaio/internal/run"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type Traffic struct {
	Up   int64 `json:"up"`
	Down int64 `json:"down"`
}

type Status struct {
	Running bool   `json:"running"`
	Version string `json:"version"`
	Error   string `json:"error"`
}

type Proxy struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	Delay int    `json:"delay"` // ms of the last test, 0 if untested or failed
}

type Group struct {
	Name    string            `json:"name"`
	Type    string            `json:"type"`
	Now     string            `json:"now"`
	All     []Proxy           `json:"all"`
	Default string            `json:"default,omitempty"` // Subnet: the member when no rule matches
	Rules   map[string]string `json:"rules,omitempty"`   // Subnet: "SSID:…", "ROUTER:…", CIDR, "TYPE:…" -> member
}

func init() {
	application.RegisterEvent[Traffic]("traffic")
	application.RegisterEvent[Status]("status")
	application.RegisterEvent[string]("mode")
}

// emit sends an event to the frontend; a no-op without a running app (tests).
func init() {
	application.RegisterEvent[Event]("event")
	application.RegisterEvent[string]("navigate") // page key the window should show, e.g. from the menu bar
}

// Event is something worth telling the user, listed under the sidebar's events popover.
type Event struct {
	Time  string `json:"time"`  // 2026/10/8 19:27:19
	Level string `json:"level"` // info, warning or error
	Text  string `json:"text"`
}

var eventLog struct {
	sync.Mutex
	list []Event // newest last, at most 50
}

// notify logs an event and adds it to the window's event list.
func notify(level, format string, args ...any) {
	e := Event{Time: time.Now().Format("2006/1/2 15:04:05"), Level: level, Text: fmt.Sprintf(format, args...)}
	eventLog.Lock()
	if n := len(eventLog.list); n > 0 && eventLog.list[n-1].Level == level && eventLog.list[n-1].Text == e.Text {
		eventLog.Unlock()
		return // the same thing again, e.g. a poll failing every few seconds while the core is down
	}
	log.Printf("%s: %s", level, e.Text)
	eventLog.list = append(eventLog.list[max(0, len(eventLog.list)-49):], e)
	eventLog.Unlock()
	emit("event", e)
}

func (s *CoreService) Events() []Event {
	eventLog.Lock()
	defer eventLog.Unlock()
	return slices.Clone(eventLog.list)
}

func (s *CoreService) ClearEvents() {
	eventLog.Lock()
	eventLog.list = nil
	eventLog.Unlock()
}

// recent keeps what the window shows from before it opened, as closing the window frees its page.
var recent struct {
	sync.Mutex
	Recent
}

// Recent is the core's latest log lines, the traffic of the last minute and the traffic since the
// app started.
type Recent struct {
	Logs    []LogLine `json:"logs"`    // newest last, at most 500 (store.ts LOG_LINES)
	Traffic []Traffic `json:"traffic"` // one a second, newest last, at most 60 (store.ts HISTORY)
	Session Traffic   `json:"session"`
}

func (s *CoreService) Recent() Recent {
	recent.Lock()
	defer recent.Unlock()
	return Recent{slices.Clone(recent.Logs), slices.Clone(recent.Traffic), recent.Session}
}

func (s *CoreService) ClearLogs() {
	recent.Lock()
	recent.Logs = nil
	recent.Unlock()
}

func keepLog(l LogLine) {
	recent.Lock()
	recent.Logs = append(recent.Logs[max(0, len(recent.Logs)-499):], l)
	recent.Unlock()
}

func keepTraffic(t Traffic) {
	recent.Lock()
	recent.Traffic = append(recent.Traffic[max(0, len(recent.Traffic)-59):], t)
	recent.Session.Up += t.Up
	recent.Session.Down += t.Down
	recent.Unlock()
}

func emit(name string, data any) {
	if app := application.Get(); app != nil {
		app.Event.Emit(name, data)
	}
}

// CoreService owns the connaio-core child process and exposes its API to the frontend.
type CoreService struct {
	core      *core.Core
	store     *profile.Store // for per-proxy metadata such as test-url
	monitor   connectionMonitor
	cancel    context.CancelFunc
	settings  *settingsFile // the 服务状态 card's sites
	onReady   func() error  // pushes the GUI's config once a core answers
	onTraffic func(Traffic) // menu bar speed
	onMode    func(string)  // menu bar mode radio

	mu     sync.Mutex
	status Status

	netMu   sync.Mutex // networkName's cache
	netName string
	netAt   time.Time

	latMu sync.Mutex // Latency's cache, and its one-at-a-time measurement
	lat   Latency
	latAt time.Time

	coreMem atomic.Int64 // the core's last report on its /memory stream, see Memory
}

// restarting counts GUI-initiated core restarts in progress (Restart, moving onto the daemon): the
// traffic stream breaks during one, and must not push the config a second time when it is back.
var restarting atomic.Int32

func (s *CoreService) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	// Wails owns the single-instance UI. Keep the core lease until shutdown has
	// finished too, including when the window is already gone during a relaunch.
	if err := s.core.BeginSession(ctx); err != nil {
		return err
	}
	ctx, s.cancel = context.WithCancel(ctx)
	go func() { // start in the background so the window shows right away
		// the streams retry on their own, so they run whatever the first start does: a core that
		// comes up later (a restart, the crash recovery in streamTraffic) is picked up by them
		go s.streamLogs(ctx)
		go s.monitor.sample(ctx, s.fetchConnections)
		go s.streamMemory(ctx)
		// An installed service may still be starting or applying the previous
		// session's idle config. A timeout is not evidence its ports are free.
		var err error
		for {
			err = s.connect(ctx)
			if ctx.Err() != nil {
				return
			}
			if err == nil || headless || !daemon.Installed() {
				break
			}
			s.setStatus(Status{Error: err.Error() + "，正在重连"})
			notify("warning", "%v，正在重连；可手动重启内核", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
		}
		if err == nil {
			err = coreStage("加载用户配置", s.onReady)
		}
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			s.setStatus(Status{Error: err.Error()})
			notify("error", "内核启动失败：%v", err)
		} else {
			s.announce(ctx)
		}
		if !headless && err == nil {
			go s.updateDaemon(ctx)
		}
		s.streamTraffic(ctx)
	}()
	return nil
}

// connect chooses exactly one owner for the proxy listeners, including on crash recovery.
func (s *CoreService) connect(ctx context.Context) error {
	if !headless && daemon.Installed() {
		return coreStage("连接 root 内核", func() error { return s.core.Attach(ctx, daemon.Socket, daemon.LogPath) })
	}
	return coreStage("启动内置内核", func() error { return s.core.Start(ctx) })
}

func coreStage(name string, run func() error) error {
	start := time.Now()
	err := run()
	log.Printf("内核：%s（%v）: %v", name, time.Since(start).Round(time.Millisecond), err)
	if err != nil {
		return fmt.Errorf("%s失败：%w", name, err)
	}
	return nil
}

// markRunning records the core as running, with its version.
func (s *CoreService) markRunning(ctx context.Context) core.Info {
	info, _ := s.core.Version(ctx)
	s.setStatus(Status{Running: true, Version: info.Version})
	return info
}

// announce marks the core running and tells the user, with the warnings a fresh core brings.
func (s *CoreService) announce(ctx context.Context) {
	info := s.markRunning(ctx)
	notify("info", "内核已启动（%s）", info.Version)
	if info.API < core.API {
		notify("warning", "内核接口版本为 %d，App 需要 %d：部分功能不可用，请用新版 connaio-core 重新打包", info.API, core.API)
	}
	if w := s.portWarning(); w != "" {
		notify("warning", "%s", w)
	}
	if mode, err := s.Mode(); err == nil {
		s.modeChanged(mode)
	}
}

// portWarning reports listeners (e.g. mixed-port) the core could not open because another program,
// such as another proxy app, holds the port.
func (s *CoreService) portWarning() string {
	errs := s.core.BindErrors()
	if len(errs) == 0 {
		return ""
	}
	var ports []string
	for _, e := range errs {
		if m := bindPort.FindStringSubmatch(e); m != nil {
			ports = append(ports, m[1])
		}
	}
	if len(ports) == 0 {
		return "代理端口已被其他程序占用"
	}
	return "端口 " + strings.Join(ports, "、") + " 已被其他程序占用，未能监听"
}

var bindPort = regexp.MustCompile(`:(\d+): bind`)

// ServiceShutdown stops the child core, or puts the daemon back on its boot config so it doesn't
// keep capturing traffic (TUN) while the GUI is gone.
func (s *CoreService) ServiceShutdown() error {
	if s.cancel != nil {
		s.cancel()
	}
	if err := s.monitor.ledger.save(); err != nil {
		log.Printf("save traffic: %v", err)
	}
	return coreStage("释放内核监听和 TUN", func() error {
		return s.core.Shutdown([]byte(daemon.BootConfig))
	})
}

func (s *CoreService) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

func (s *CoreService) setStatus(st Status) {
	s.mu.Lock()
	s.status = st
	s.mu.Unlock()
	emit("status", st)
}

// Mode is the outbound mode: rule, global or direct.
func (s *CoreService) Mode() (string, error) {
	var cfg struct {
		Mode string `json:"mode"`
	}
	err := s.core.Do(context.Background(), http.MethodGet, "/configs", nil, &cfg)
	return cfg.Mode, err
}

func (s *CoreService) SetMode(mode string) error {
	if err := s.core.Do(context.Background(), http.MethodPatch, "/configs", map[string]string{"mode": mode}, nil); err != nil {
		return err
	}
	s.modeChanged(mode)
	return nil
}

func (s *CoreService) modeChanged(mode string) {
	if s.onMode != nil {
		s.onMode(mode)
	}
	emit("mode", mode)
}

// Groups lists proxy groups in config order (GLOBAL's member order), GLOBAL last.
func (s *CoreService) Groups() ([]Group, error) {
	var resp struct {
		Proxies map[string]struct {
			Type    string            `json:"type"`
			Now     string            `json:"now"`
			All     []string          `json:"all"`
			Default string            `json:"default"`
			Rules   map[string]string `json:"rules"`
			History []struct {
				Delay int `json:"delay"`
			} `json:"history"`
		} `json:"proxies"`
	}
	if err := s.core.Do(context.Background(), http.MethodGet, "/proxies", nil, &resp); err != nil {
		return nil, err
	}
	custom := s.proxyTestURLs()
	toGroup := func(name string) (Group, bool) {
		p, ok := resp.Proxies[name]
		if !ok || len(p.All) == 0 {
			return Group{}, false
		}
		g := Group{Name: name, Type: p.Type, Now: p.Now, Default: p.Default, Rules: p.Rules}
		for _, member := range p.All {
			if member == profile.TunnelDirect { // the config's own, in GLOBAL only: not one to pick
				continue
			}
			m := resp.Proxies[member]
			delay := 0
			if n := len(m.History); n > 0 {
				delay = m.History[n-1].Delay
			}
			if v, ok := tailscaleLatency.Load(member); ok && m.Type == "Tailscale" && custom[member] == "" { // measured by ping unless a custom test-url is set
				delay = v.(int)
			}
			g.All = append(g.All, Proxy{Name: member, Type: m.Type, Delay: delay})
		}
		return g, true
	}
	var groups []Group
	listed := map[string]bool{"GLOBAL": true}
	for _, name := range resp.Proxies["GLOBAL"].All {
		if g, ok := toGroup(name); ok && !listed[name] {
			groups = append(groups, g)
			listed[name] = true
		}
	}
	// a profile's own GLOBAL needn't list every group (the core builds one only without it): the rest by name
	for _, name := range slices.Sorted(maps.Keys(resp.Proxies)) {
		if g, ok := toGroup(name); ok && !listed[name] {
			groups = append(groups, g)
		}
	}
	if g, ok := toGroup("GLOBAL"); ok {
		groups = append(groups, g)
	}
	return groups, nil
}

// shownPolicy is a policy as the GUI shows it: profile.TunnelDirect, the config's own, is DIRECT.
func shownPolicy(name string) string {
	if name == profile.TunnelDirect {
		return "DIRECT"
	}
	return name
}

// ProxyNames lists every node and group a member list or dialer-proxy can name (GLOBAL excluded).
func (s *CoreService) ProxyNames() ([]string, error) {
	groups, err := s.Groups()
	if err != nil {
		return nil, err
	}
	var names []string
	seen := map[string]bool{"GLOBAL": true}
	add := func(n string) {
		if !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	for _, g := range groups {
		add(g.Name)
		for _, p := range g.All {
			add(p.Name)
		}
	}
	return names, nil
}

// TestProxy measures one proxy and returns its delay in ms, 0 when it fails: the page tests every
// node, and an error from a bound call is listed as an event (MarshalError).
func (s *CoreService) TestProxy(name string) (int, error) {
	d, _, _ := s.testProxy(context.Background(), name)
	return d, nil
}

func (s *CoreService) testProxy(ctx context.Context, name string) (int, string, error) {
	var p struct {
		Type string `json:"type"`
		Now  string `json:"now"`
	}
	_ = s.core.Do(ctx, http.MethodGet, "/proxies/"+url.PathEscape(name), nil, &p)
	target, targetType := name, p.Type
	if p.Now != "" { // a group (e.g. from ProxyDiagnose): follow to its current exit node
		target = s.exitOf(name)
		var leaf struct {
			Type string `json:"type"`
		}
		if s.core.Do(ctx, http.MethodGet, "/proxies/"+url.PathEscape(target), nil, &leaf) == nil {
			targetType = leaf.Type
		}
	}
	custom := s.proxyTestURLs()
	if targetType == "Tailscale" && custom[target] == "" {
		d, err := measureTailscale(s.core, target)
		return d, "", err
	}
	u := testURLFor(target, targetType, custom)
	d, err := s.delay(ctx, name, u)
	return d, u, err
}

// cleanTestURL checks a node's custom test-url: "" means the node's default; anything else must be
// an http or https URL with a host.
func cleanTestURL(u string) (string, error) {
	if u = strings.TrimSpace(u); u == "" {
		return "", nil
	}
	p, err := url.Parse(u)
	if err != nil || (p.Scheme != "http" && p.Scheme != "https") || p.Host == "" {
		return "", errors.New("测速地址须为 http 或 https 地址")
	}
	return u, nil
}

// proxyTestURLs reads each proxy's custom test-url from the merged config (cached by mtime).
func (s *CoreService) proxyTestURLs() map[string]string {
	if s.store == nil {
		return nil
	}
	v, err := s.store.Value(false, []string{"proxies"})
	if err != nil {
		return nil
	}
	list, _ := v.([]any)
	urls := map[string]string{}
	for _, x := range list {
		m, _ := x.(map[string]any)
		name, _ := m["name"].(string)
		raw, _ := m["test-url"].(string)
		if name == "" || raw == "" {
			continue
		}
		if u, err := cleanTestURL(raw); err == nil && u != "" {
			urls[name] = u
		}
	}
	return urls
}

// vpnTestURL is what a VPN node is measured against unless it sets its own test-url: behind a
// campus gateway in mainland China gstatic never answers, while a mainland 204 page answers on either side.
const vpnTestURL = "http://connect.rom.miui.com/generate_204"

// vpnNode says whether a node of the core's type is a VPN, measured against vpnTestURL by default.
func vpnNode(coreType string) bool {
	return slices.Contains([]string{"EasyConnect", "Ruijie", "WireGuard", "OpenVPN", "Tailscale"}, coreType)
}

// builtinNode says whether a core proxy type is a built-in target (DIRECT, REJECT, etc.), not a
// proxy node to probe in TestGroup.
func builtinNode(coreType string) bool {
	return slices.Contains([]string{"Direct", "Reject", "RejectDrop", "Compatible", "Pass", "Dns"}, coreType)
}

// testURLFor picks the test URL for a node: its own custom test-url, else vpnTestURL for VPN nodes,
// else defaultTestURL.
func testURLFor(name, coreType string, custom map[string]string) string {
	if u := custom[name]; u != "" {
		return u
	}
	if vpnNode(coreType) {
		return vpnTestURL
	}
	return defaultTestURL
}

func (s *CoreService) delay(ctx context.Context, name, u string) (int, error) {
	var d struct {
		Delay int `json:"delay"`
	}
	q := url.Values{"url": {u}, "timeout": {"5000"}}
	err := s.core.Do(ctx, http.MethodGet, "/proxies/"+url.PathEscape(name)+"/delay?"+q.Encode(), nil, &d)
	return d.Delay, err
}

func (s *CoreService) Select(group, proxy string) error {
	return s.core.Do(context.Background(), http.MethodPut, "/proxies/"+url.PathEscape(group), map[string]string{"name": proxy}, nil)
}

// TestGroup measures every member of group and returns name -> delay in ms (missing = failed).
// Members with a custom test-url and VPN members are measured against their own URL. The members
// that fail are measured again, twice, 3s apart: just after the app starts, while the core rebuilds
// the TUN under the config it was just given, every test can fail at once, and the page's tiles
// would stay blank until clicked.
func (s *CoreService) TestGroup(group string) (map[string]int, error) {
	ctx := context.Background()
	var resp struct {
		Proxies map[string]struct {
			Type string   `json:"type"`
			Now  string   `json:"now"`
			All  []string `json:"all"`
		} `json:"proxies"`
	}
	if err := s.core.Do(ctx, http.MethodGet, "/proxies", nil, &resp); err != nil {
		return map[string]int{}, err
	}
	g, ok := resp.Proxies[group]
	if !ok || len(g.All) == 0 {
		q := url.Values{"url": {defaultTestURL}, "timeout": {"5000"}}
		delays := map[string]int{}
		return delays, s.core.Do(ctx, http.MethodGet, "/group/"+url.PathEscape(group)+"/delay?"+q.Encode(), nil, &delays)
	}

	custom := s.proxyTestURLs()
	leafOf := func(name string) (string, string) {
		cur := name
		for range 10 {
			p := resp.Proxies[cur]
			if len(p.All) == 0 || p.Now == "" {
				return cur, p.Type
			}
			cur = p.Now
		}
		return cur, resp.Proxies[cur].Type
	}
	isSpecial := func(m string) bool {
		leaf, t := leafOf(m)
		return custom[leaf] != "" || vpnNode(t)
	}

	testMembers := func(members []string) map[string]int {
		out := map[string]int{}
		var mu sync.Mutex
		var wg sync.WaitGroup
		sem := make(chan struct{}, 16)
		for _, m := range members {
			wg.Go(func() {
				sem <- struct{}{}
				defer func() { <-sem }()
				leaf, t := leafOf(m)
				var d int
				var err error
				if t == "Tailscale" && custom[leaf] == "" {
					d, err = measureTailscale(s.core, leaf)
				} else {
					d, err = s.delay(ctx, m, testURLFor(leaf, t, custom))
				}
				if err == nil && d > 0 {
					mu.Lock()
					out[m] = d
					mu.Unlock()
				}
			})
		}
		wg.Wait()
		return out
	}

	var testable, specials []string
	for _, m := range g.All {
		if m == "DIRECT" || m == "REJECT" || m == "REJECT-DROP" || m == profile.TunnelDirect || builtinNode(resp.Proxies[m].Type) {
			continue
		}
		if _, t := leafOf(m); builtinNode(t) {
			continue
		}
		testable = append(testable, m)
		if isSpecial(m) {
			specials = append(specials, m)
		}
	}

	delays := map[string]int{}
	if g.Type == "Selector" && len(specials) > 0 {
		// Test every member in parallel against its own URL so custom-URL / VPN nodes are never
		// probed against defaultTestURL first.
		delays = testMembers(testable)
	} else {
		q := url.Values{"url": {defaultTestURL}, "timeout": {"5000"}}
		_ = s.core.Do(ctx, http.MethodGet, "/group/"+url.PathEscape(group)+"/delay?"+q.Encode(), nil, &delays)
		if len(specials) > 0 {
			for _, m := range specials {
				delete(delays, m)
			}
			maps.Copy(delays, testMembers(specials))
		}
	}

	for range 2 {
		var failed []string
		for _, m := range testable {
			if _, ok := delays[m]; !ok {
				failed = append(failed, m)
			}
		}
		if len(failed) == 0 {
			break
		}
		time.Sleep(3 * time.Second)
		maps.Copy(delays, testMembers(failed))
	}
	return delays, nil
}

// updateDaemon brings the root daemon up to the app's core after an update: it keeps running the
// one it started with until then. A daemon that runs a copy (Linux, Windows, and macOS's older
// LaunchDaemon) is installed again; one that runs the app's own core (macOS) is restarted when the
// versions differ, which carry the core's commit. It runs once the window is up and the old core
// attached, since an administrator prompt holds the main thread; the heartbeat below re-pushes the
// config to the new one.
func (s *CoreService) updateDaemon(parent context.Context) {
	if parent.Err() != nil {
		return
	}
	bin, err := core.Binary()
	if err != nil || !s.core.Daemon() {
		return
	}
	if daemon.Stale(bin) {
		if err := daemon.Install(bin); err != nil {
			notify("warning", "root 内核未更新，仍在运行旧版：%v", err)
		}
		return
	}
	if runtime.GOOS != "darwin" { // elsewhere the daemon runs a copy, replaced by Install when Stale
		return
	}
	out, err := run.Command(bin, "-v").Output() // "Mihomo Meta <version> darwin arm64 with …"
	f := strings.Fields(string(out))
	var running struct {
		Version string `json:"version"`
	}
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	if err != nil || len(f) < 3 || s.core.Do(ctx, http.MethodGet, "/version", nil, &running) != nil || running.Version == f[2] {
		return
	}
	if err := s.core.Do(ctx, http.MethodPost, "/restart", nil, nil); err != nil {
		notify("warning", "root 内核未更新，仍在运行旧版：%v", err)
	}
}

// streamTraffic forwards the core's per-second traffic to the frontend and menu bar, reconnecting on errors.
// The stream doubles as the core's heartbeat: when it breaks the core went away (a crash, launchd
// restarting the root daemon, an update), and a core that comes back runs its boot config, so the
// GUI's config is pushed again once the stream is back.
// A child core that has exited (a crash) is started again here, with backoff.
func (s *CoreService) streamTraffic(ctx context.Context) {
	warned, ours := false, false // ours: broken by a restart the GUI made, which applies the config itself
	s.retryStream(ctx, "traffic stream", "/traffic", func(line []byte) {
		var t Traffic
		if json.Unmarshal(line, &t) != nil {
			return
		}
		if s.onTraffic != nil {
			s.onTraffic(t)
		}
		keepTraffic(t)
		emit("traffic", t)
	}, func(error) {
		if restarting.Load() > 0 {
			ours = true
			return
		}
		// broken with no restart running: the GUI's restart didn't take (its caller applied nothing), or
		// this is a new break; either way the core that comes back needs the config
		ours = false
		if !warned { // a crashed child below is still started again
			warned = true
			notify("warning", "与内核的连接中断，正在重连")
		}
		// a daemon that is gone (an uninstall whose child core then failed to start) leaves a child to start
		if s.core.Exited() && (!s.core.Daemon() || !daemon.Installed()) {
			s.setStatus(Status{Error: "内核已退出，正在重启"})
			if err := s.connect(ctx); err != nil {
				s.setStatus(Status{Error: err.Error()}) // why, for the banner over every page
				notify("error", "内核重启失败：%v", err)
			}
		}
	}, func() {
		warned = false
		if ours { // the stream comes back after the restart's caller has returned and applied
			ours = false
			return
		}
		go s.reconnected(ctx)
	})
}

// reconnected pushes the config to a core that came back on its own (a crash, launchd restarting
// the daemon, an update); a restart the GUI made has done that itself.
func (s *CoreService) reconnected(ctx context.Context) {
	if ctx.Err() != nil || restarting.Load() > 0 {
		return
	}
	if err := s.onReady(); err != nil {
		s.setStatus(Status{Error: err.Error()})
		notify("error", "内核已重新连接，但载入配置失败：%v", err)
		return
	}
	s.markRunning(ctx)
	notify("info", "内核已重新连接")
}

// ReportError records a frontend error (render crash, unhandled rejection) in gui-errors.log.
func (s *CoreService) ReportError(message string) {
	f, err := os.OpenFile(filepath.Join(s.core.Dir, "gui-errors.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s %s\n\n", time.Now().Format(time.RFC3339), message)
}

// Resource is a proxy or rule set the config fetches (proxy-providers, rule-providers), for 配置's 资源.
type Resource struct {
	Name      string `json:"name"`
	Kind      string `json:"kind"`    // "proxy" or "rule"
	Vehicle   string `json:"vehicle"` // HTTP (downloaded, so updatable), File or Inline
	Count     int    `json:"count"`   // its nodes or rules
	UpdatedAt string `json:"updatedAt"`
}

// Resources lists the config's proxy and rule sets, proxy sets first; the core's own built-in set
// (every node of the config) is left out.
func (s *CoreService) Resources() ([]Resource, error) {
	var proxies struct {
		Providers map[string]struct {
			VehicleType string            `json:"vehicleType"`
			Proxies     []json.RawMessage `json:"proxies"`
			UpdatedAt   string            `json:"updatedAt"`
		} `json:"providers"`
	}
	var rules struct {
		Providers map[string]struct {
			VehicleType string `json:"vehicleType"`
			RuleCount   int    `json:"ruleCount"`
			UpdatedAt   string `json:"updatedAt"`
		} `json:"providers"`
	}
	ctx := context.Background()
	if err := s.core.Do(ctx, http.MethodGet, "/providers/proxies", nil, &proxies); err != nil {
		return nil, err
	}
	if err := s.core.Do(ctx, http.MethodGet, "/providers/rules", nil, &rules); err != nil {
		return nil, err
	}
	var out []Resource
	for _, name := range slices.Sorted(maps.Keys(proxies.Providers)) {
		if p := proxies.Providers[name]; p.VehicleType != "Compatible" {
			out = append(out, Resource{name, "proxy", p.VehicleType, len(p.Proxies), p.UpdatedAt})
		}
	}
	for _, name := range slices.Sorted(maps.Keys(rules.Providers)) {
		r := rules.Providers[name]
		out = append(out, Resource{name, "rule", r.VehicleType, r.RuleCount, r.UpdatedAt})
	}
	return out, nil
}

// UpdateResource fetches a proxy set (kind "proxy") or rule set ("rule") again.
func (s *CoreService) UpdateResource(kind, name string) error {
	path := map[string]string{"proxy": "/providers/proxies/", "rule": "/providers/rules/"}[kind]
	if path == "" {
		return fmt.Errorf("unknown resource kind %q", kind)
	}
	return s.core.Do(context.Background(), http.MethodPut, path+url.PathEscape(name), nil, nil)
}

// UpdateGeo downloads the GeoIP, GeoSite and ASN databases again, from the config's geox-url.
func (s *CoreService) UpdateGeo() error {
	return s.core.Do(context.Background(), http.MethodPost, "/configs/geo", nil, nil)
}
