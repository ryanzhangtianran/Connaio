package app

import (
	"cmp"
	"fmt"
	"maps"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

var modes = []struct{ key, label string }{
	{"rule", "规则判定"},
	{"global", "全局代理"},
	{"direct", "直接连接"},
}

const trayProcesses = 5

// trayRecent is how long a process stays listed after its last byte, so rows don't flicker.
const trayRecent = 10 * time.Second

// modeBadges are the letters for the outbound mode, on the menu bar icon and the mode item
var modeBadges = map[string]string{"rule": "R", "global": "G", "direct": "D"}

// trayMenu is the menu bar item and its menu, laid out after Surge's. The menu is rebuilt only when
// its layout (selectable groups, profiles) changes; checks, details and process rows are updated in
// place, so an open menu stays live.
type trayMenu struct {
	app      *application.App
	tray     *application.SystemTray
	icon     []byte
	show     func(page string) // opens the window on page, or where it was left when ""
	monitor  func()            // shows the floating process monitor
	svc      *CoreService
	profiles *ProfileService
	sysProxy *SystemProxyService
	enhanced *EnhancedService
	settings *settingsFile
	menu     *application.Menu

	open         atomic.Bool             // the menu is open; read only where that is known (trayTracksOpen)
	opened       chan struct{}           // wakes loop as the menu opens
	shownRate    string                  // the speed the menu bar shows; the traffic stream's own
	latest       atomic.Pointer[Traffic] // the stream's last rates, for whichever update draws next
	mu           sync.Mutex
	started      bool        // the native menu exists; decorating before would block on the main thread
	updates      chan func() // one pending update from the data path (traffic, connections); a newer one replaces it
	drawMu       sync.Mutex  // one native redraw at a time, outside mu
	drawn        drawing     // what the native side shows, to skip redraws that change nothing
	traffic      Traffic
	mode         string
	proxy        bool
	enh          string // EnhancedService.Mode: "", "tun" or "process-tun"
	layout       string // groups and profiles the menu was built for
	rows         []procRow
	lastActive   map[string]time.Time             // process -> when it last moved bytes
	vpnItem      *application.MenuItem            // the VPN submenu: the connected ones as its detail
	vpnItems     map[string]*application.MenuItem // the VPN page's entries: state shown, click connects or disconnects
	proxyItem    *application.MenuItem
	enhancedItem *application.MenuItem
	modeItems    map[string]*application.MenuItem
	partialItem  *application.MenuItem
	qualityItem  *application.MenuItem
	procItems    []*application.MenuItem
	rowsShown    int                              // process rows visible; 0 after a rebuild, when any count may show
	details      map[*application.MenuItem]string // right of the label: grey text, or a dot (see dot)
	icons        map[*application.MenuItem]string // file whose Finder icon the item shows
	groupItems   map[string]*application.MenuItem
	memberItems  map[string]map[string]*application.MenuItem
	profileItems map[string]*application.MenuItem // the 配置 submenu, one row per profile: the one in use says so
	profileMenu  *application.MenuItem            // 配置: the profile in use as its detail
	appsMenu     *application.MenuItem            // 增强: how many apps partial enhancement takes
	appItems     map[string]*application.MenuItem // the 增强 submenu, by executable lowercased: a click picks or drops it
}

type procRow struct {
	name, icon  string
	rate, total int64
}

// drawing is everything the native side is told: the menu bar item's inputs and the decorations.
type drawing struct {
	traffic        Traffic
	mode           string
	state          string // what captures traffic: "", "proxy", "partial" (partial enhancement) or "tun" (enhanced mode)
	speed          bool
	details, icons map[*application.MenuItem]string
}

func newTrayMenu(t *trayMenu) {
	t.mode, t.proxy, t.enh = "rule", t.sysProxy.Enabled(), t.enhanced.Mode()
	t.lastActive = map[string]time.Time{}
	t.updates = make(chan func(), 1)
	t.opened = make(chan struct{}, 1)
	t.menu = application.NewMenu()
	t.build(nil, Profiles{}, nil, nil)
	t.tray.SetMenu(t.menu)
	t.svc.onMode = t.setMode
	// the data path (ledger count, traffic stream) must never wait on the main thread, which the
	// administrator prompt can hold: it drops an update off here and goes on. It skips the hop when
	// nothing seen would change: the process rows while the menu is closed (they fill in within a
	// second of it opening), the menu bar while its speed reads the same or isn't shown.
	t.svc.monitor.onSample = func(conns []Conn, deltas map[string]int64) {
		if runtime.GOOS != "darwin" || trayTracksOpen && !t.open.Load() { // the rows are shown on macOS only
			return
		}
		t.offer(func() { t.takeTraffic(); t.rows = processRows(conns, deltas, t.lastActive, time.Now()); t.showRows() })
	}
	t.svc.onTraffic = func(tr Traffic) {
		t.latest.Store(&tr)
		shown := ""
		if traySpeed && !t.settings.Get().HideTraySpeed {
			shown = rate(tr.Up) + rate(tr.Down)
		}
		if shown == t.shownRate {
			return
		}
		t.shownRate = shown
		t.offer(t.takeTraffic)
	}
	go func() {
		for fn := range t.updates {
			t.locked(fn)
		}
	}()
	t.sysProxy.onChange = func(on bool) { t.locked(func() { t.proxy = on; t.setOn(t.proxyItem, on) }) }
	t.enhanced.onChange = func(bool) {
		go func() {
			mode := t.enhanced.Mode()
			full, partial, granted := t.enhanced.Full(), t.enhanced.Partial(), t.enhanced.DaemonInstalled()
			t.locked(func() { t.enh = mode; t.applyEnhanced(full, partial, granted) })
		}()
	}
	t.app.Event.On("setting", func(e *application.CustomEvent) {
		if e.Data == "capture.mode" {
			go t.refreshEnhanced()
		}
	})
	t.app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		go func() { // off the main thread: decorate waits on it
			t.locked(func() { t.started = true })
			t.loop()
		}()
	})
}

