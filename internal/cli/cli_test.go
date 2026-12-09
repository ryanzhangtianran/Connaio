package cli

import (
	"encoding/json"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/huh"
	"github.com/charmbracelet/x/ansi"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// fake is a running instance's front: it answers calls by method name and records them.
func fake(t *testing.T, answers map[string]string) (addr string, calls *[]string) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie("connaio_token"); err != nil || c.Value != "tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var req struct {
			Args struct {
				MethodName string `json:"methodName"`
				Args       []any  `json:"args"`
			} `json:"args"`
		}
		b, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(b, &req); err != nil {
			t.Errorf("request %s: %v", b, err)
		}
		m := strings.TrimPrefix(req.Args.MethodName, svc)
		a, _ := json.Marshal(req.Args.Args)
		got = append(got, m+string(a))
		answer, ok := answers[m]
		switch {
		case !ok:
			io.WriteString(w, "{}")
		case strings.HasPrefix(answer, "text:"):
			w.Header().Set("Content-Type", "text/plain")
			io.WriteString(w, strings.TrimPrefix(answer, "text:"))
		case strings.HasPrefix(answer, "error:"):
			w.WriteHeader(http.StatusUnprocessableEntity)
			io.WriteString(w, `{"message":"`+strings.TrimPrefix(answer, "error:")+`"}`)
		default:
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, answer)
		}
	}))
	t.Cleanup(srv.Close)
	return strings.TrimPrefix(srv.URL, "http://"), &got
}

func main(t *testing.T, addr string, args ...string) (string, error) {
	var out strings.Builder
	err := Main(append(args, "--addr", addr, "--token", "tok"), &out) // the flags after the arguments
	return out.String(), err
}

func TestStatus(t *testing.T) {
	addr, _ := fake(t, map[string]string{
		"CoreService.Status":         `{"running":true,"version":"1.19.32"}`,
		"CoreService.Mode":           "text:rule",
		"EnhancedService.Mode":       "text:tun",
		"ProfileService.Profiles":    `{"current":"a","profiles":[{"id":"a","name":"订阅"}]}`,
		"CoreService.ReverseTunnels": `[{"name":"OLA-4090","state":"running"}]`,
	})
	out, err := main(t, addr, "status")
	if err != nil {
		t.Fatal(err)
	}
	// values start at one display column (the widest label, 隧道 OLA-4090, is 13 wide, then 2 spaces)
	// the rules as wide as the table: the label column, 2 spaces, the widest value (运行中（1.19.32）, 17 wide)
	rule := strings.Repeat("─", 13+2+17) + "\n"
	want := rule + "内核           运行中（1.19.32）\n出站模式       规则\nTUN 模式       开启（全部流量）\n配置           订阅\n" + rule +
		"隧道 OLA-4090  运行中\n" + rule
	if out != want {
		t.Errorf("status:\n%s\nwant:\n%s", out, want)
	}
}

func TestCommandsCall(t *testing.T) {
	addr, calls := fake(t, map[string]string{
		"ProfileService.Profiles": `{"profiles":[{"id":"p1","name":"家里"}]}`,
		"CoreService.Select":      "error:no group nope",
	})
	for _, args := range [][]string{{"mode", "全局"}, {"tunnel", "stop", "vps"}, {"enhanced", "on"}, {"profile", "use", "家里"}} {
		if _, err := main(t, addr, args...); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	want := []string{`CoreService.SetMode["global"]`, `ProfileService.SetTunnelDisabled["vps",true]`, `EnhancedService.SetFull[true]`,
		`ProfileService.Profiles[]`, `ProfileService.Select["p1"]`}
	if strings.Join(*calls, " ") != strings.Join(want, " ") {
		t.Errorf("calls %v\nwant  %v", *calls, want)
	}
	if _, err := main(t, addr, "select", "nope", "x"); err == nil || err.Error() != "no group nope" {
		t.Errorf("a failed call: %v", err)
	}
	for _, args := range [][]string{{"bogus"}, {"mode", "fast"}, {"profile", "use", "nope"}, {"select", "only-one"}} {
		if _, err := main(t, addr, args...); err == nil {
			t.Errorf("%v accepted", args)
		}
	}
}

// TestToken: a wrong token says so, rather than reading as a core that isn't running; with none
// given, the data directory's is read.
func TestToken(t *testing.T) {
	addr, _ := fake(t, map[string]string{"CoreService.Status": `{"running":true}`})
	var out strings.Builder
	if err := Main([]string{"status", "--addr", addr, "--token", "wrong"}, &out); err == nil || !strings.Contains(err.Error(), "令牌") {
		t.Errorf("wrong token: %v %q", err, out.String())
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "token"), []byte("tok\n"), 0o600)
	out.Reset()
	if err := Main([]string{"mode", "--addr", addr, "--data-dir", dir}, &out); err != nil {
		t.Errorf("token from the data directory: %q %v", out.String(), err)
	}
	legDir := t.TempDir()
	os.WriteFile(filepath.Join(legDir, "web-token"), []byte("tok\n"), 0o600)
	out.Reset()
	if err := Main([]string{"mode", "--addr", addr, "--data-dir", legDir}, &out); err != nil {
		t.Errorf("legacy web-token fallback: %q %v", out.String(), err)
	}
}

func TestListenAddr(t *testing.T) {
	dir := t.TempDir()
	for content, want := range map[string]string{
		"": "127.0.0.1:9090",
		"# a comment\nCONNAIO_LISTEN=0.0.0.0:9091\n": "127.0.0.1:9091",
		`CONNAIO_LISTEN="[::]:9092"`:                 "127.0.0.1:9092",
		"CONNAIO_LISTEN=:9093":                       "127.0.0.1:9093",
		"CONNAIO_LISTEN=10.0.0.5:9094":               "10.0.0.5:9094",
		"CONNAIO_LISTEN=nonsense":                    "127.0.0.1:9090",
	} {
		f := filepath.Join(dir, "connaio")
		os.WriteFile(f, []byte(content), 0o644)
		if got := listenAddr(f); got != want {
			t.Errorf("%q: %s, want %s", content, got, want)
		}
	}
	if got := listenAddr(filepath.Join(dir, "missing")); got != "127.0.0.1:9090" {
		t.Errorf("no file: %s", got)
	}
}

func TestPartial(t *testing.T) {
	addr, calls := fake(t, map[string]string{"EnhancedService.Partial": "true", "ProfileService.Value": `["git","Python"]`})
	out, err := main(t, addr, "partial")
	if err != nil || out != "部分 TUN  开启\n程序      git、Python\n" {
		t.Errorf("partial: %q %v", out, err)
	}
	// add: a new one appended; a name already there (in another case) left alone; remove: by any case
	for _, args := range [][]string{{"partial", "add", "uv"}, {"partial", "add", "python"}, {"partial", "remove", "PYTHON"}, {"partial", "off"}} {
		if _, err := main(t, addr, args...); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	var sets []string
	for _, c := range *calls {
		if strings.Contains(c, "Set") {
			sets = append(sets, c)
		}
	}
	want := []string{`ProfileService.Set["capture.processes",["git","Python","uv"]]`, `ProfileService.Set["capture.processes",["git"]]`, `EnhancedService.SetPartial[false]`}
	if strings.Join(sets, " ") != strings.Join(want, " ") {
		t.Errorf("sets %v\nwant %v", sets, want)
	}
	if _, err := main(t, addr, "partial", "add"); err == nil {
		t.Error("partial add with no program accepted")
	}
}

// never set, the list comes back as {}: none, and the first add starts it
func TestPartialUnset(t *testing.T) {
	addr, calls := fake(t, map[string]string{"EnhancedService.Partial": "false", "ProfileService.Value": `{}`})
	if out, err := main(t, addr, "partial"); err != nil || out != "部分 TUN  关闭\n程序      —\n" {
		t.Errorf("partial: %q %v", out, err)
	}
	if _, err := main(t, addr, "partial", "add", "python"); err != nil {
		t.Fatal(err)
	}
	if last := (*calls)[len(*calls)-1]; last != `ProfileService.Set["capture.processes",["python"]]` {
		t.Errorf("add: %s", last)
	}
}

func TestRun(t *testing.T) {
	addr, _ := fake(t, map[string]string{"DeviceService.Lan": `{"port":7890}`})
	t.Setenv("CONNAIO_ADDR", addr)
	t.Setenv("CONNAIO_TOKEN", "tok")
	// a failing check would exit the test binary with it, as connaio exits with the command's status
	if err := Main([]string{"run", "sh", "-c", `test "$https_proxy" = http://127.0.0.1:7890 && test "$1" = -I`, "sh", "-I"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := Main([]string{"run"}, io.Discard); err == nil {
		t.Error("run with no command: no error")
	}
}

func TestProxyEnv(t *testing.T) {
	env := proxyEnv([]string{"PATH=/bin", "HTTP_PROXY=http://old:1", "https_proxy=http://old:2", "NO_PROXY=.corp"}, 7890)
	got := map[string]string{}
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		if _, dup := got[k]; dup {
			t.Errorf("%s set twice", k)
		}
		got[k] = v
	}
	for k, want := range map[string]string{
		"PATH": "/bin", "http_proxy": "http://127.0.0.1:7890", "HTTP_PROXY": "http://127.0.0.1:7890",
		"https_proxy": "http://127.0.0.1:7890", "HTTPS_PROXY": "http://127.0.0.1:7890",
		"all_proxy": "socks5h://127.0.0.1:7890", "ALL_PROXY": "socks5h://127.0.0.1:7890",
		"no_proxy": ".corp", "NO_PROXY": ".corp", // the user's kept
	} {
		if got[k] != want {
			t.Errorf("%s=%q, want %q", k, got[k], want)
		}
	}
	if len(got) != 9 {
		t.Errorf("%d variables: %v", len(got), env)
	}
}

func TestDisplayWidth(t *testing.T) {
	for s, w := range map[string]int{"abc": 3, "内核": 4, "隧道 OLA": 8, "规则匹配": 8} {
		if displayWidth(s) != w {
			t.Errorf("%q: %d, want %d", s, displayWidth(s), w)
		}
	}
}

// TestMenu: the start screen and header load first; switching tabs by letter or Tab reaches
// status, nodes, and mode actions cleanly.
func TestMenu(t *testing.T) {
	addr, calls := fake(t, map[string]string{
		"CoreService.Status": `{"running":true,"version":"1.19.32"}`,
		"CoreService.Mode":   "text:rule",
		"CoreService.Groups": `[{"name":"GLOBAL"},{"name":"Proxy","type":"Selector","now":"A","all":[{"name":"A","delay":80},{"name":"B"}]},` +
			`{"name":"Sub","type":"Subnet","now":"A","all":[{"name":"A"},{"name":"DIRECT"}]}]`,
		"CoreService.ReverseTunnels": `[]`,
	})
	t.Setenv("CONNAIO_ADDR", addr)
	t.Setenv("CONNAIO_TOKEN", "tok")
	var m tea.Model = newModel()
	m = feed(t, m, tea.WindowSizeMsg{Width: 120, Height: 40})
	m = drive(t, m, m.Init())
	if v := ansi.Strip(m.View()); !strings.Contains(v, "出站模式") || !strings.Contains(v, "规则") || !strings.Contains(v, "内核 1.19.32") {
		t.Fatalf("first screen:\n%s", v)
	}
	if m = feed(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("s")}); !strings.Contains(ansi.Strip(m.View()), "运行中（1.19.32）") {
		t.Fatalf("s opened no status:\n%s", ansi.Strip(m.View()))
	}
	key := func(k tea.KeyType) { m = feed(t, m, tea.KeyMsg{Type: k}) }
	goTab := func(k string) { m = feed(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}) }

	goTab("n")
	key(tea.KeyEnter) // Proxy
	key(tea.KeyDown)  // A -> B
	key(tea.KeyEnter)
	goTab("m")
	key(tea.KeyDown) // 规则 -> 全局
	key(tea.KeyEnter)
	goTab("n")
	key(tea.KeyEnter) // Proxy
	key(tea.KeyUp)    // A -> 测试延迟
	key(tea.KeyEnter)
	goTab("n")
	key(tea.KeyDown) // Sub
	key(tea.KeyEnter)
	key(tea.KeyEnter)
	goTab("n")
	key(tea.KeyEnter) // enter Proxy node list
	key(tea.KeyLeft)  // ← in a sub-list goes back to groups
	if m.(model).list == nil || m.(model).list.onBack != nil {
		t.Error("← did not return from node sub-list to groups")
	}
	var got []string
	for _, c := range *calls {
		if strings.HasPrefix(c, "CoreService.Select") || strings.HasPrefix(c, "CoreService.SetMode") || strings.HasPrefix(c, "CoreService.TestGroup") {
			got = append(got, c)
		}
	}
	want := []string{`CoreService.Select["Proxy","B"]`, `CoreService.SetMode["global"]`, `CoreService.TestGroup["Proxy"]`, `CoreService.TestGroup["Sub"]`}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("calls %v\nwant  %v", got, want)
	}
}