// takeTraffic has the menu bar draw the latest rates; every update from the data path takes them,
// as one may replace the traffic stream's waiting update (offer), which isn't sent again unchanged.
func (t *trayMenu) takeTraffic() {
	if p := t.latest.Load(); p != nil {
		t.traffic = *p
	}
}

// offer queues an update for the menu bar, replacing one still waiting: only the latest matters.
func (t *trayMenu) offer(fn func()) {
	select {
	case <-t.updates:
	default:
	}
	select {
	case t.updates <- fn:
	default:
	}
}

// locked runs change under the lock, then redraws the menu bar item and the native decorations
// when something they show has changed; the native calls wait on the main thread, outside the lock.
func (t *trayMenu) locked(change func()) {
	t.mu.Lock()
	if t.started {
		onMenuThread(change) // the menu items change live, even while the menu is open
	} else {
		change()
	}
	for key, item := range t.modeItems {
		t.details[item] = ""
		if key == t.mode {
			t.details[item] = dot("good", "使用中")
		}
	}
	state := ""
	switch {
	case t.enh == "tun":
		state = "tun"
	case t.enh == "process-tun":
		state = "partial"
	case t.proxy:
		state = "proxy"
	}
	next := drawing{t.traffic, t.mode, state, !t.settings.Get().HideTraySpeed, maps.Clone(t.details), maps.Clone(t.icons)}
	started := t.started
	t.mu.Unlock()

	t.drawMu.Lock()
	defer t.drawMu.Unlock()
	if next.traffic != t.drawn.traffic || next.mode != t.drawn.mode || next.state != t.drawn.state || next.speed != t.drawn.speed {
		if !showTray(t.tray, t.icon, next.traffic, next.mode, next.state, next.speed) {
			// nothing drawn yet: what is shown stays as recorded, so the next change draws it all
			next.traffic, next.mode, next.state, next.speed = t.drawn.traffic, t.drawn.mode, t.drawn.state, t.drawn.speed
		}
	}
	if started && (!maps.Equal(next.details, t.drawn.details) || !maps.Equal(next.icons, t.drawn.icons)) {
		decorate(next.details, next.icons)
	}
	t.drawn = next
}

func (t *trayMenu) setMode(mode string) {
	t.locked(func() {
		t.mode = mode
	})
}

// refreshEnhanced queries enhanced/daemon state off the lock, then applies it to the menu items.
func (t *trayMenu) refreshEnhanced() {
	full, partial, granted := t.enhanced.Full(), t.enhanced.Partial(), t.enhanced.DaemonInstalled()
	t.locked(func() { t.applyEnhanced(full, partial, granted) })
}