func TestMenuRefreshesConnections(t *testing.T) {
	addr, _ := fake(t, map[string]string{
		"CoreService.Connections": `[{"host":"first.example","port":"443"}]`,
	})
	t.Setenv("CONNAIO_ADDR", addr)
	t.Setenv("CONNAIO_TOKEN", "tok")
	m := newModel()
	m.busy = false
	var screen tea.Model = m
	screen, _ = screen.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	screen, load := screen.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
	first := load()
	screen, tick := screen.Update(first)
	if tick == nil || !strings.Contains(ansi.Strip(screen.View()), "first.example:443") {
		t.Fatalf("initial connection list or refresh timer missing:\n%s", ansi.Strip(screen.View()))
	}

	addr, _ = fake(t, map[string]string{
		"CoreService.Connections": `[{"host":"second.example","port":"443"}]`,
	})
	t.Setenv("CONNAIO_ADDR", addr)
	screen, load = screen.Update(tick())
	if load == nil {
		t.Fatal("refresh timer did not request connections")
	}
	screen, tick = screen.Update(load())
	if tick == nil || !strings.Contains(ansi.Strip(screen.View()), "second.example:443") {
		t.Fatalf("connection list did not refresh without a key press:\n%s", ansi.Strip(screen.View()))
	}

	screen, _ = screen.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if _, cmd := screen.Update(connectionsTickMsg(first.(connectionsMsg).session)); cmd != nil {
		t.Fatal("refresh continued after leaving connections tab")
	}
	screen, _ = screen.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
	if next, cmd := screen.Update(first); cmd != nil || strings.Contains(ansi.Strip(next.View()), "first.example") {
		t.Fatal("a stale response replaced the new connection view")
	}
}