// applyEnhanced ticks enhanced mode and partial enhancement as chosen; both need root. Callers hold t.mu.
func (t *trayMenu) applyEnhanced(full, partial, granted bool) {
	t.setOn(t.enhancedItem, full)
	t.setOn(t.partialItem, partial)
	t.enhancedItem.SetEnabled(granted)
	t.partialItem.SetEnabled(granted)
	if partial && full {
		t.details[t.partialItem] = dot("warn", "增强模式下暂停")
	} else {
		delete(t.details, t.partialItem)
	}
}

// toggleEnhanced flips enhanced mode (full) or partial enhancement.
func (t *trayMenu) toggleEnhanced(full bool) {
	var err error
	if full {
		err = t.enhanced.SetFull(!t.enhanced.Full())
	} else {
		err = t.enhanced.SetPartial(!t.enhanced.Partial())
	}
	if err != nil {
		notify("error", "切换增强模式失败：%v", err)
	}
	t.refreshEnhanced() // also puts the checkbox back after a failure
}

// loop refreshes the groups and profiles every 5s (the process rows and speed come from the data
// path), and the network quality every minute and as the menu opens. Where the menu's opening is
// known (macOS), it measures nothing while the menu is closed, but still refreshes, so a rebuild it
// may not do while the menu is open is done before it opens.
func (t *trayMenu) loop() {
	watching := false
	for i := 0; ; i += 5 {
		if i%60 == 10 && !trayTracksOpen { // the first one 10s in, once the startup apply has rebuilt the TUN under it
			go t.measure()
		}
		t.tick()
		if !watching { // once the native menu exists
			watching = onTrayOpen(t.menu, t.opening, func() {
				t.open.Store(false)
				go t.tick() // a rebuild held while open, and the row count frozen then fits the rows again
			})
		}
		if watching && trayTracksOpen && !t.open.Load() {
			// a rebuild waits while the menu is open (refresh), so one due is done while it's closed
			select {
			case <-t.opened:
			case <-time.After(5 * time.Second):
			}
			continue
		}
		time.Sleep(5 * time.Second)
	}
}

// opening is called on the main thread as the menu opens: quality measured, loop woken to refresh.
func (t *trayMenu) opening() {
	t.open.Store(true)
	go t.measure()
	select {
	case t.opened <- struct{}{}:
	default:
	}
}

// measure shows the network quality. Its "…" goes up only the first time: on Linux every label
// change has the panel fetch the whole menu again, closing any submenu that is open.
func (t *trayMenu) measure() {
	t.locked(func() {
		if t.details[t.qualityItem] == "" {
			t.details[t.qualityItem] = dot("gray", "…")
		}
	})
	q := qualityBadge(t.svc.latency(10 * time.Second).Internet) // a menu opened again soon after reads the last one
	t.locked(func() { t.details[t.qualityItem] = q })
}

// qualityBadge colours a latency like the proxies page does: green, orange, then red.
func qualityBadge(ms int) string {
	switch {
	case ms <= 0:
		return dot("bad", "超时")
	case ms < 300:
		return dot("good", fmt.Sprintf("%d ms", ms))
	case ms < 800:
		return dot("warn", fmt.Sprintf("%d ms", ms))
	}
	return dot("bad", fmt.Sprintf("%d ms", ms))
}

// On Linux a list of choices starts every label with a tick or a blank as wide (tickOn, tickOff):
// the panel draws a radio's own mark before the label only once it is chosen, leaving no space for
// it on the rest, so the chosen label sat out of line. The blank is U+2800, which draws nothing,
// within half a pixel of ✓; a thin space follows either.
const (
	tickOn  = "✓\u2009"
	tickOff = "\u2800\u2009"
)

// addChoice adds one of a list of choices, ticked when on; on Linux a plain item (check).
func addChoice(m *application.Menu, label string, on bool) *application.MenuItem {
	if runtime.GOOS != "linux" {
		return m.AddRadio(label, on)
	}
	item := m.Add(tickOff + label)
	check(item, on)
	return item
}

// addSwitch adds an on/off item: its state is a detail after the label (setOn), like the menu's
// other states, so the main menu needs no column of ticks.
func (t *trayMenu) addSwitch(m *application.Menu, label string, on bool) *application.MenuItem {
	item := m.Add(label)
	t.setOn(item, on)
	return item
}

// setOn shows a switch (addSwitch) on or off; called with the lock held.
func (t *trayMenu) setOn(item *application.MenuItem, on bool) {
	t.details[item] = dot("gray", "未开启")
	if on {
		t.details[item] = dot("good", "已开启")
	}
}

// check ticks a choice (addChoice) or not; on Linux only a change touches the label, as each one has
// the panel fetch the whole menu again.
func check(item *application.MenuItem, on bool) {
	if runtime.GOOS != "linux" {
		item.SetChecked(on)
		return
	}
	label := tickOff + strings.TrimPrefix(strings.TrimPrefix(item.Label(), tickOn), tickOff)
	if on {
		label = tickOn + strings.TrimPrefix(label, tickOff)
	}
	if label != item.Label() {
		item.SetLabel(label)
	}
}

// modeLabel is the name of an outbound mode key ("rule" → 规则判定), or "".
func modeLabel(key string) string {
	for _, m := range modes {
		if m.key == key {
			return m.label
		}
	}
	return ""
}

// dot is a detail drawn as a coloured dot before grey text: a state.
func dot(color, text string) string { return "\x02" + color + "|" + text }

// toggleVPN connects the named VPN's draft, or disconnects it when active.
func (t *trayMenu) toggleVPN(name string) {
	list, err := t.profiles.VPNs()
	if err != nil {
		return
	}
	i := slices.IndexFunc(list, func(v VPN) bool { return v.name() == name })
	if i < 0 {
		return
	}
	if list[i].NeedsLogin { // the account is typed on the VPN page
		t.show("vpn")
		return
	}
	if list[i].Profile {
		notify("error", "VPN：%s 来自订阅，无法在此断开", name)
		return
	}
	if list[i].Active {
		err = t.profiles.RemoveVPN(name)
	} else {
		err = t.profiles.SetVPN(list[i], name)
	}
	if err != nil {
		notify("error", "VPN：%v", err)
	}
	t.tick()
}

var vpnPills = map[string]string{"up": dot("good", "已连接"), "connecting": dot("warn", "连接中"), "login": dot("warn", "待登录"), "down": dot("gray", "未连接")}

// vpnStates reads every VPN's state off the lock: name -> 未连接 / 连接中 / 已连接 as a dot.
func (t *trayMenu) vpnStates() map[string]string {
	list, err := t.profiles.vpns(2 * time.Second) // the pills need up or down, not a login link
	if err != nil {
		return nil
	}
	states := map[string]string{}
	for _, v := range list {
		states[v.name()] = vpnPills[v.State]
		if v.Kicked {
			states[v.name()] = dot("bad", "别处登录，已暂停") // reconnected from the VPN page
		} else if v.Kicks > 0 {
			states[v.name()] = dot("warn", fmt.Sprintf("被打断 %d 次", v.Kicks))
		}
	}
	return states
}

func (t *trayMenu) tick() {
	all, _ := t.svc.Groups()
	var groups []Group
	for _, g := range all {
		if (g.Type == "Selector" || g.Type == "Subnet") && g.Name != "GLOBAL" {
			groups = append(groups, g)
		}
	}
	list := t.profiles.Profiles()
	vpns := t.vpnStates()
	apps := t.partialApps()
	rebuilt := false
	t.locked(func() { rebuilt = t.refresh(groups, list, vpns, apps) })
	if rebuilt {
		menuRebuilt(t.tray, t.menu) // outside the lock, as it waits on the main thread
	}
}