// TestMenuNotHeldUp: with the core not answering, switching tabs returns immediately and shows loading.
func TestMenuNotHeldUp(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	t.Setenv("CONNAIO_ADDR", ln.Addr().String())
	t.Setenv("CONNAIO_TOKEN", "tok")
	var m tea.Model = newModel()
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m, _ = m.Update(contentMsg{session: 0, body: ""})
	start := time.Now()
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("n")})
	if d := time.Since(start); d > 200*time.Millisecond {
		t.Fatalf("Update held up %v", d)
	}
	if !strings.Contains(ansi.Strip(m.View()), "读取中") {
		t.Fatalf("no loading note:\n%s", ansi.Strip(m.View()))
	}
}

// feed hands msg to m, then whatever its commands bring back, as the program would.
func feed(t *testing.T, m tea.Model, msg tea.Msg) tea.Model {
	m, cmd := m.Update(msg)
	return drive(t, m, cmd)
}

// drive runs cmd and feeds back its messages, as the program would, but a text cursor's blink:
// fed back, it would tick forever.
func drive(t *testing.T, m tea.Model, cmd tea.Cmd) tea.Model {
	t.Helper()
	if cmd == nil {
		return m
	}
	got := make(chan tea.Msg, 1)
	go func() { got <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-got:
	case <-time.After(5 * time.Second):
		t.Fatalf("a command still running after 5s: %T", cmd)
	}
	switch msg := msg.(type) {
	case nil, tea.QuitMsg:
	case tea.BatchMsg:
		for _, c := range msg {
			m = drive(t, m, c)
		}
	default:
		if !strings.HasSuffix(reflect.TypeOf(msg).PkgPath(), "bubbles/cursor") {
			m = feed(t, m, msg)
		}
	}
	return m
}

// TestEnableDisable: the lines enable prints, eval'd by sh, set the variables (a quote in the
// kept no_proxy survives); disable's unset them.
func TestEnableDisable(t *testing.T) {
	addr, _ := fake(t, map[string]string{"DeviceService.Lan": `{"port":7890}`})
	t.Setenv("no_proxy", "a'b")
	var on, off strings.Builder
	if err := Main([]string{"enable", "--addr", addr, "--token", "tok"}, &on); err != nil {
		t.Fatal(err)
	}
	if err := Main([]string{"disable"}, &off); err != nil {
		t.Fatal(err)
	}
	script := on.String() + `test "$HTTPS_PROXY" = http://127.0.0.1:7890 && test "$all_proxy" = socks5h://127.0.0.1:7890 && test "$no_proxy" = "a'b" || exit 1
` + off.String() + `test -z "$http_proxy$HTTPS_PROXY$NO_PROXY" || exit 2`
	if b, err := exec.Command("sh", "-c", script).CombinedOutput(); err != nil {
		t.Fatalf("%v %s\n%s", err, b, script)
	}
}

// vpn login asks for an EasyConnect account on stdin (not a terminal here: read as lines) and
// waits for the tunnel; logout disconnects one signed in or added by hand, and refuses the rest.
func TestVPNLogin(t *testing.T) {
	addr, calls := fake(t, map[string]string{
		"ProfileService.VPNs": `[{"proxy":{"name":"校园网","type":"easyconnect"},"state":"up","needsLogin":true},` +
			`{"proxy":{"name":"家里","type":"tailscale"},"state":"up","active":true},` +
			`{"proxy":{"name":"订阅","type":"wireguard"},"state":"up","active":true,"profile":true}]`,
	})
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	io.WriteString(w, "alice\nsecret\n\n")
	w.Close()
	stdin := os.Stdin
	os.Stdin = r
	t.Cleanup(func() { os.Stdin = stdin })
	out, err := main(t, addr, "vpn", "login", "校园网")
	if err != nil || !strings.HasSuffix(out, "校园网 已连接\n") {
		t.Fatalf("%q %v", out, err)
	}
	if _, err := main(t, addr, "vpn", "logout", "家里"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"校园网", "订阅"} { // waiting to be signed in; the subscription's own
		if _, err := main(t, addr, "vpn", "logout", name); err == nil {
			t.Errorf("%s disconnected", name)
		}
	}
	want := `ProfileService.VPNs[] ProfileService.LoginVPN["校园网","alice","secret","",""] ProfileService.VPNs[] ProfileService.VPNs[] ProfileService.RemoveVPN["家里"] ProfileService.VPNs[] ProfileService.VPNs[]`
	if strings.Join(*calls, " ") != want {
		t.Errorf("calls %v", *calls)
	}
	if _, err := main(t, addr, "vpn", "login", "nope"); err == nil {
		t.Error("an unknown VPN signed in")
	}
}

// The menu shows a command's output without the table's rules: none at the ends, a blank line
// between sections.
func TestUnruled(t *testing.T) {
	got := unruled("────\n内核  运行中\n────\n隧道 a  运行中\n────\n")
	if got != "内核  运行中\n\n隧道 a  运行中" {
		t.Fatalf("%q", got)
	}
}

// profile edit changes a subscription's link, its name and interval kept; remove deletes; a local
// profile has no link to change. The menu's 删除配置 asks first.
func TestProfileEditRemove(t *testing.T) {
	addr, calls := fake(t, map[string]string{
		"ProfileService.Profiles": `{"current":"a","profiles":[{"id":"a","name":"VPS","url":"https://old/x","interval":24},{"id":"b","name":"本地"}]}`,
	})
	for _, args := range [][]string{{"profile", "edit", "VPS", "https://new/y"}, {"profile", "remove", "本地"}} {
		if _, err := main(t, addr, args...); err != nil {
			t.Fatal(args, err)
		}
	}
	if _, err := main(t, addr, "profile", "edit", "本地", "https://z"); err == nil {
		t.Error("a local profile's link edited")
	}
	t.Setenv("CONNAIO_ADDR", addr)
	t.Setenv("CONNAIO_TOKEN", "tok")
	var m tea.Model = newModel()
	m = feed(t, m, tea.WindowSizeMsg{Width: 120, Height: 40})
	m = feed(t, m, contentMsg{session: 0, body: ""})
	m = feed(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("p")})
	for range 6 { // 使用配置 → … → 删除配置
		m = feed(t, m, tea.KeyMsg{Type: tea.KeyDown})
	}
	m = feed(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	m = feed(t, m, tea.KeyMsg{Type: tea.KeyEnter}) // VPS, the one in use
	m = feed(t, m, tea.KeyMsg{Type: tea.KeyLeft})  // 删除, not the default 取消
	feed(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	var got []string
	for _, c := range *calls {
		if !strings.HasPrefix(c, "ProfileService.Profiles") && !strings.HasPrefix(c, "CoreService") {
			got = append(got, c)
		}
	}
	want := []string{`ProfileService.Edit["a","VPS","https://new/y",24]`, `ProfileService.Remove["b"]`, `ProfileService.Remove["a"]`}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("calls %v\nwant  %v", got, want)
	}
}