// refresh shows what tick read, rebuilding the menu first if its layout changed while it's closed;
// true if it did. Called with the lock held.
func (t *trayMenu) refresh(groups []Group, list Profiles, vpns map[string]string, apps []partialApp) (rebuilt bool) {
	if layout := menuLayout(groups, list, vpns, apps); layout != t.layout {
		// AppKit keeps an open menu's old rows and height through a rebuild: stale rows on top, the
		// end cut off. It waits for the menu to close (onTrayOpen's closed); the rows there update now
		if !t.open.Load() {
			t.layout = layout
			t.build(groups, list, vpns, apps)
			rebuilt = true
		}
	}
	for _, g := range groups {
		t.details[t.groupItems[g.Name]] = g.Now
		for name, item := range t.memberItems[g.Name] {
			check(item, name == g.Now)
		}
	}
	for id, item := range t.profileItems {
		t.details[item] = ""
		if id == list.Current {
			t.details[item] = dot("good", "使用中")
		}
	}
	t.details[t.profileMenu] = ""
	for _, p := range list.Profiles {
		if p.ID == list.Current {
			t.details[t.profileMenu] = p.Name
		}
	}
	picked := 0
	for _, a := range apps {
		t.setOn(t.appItems[strings.ToLower(a.exec)], a.on)
		if a.on {
			picked++
		}
	}
	t.details[t.appsMenu] = "未选择"
	if picked > 0 {
		t.details[t.appsMenu] = fmt.Sprintf("%d 个应用", picked)
	}
	var up []string
	for name, item := range t.vpnItems {
		t.details[item] = vpns[name]
		if vpns[name] == vpnPills["up"] {
			up = append(up, name)
		}
	}
	t.details[t.vpnItem] = "未连接" // a count, as 增强's: the names are in the submenu
	if len(up) > 0 {
		t.details[t.vpnItem] = fmt.Sprintf("%d 个已连接", len(up))
	}
	delete(t.details, nil) // a group or app the held rebuild hasn't added yet: decorate can't take nil
	t.showRows()
	return rebuilt
}

// partialApp is a row of the 增强 submenu: a running app, or one partial enhancement has picked.
type partialApp struct {
	name, exec string
	on         bool // picked
}