// tun-users: a UID or a name added once, removed by either; emptied, the list goes as [], every user
func TestTunUsers(t *testing.T) {
	addr, calls := fake(t, map[string]string{"ProfileService.Value": `[0]`})
	if out, err := main(t, addr, "tun-users"); err != nil || out != "root(0)\n" {
		t.Errorf("tun-users: %q %v", out, err)
	}
	for _, args := range [][]string{{"tun-users", "add", "1000"}, {"tun-users", "add", "root"}, {"tun-users", "remove", "root"}} {
		if _, err := main(t, addr, args...); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	var sets []string
	for _, c := range *calls {
		if strings.Contains(c, "Set") {
			sets = append(sets, c)
		}
	}
	want := []string{`ProfileService.Set["tun.include-uid",[0,1000]]`, `ProfileService.Set["tun.include-uid",[]]`}
	if strings.Join(sets, " ") != strings.Join(want, " ") {
		t.Errorf("sets %v\nwant %v", sets, want)
	}
	if _, err := main(t, addr, "tun-users", "add", "no-such-user-x"); err == nil {
		t.Error("an unknown user accepted")
	}
	addr, _ = fake(t, map[string]string{"ProfileService.Value": `{}`})
	if out, err := main(t, addr, "tun-users"); err != nil || out != "全部用户\n" {
		t.Errorf("unset: %q %v", out, err)
	}
}

// TestMenuAligned: every rendered line matches window width/height across sizes, and the rounded
// card borders run straight down on both edges for viewport, list, and form views.
func TestMenuAligned(t *testing.T) {
	hd := head{mode: "规则", color: cAccent, parts: []part{{"服务", "运行中", cOK}, {"内核", "v1.19.32", ""}, {"配置", "机场A", ""}}}
	for _, size := range [][2]int{{120, 34}, {80, 24}, {200, 50}, {90, 16}, {60, 12}, {40, 8}, {24, 6}} {
		for _, tab := range []int{0, 4, len(tabs) - 1} {
			m := model{w: size[0], h: size[1], tab: tab, head: hd, vp: viewport.New(0, 0)}
			m.layout()
			m.vp.SetContent(renderHelp(m.innerW()))
			screens := map[string]string{"viewport": m.View()}

			m.list = &listView{
				header: "TUN 模式    开启",
				items:  []listItem{{label: "接管全部流量"}, {label: "关闭全部接管"}},
			}
			screens["list"] = m.View()

			m.list = nil
			val := ""
			m.openForm("添加订阅", nil, huh.NewInput().Title("订阅地址").Value(&val))
			screens["form"] = m.View()

			pad := m.outerPadX()
			rightEdge := pad + m.frameW() - 1
			cardTop := m.topPad() + 1 + m.tabGap() + 1
			cardBot := cardTop + m.cardOuterH() - 1

			for name, v := range screens {
				lines := strings.Split(ansi.Strip(v), "\n")
				if len(lines) != m.h {
					t.Errorf("%v tab=%d %s: %d lines, want %d", size, tab, name, len(lines), m.h)
					continue
				}
				for i, l := range lines {
					if w := ansi.StringWidth(l); w != m.w {
						t.Errorf("%v tab=%d %s line %d: width %d, want %d: %q", size, tab, name, i, w, m.w, l)
					}
				}
				if ansi.Cut(lines[cardTop], pad, pad+1) != "╭" || ansi.Cut(lines[cardTop], rightEdge, rightEdge+1) != "╮" {
					t.Errorf("%v tab=%d %s: top border misaligned: %q", size, tab, name, lines[cardTop])
				}
				if ansi.Cut(lines[cardBot], pad, pad+1) != "╰" || ansi.Cut(lines[cardBot], rightEdge, rightEdge+1) != "╯" {
					t.Errorf("%v tab=%d %s: bottom border misaligned: %q", size, tab, name, lines[cardBot])
				}
				for r := cardTop + 1; r < cardBot; r++ {
					if ansi.Cut(lines[r], pad, pad+1) != "│" || ansi.Cut(lines[r], rightEdge, rightEdge+1) != "│" {
						t.Errorf("%v tab=%d %s line %d: side borders misaligned: %q", size, tab, name, r, lines[r])
					}
				}
				if name == "list" && m.gutter() == 2 && m.innerH() >= 8 {
					textCol := pad + 1 + m.cardPadX() + m.gutter()
					bodyRow := cardTop + 1 + m.cardPadY()
					for _, check := range []struct {
						row    int
						prefix string
					}{
						{bodyRow, "TUN 模式"},
						{bodyRow + 2, "───"},
						{bodyRow + 4, "接管全部流量"},
						{bodyRow + 6, "关闭全部接管"},
					} {
						got := ansi.Cut(lines[check.row], textCol, textCol+ansi.StringWidth(check.prefix))
						if got != check.prefix {
							t.Errorf("%v list row %d col %d = %q, want %q (line %q)", size, check.row, textCol, got, check.prefix, lines[check.row])
						}
					}
				}
			}
		}
	}
}

func TestResources(t *testing.T) {
	addr, calls := fake(t, map[string]string{
		"CoreService.Resources":      `[{"name":"ai_non_ip","kind":"rule","vehicle":"HTTP","count":42,"updatedAt":"2026-12-08T10:00:00Z"},{"name":"local_rules","kind":"rule","vehicle":"File","count":5}]`,
		"CoreService.UpdateResource": `null`,
		"CoreService.UpdateGeo":      `null`,
	})
	out, err := main(t, addr, "resources")
	if err != nil || !strings.Contains(out, "ai_non_ip") || !strings.Contains(out, "42 条") {
		t.Fatalf("resources: %q %v", out, err)
	}
	*calls = nil
	out, err = main(t, addr, "resources", "update")
	if err != nil || !strings.Contains(out, "已更新 1 个") {
		t.Fatalf("resources update: %q %v", out, err)
	}
	out, err = main(t, addr, "resources", "update", "ai_non_ip")
	if err != nil || !strings.Contains(out, "已更新 ai_non_ip") {
		t.Fatalf("resources update ai_non_ip: %q %v", out, err)
	}
	if _, err := main(t, addr, "resources", "update", "local_rules"); err == nil {
		t.Fatal("updating File resource should fail")
	}
	out, err = main(t, addr, "resources", "geo")
	if err != nil || !strings.Contains(out, "GeoIP 数据库已更新") {
		t.Fatalf("resources geo: %q %v", out, err)
	}
	want := []string{
		`CoreService.Resources[]`,
		`CoreService.UpdateResource["rule","ai_non_ip"]`,
		`CoreService.Resources[]`,
		`CoreService.UpdateResource["rule","ai_non_ip"]`,
		`CoreService.Resources[]`,
		`CoreService.UpdateGeo[]`,
	}
	if !slices.Equal(*calls, want) {
		t.Fatalf("calls = %v, want %v", *calls, want)
	}
}

func TestUniqueCallIDs(t *testing.T) {
	var mu sync.Mutex
	seen := map[string]bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Args struct {
				CallID string `json:"call-id"`
			} `json:"args"`
		}
		b, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(b, &req); err != nil {
			t.Errorf("unmarshal: %v", err)
		}
		mu.Lock()
		if seen[req.Args.CallID] {
			t.Errorf("duplicate call-id: %q", req.Args.CallID)
		}
		seen[req.Args.CallID] = true
		mu.Unlock()
		io.WriteString(w, "{}")
	}))
	defer srv.Close()
	c := &client{base: srv.URL, token: "tok", http: srv.Client()}
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := c.call(nil, "CoreService.Status"); err != nil {
				t.Errorf("call failed: %v", err)
			}
		}()
	}
	wg.Wait()
	if len(seen) != 16 {
		t.Fatalf("unique call-ids = %d, want 16", len(seen))
	}
}