// pickedApps is capture.processes, the executables partial enhancement takes.
func (t *trayMenu) pickedApps() []string {
	v, _ := t.profiles.Value("capture.processes")
	list, _ := v.([]any)
	var out []string
	for _, p := range list {
		if s, ok := p.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

// partialApps lists the running apps and the picked ones, by name, as the 增强 page does.
func (t *trayMenu) partialApps() []partialApp {
	picked := t.pickedApps()
	on := func(exec string) bool {
		return slices.ContainsFunc(picked, func(p string) bool { return strings.EqualFold(p, exec) })
	}
	seen := map[string]bool{}
	var apps []partialApp
	add := func(name, exec string) {
		if k := strings.ToLower(exec); !seen[k] {
			seen[k] = true
			apps = append(apps, partialApp{name, exec, on(exec)})
		}
	}
	for _, c := range runningAppsCached() {
		add(c.Name, c.Exec)
	}
	for _, p := range picked {
		add(p, p)
	}
	slices.SortFunc(apps, func(a, b partialApp) int { return strings.Compare(strings.ToLower(a.name), strings.ToLower(b.name)) })
	return apps
}

// runningAppsCached is runningApps at most every 30s: the tick rebuilds the submenu every 5s, and
// the listing is a process scan (ps, /proc, PowerShell).
var appsCache struct {
	mu   sync.Mutex
	at   time.Time
	list []ProcessChoice
}

func runningAppsCached() []ProcessChoice {
	appsCache.mu.Lock()
	defer appsCache.mu.Unlock()
	if time.Since(appsCache.at) > 30*time.Second {
		appsCache.list, appsCache.at = runningApps(), time.Now()
	}
	return slices.Clone(appsCache.list)
}

// togglePartialApp picks exec for partial enhancement, or drops it when picked.
func (t *trayMenu) togglePartialApp(exec string) {
	picked := t.pickedApps()
	next := slices.DeleteFunc(slices.Clone(picked), func(p string) bool { return strings.EqualFold(p, exec) })
	if len(next) == len(picked) {
		next = append(next, exec)
	}
	if err := t.profiles.Set("capture.processes", next); err != nil {
		notify("error", "修改部分增强的应用失败：%v", err)
	}
	t.tick()
}

func menuLayout(groups []Group, list Profiles, vpns map[string]string, apps []partialApp) string {
	var b strings.Builder
	for _, a := range apps {
		b.WriteString("app:" + a.exec + "\x00")
	}
	for _, name := range slices.Sorted(maps.Keys(vpns)) {
		b.WriteString("vpn:" + name + "\x00")
	}
	for _, g := range groups {
		b.WriteString(g.Name + "\x00")
		for _, p := range g.All {
			b.WriteString(p.Name + "\x01")
		}
	}
	for _, p := range list.Profiles {
		b.WriteString(p.ID + "\x02" + p.Name + "\x00")
	}
	return b.String()
}

// processRows ranks the processes (apps folded into their bundle) by the bytes they moved since the
// last count.
func processRows(conns []Conn, deltas map[string]int64, lastActive map[string]time.Time, now time.Time) []procRow {
	byName := map[string]*procRow{}
	for _, c := range conns {
		name, icon := connClient(c)
		r := byName[name]
		if r == nil {
			r = &procRow{name: name, icon: icon}
			byName[name] = r
		}
		r.total += c.Upload + c.Download
		r.rate += deltas[c.ID]
	}
	rows := make([]procRow, 0, len(byName))
	for name, r := range byName {
		if r.rate > 0 {
			lastActive[name] = now
		}
		if now.Sub(lastActive[name]) <= trayRecent { // idle connections (kept alive, or opened before the proxy was turned off) stay out
			rows = append(rows, *r)
		}
	}
	for name, at := range lastActive { // forget processes gone quiet, or the map holds every one ever seen
		if now.Sub(at) > trayRecent {
			delete(lastActive, name)
		}
	}
	slices.SortFunc(rows, func(a, b procRow) int {
		return cmp.Or(cmp.Compare(b.rate, a.rate), cmp.Compare(b.total, a.total), strings.Compare(a.name, b.name))
	})
	return rows[:min(len(rows), trayProcesses)]
}

func (t *trayMenu) showRows() {
	n := max(1, len(t.rows))
	if t.open.Load() && t.rowsShown > 0 {
		// AppKit doesn't lay an open menu out again as rows come and go: it leaves a blank on top and
		// cuts the end off. The count holds until the menu closes; a row gone quiet reads 0 KB/s.
		n = t.rowsShown
	}
	t.rowsShown = n
	for i, item := range t.procItems {
		switch {
		case i < len(t.rows) && i < n:
			r := t.rows[i]
			item.SetLabel(r.name).SetEnabled(true).SetHidden(false)
			t.details[item], t.icons[item] = rate(max(0, r.rate)), r.icon
		case i == 0:
			item.SetLabel("暂无流量").SetEnabled(false).SetHidden(false)
			t.details[item], t.icons[item] = "", ""
		case i < n:
			t.details[item] = rate(0)
		default:
			item.SetHidden(true)
		}
	}
}

// build lays the menu out afresh; called with the lock held, or before the app runs.
func (t *trayMenu) build(groups []Group, list Profiles, vpns map[string]string, apps []partialApp) {
	m := t.menu
	clearMenu(m)
	quality := t.details[t.qualityItem] // kept across the rebuild
	t.details, t.icons = map[*application.MenuItem]string{}, map[*application.MenuItem]string{}
	submenu := func(label string) (*application.Menu, *application.MenuItem) {
		sub := application.NewMenu()
		item := application.NewSubmenu(label, sub)
		m.Append(application.NewMenuFromItems(item))
		return sub, item
	}

	// the shortcuts shown beside 显示主窗口 and 退出, but not on Windows, where they only widened the
	// menu's right-hand column: its tray menu takes no keys
	shortcut := func(item *application.MenuItem, key string) *application.MenuItem {
		if runtime.GOOS == "windows" {
			return item
		}
		return item.SetAccelerator(key)
	}
	t.details[shortcut(m.Add("显示主窗口"), "CmdOrCtrl+M").OnClick(func(*application.Context) { t.show("") })] = "" // no detail; on Linux a blank where the others have their dot (markState)
	t.details[m.Add("显示进程监视").OnClick(func(*application.Context) { t.monitor() })] = ""
	var headers []*application.MenuItem
	header := func(title string) {
		if runtime.GOOS != "darwin" { // elsewhere a title is a plain disabled item, read as a greyed-out option
			m.AddSeparator()
			return
		}
		headers = append(headers, m.Add(title).SetEnabled(false))
	}
	header("路由")
	// the outbound modes, one row each
	t.modeItems = map[string]*application.MenuItem{}
	for _, md := range modes {
		key := md.key
		t.modeItems[key] = m.Add(md.label).OnClick(func(*application.Context) {
			if err := t.svc.SetMode(key); err != nil {
				notify("error", "切换出站模式失败：%v", err)
			}
		})
	}

	// 代理组: the profile's groups by their names, each a submenu of its nodes
	t.groupItems, t.memberItems = map[string]*application.MenuItem{}, map[string]map[string]*application.MenuItem{}
	if len(groups) > 0 {
		header("代理组")
	}
	for _, g := range groups {
		sub, item := submenu(g.Name)
		t.groupItems[g.Name], t.memberItems[g.Name] = item, map[string]*application.MenuItem{}
		for _, p := range g.All {
			group, name := g.Name, p.Name
			t.memberItems[group][name] = addChoice(sub, name, name == g.Now).OnClick(func(*application.Context) {
				if err := t.svc.Select(group, name); err != nil {
					notify("error", "选择 %s / %s 失败：%v", group, name, err)
				}
				t.tick()
			}).SetEnabled(g.Type == "Selector") // a subnet group follows the network on its own
		}
	}

	header("网络")
	t.qualityItem = m.Add("网络质量").OnClick(func(*application.Context) { go t.measure() })
	t.details[t.qualityItem] = quality
	t.procItems = nil
	if runtime.GOOS == "darwin" {
		// each process's speed, live. Not on Linux, where every label change has the panel fetch the
		// whole menu again and close the submenu being read, nor on Windows, which shows plain text
		header("流量")
		for range trayProcesses {
			t.procItems = append(t.procItems, m.Add("").SetHidden(true).OnClick(func(*application.Context) { t.show("") }))
		}
	}

	header("接管")
	t.proxyItem = t.addSwitch(m, "系统代理", t.proxy).OnClick(func(*application.Context) {
		if err := t.sysProxy.SetEnabled(!t.sysProxy.Enabled()); err != nil {
			notify("error", "设置系统代理失败：%v", err)
			t.sysProxy.onChange(t.sysProxy.Enabled()) // put the checkbox back
		}
	})
	t.partialItem = t.addSwitch(m, "部分增强", false).OnClick(func(*application.Context) { go t.toggleEnhanced(false) })
	t.enhancedItem = t.addSwitch(m, "增强模式", false).OnClick(func(*application.Context) { go t.toggleEnhanced(true) })
	t.applyEnhanced(t.enhanced.Full(), t.enhanced.Partial(), t.enhanced.DaemonInstalled())

	// 配置: what the menu can change in place, each with the window's page for the rest at the end
	header("配置")
	open := func(sub *application.Menu, label, page string) {
		sub.AddSeparator()
		sub.Add(label).OnClick(func(*application.Context) { t.show(page) })
	}
	var sub *application.Menu
	sub, t.profileMenu = submenu("配置")
	t.profileItems = map[string]*application.MenuItem{}
	for _, p := range list.Profiles {
		id := p.ID
		t.profileItems[id] = sub.Add(p.Name).OnClick(func(*application.Context) {
			if err := t.profiles.Select(id); err != nil {
				notify("error", "切换配置失败：%v", err)
			}
			t.tick()
		})
	}
	open(sub, "打开配置…", "profiles")
	sub, t.appsMenu = submenu("增强")
	t.appItems = map[string]*application.MenuItem{}
	for _, a := range apps {
		exec := a.exec
		t.appItems[strings.ToLower(exec)] = t.addSwitch(sub, a.name, a.on).OnClick(func(*application.Context) { go t.togglePartialApp(exec) })
	}
	open(sub, "打开增强…", "processes")
	sub, t.vpnItem = submenu("VPN")
	t.vpnItems = map[string]*application.MenuItem{}
	for _, name := range slices.Sorted(maps.Keys(vpns)) {
		t.vpnItems[name] = sub.Add(name).OnClick(func(*application.Context) { t.toggleVPN(name) })
	}
	open(sub, "打开 VPN…", "vpn")
	m.AddSeparator()
	t.details[shortcut(m.Add("退出"), "CmdOrCtrl+Q").OnClick(func(*application.Context) { t.app.Quit() })] = ""
	m.Update()
	sectionHeaders(headers)
	t.rowsShown = 0 // the rows are new and unlabelled: show what there is
	t.showRows()
}

// rate formats bytes per second for the menu bar, at most 9 characters: 0 KB/s, 512 KB/s, 3.4 MB/s.
func rate(b int64) string {
	switch mb := float64(b) / 1e6; {
	case b < 1e6:
		return fmt.Sprintf("%d KB/s", b/1000)
	case mb < 99.95:
		return fmt.Sprintf("%.1f MB/s", mb)
	default:
		return fmt.Sprintf("%.0f MB/s", mb)
	}
}
