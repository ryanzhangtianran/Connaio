// Package cli is the headless build's command line: commands that drive a running instance through
// its port (--listen), calling the services by method name (POST /wails/runtime).
package cli

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/x/ansi"
	"golang.org/x/term"
)

// Usage is the command line's help, printed by connaio help: the commands with what each does, the
// descriptions in one column by display width (a Chinese placeholder takes two).
var Usage = usage(`用法：connaio [命令] [选项] [参数]

直接运行打开管理界面；带 --listen 时启动后台服务。
选项：--addr 地址（默认 127.0.0.1:9090）、--token 令牌、--data-dir 目录。`, [][2]string{
	{"status", "运行状态"},
	{"mode [rule|global|direct]", "查看或切换出站模式"},
	{"groups [-a]", "策略组及当前节点（-a 列出全部节点）"},
	{"select <策略组> <节点>", "切换节点"},
	{"test <策略组>", "测试策略组延迟"},
	{"profiles", "配置列表"},
	{"profile use <名称>", "使用配置"},
	{"profile update <名称>", "更新订阅"},
	{"profile add <URL> [名称]", "添加订阅"},
	{"profile edit <名称> <URL>", "修改订阅地址"},
	{"profile remove <名称>", "删除配置"},
	{"resources [update [名称]|geo]", "查看或更新规则集/节点集与 GeoIP 数据库"},
	{"tunnels", "反向隧道"},
	{"tunnel start|stop <名称>", "启动或停止隧道"},
	{"vpns", "VPN 状态"},
	{"vpn reconnect <名称>", "重新连接 VPN"},
	{"vpn login <名称>", "登录订阅中的 VPN（EasyConnect/Ruijie 在此输入账号，Tailscale 给出登录链接）"},
	{"vpn logout <名称>", "退出登录（断开 VPN）"},
	{"enhanced [on|off]", "查看、开启或关闭 TUN 模式"},
	{"partial [on|off]", "查看、开启或关闭部分 TUN"},
	{"partial add|remove <程序>", "添加或移除部分 TUN 接管的程序"},
	{"tun-users [add|remove <用户>]", "查看、添加或移除走 TUN 的用户（用户名或 UID，仅 Linux；不设则全部用户）"},
	{"connections", "当前连接"},
	{"close-all", "断开全部连接"},
	{"restart", "重启内核"},
	{"update", "检查并安装新版本（校验 SHA-256）"},
	{"run <命令> [参数]", "经代理运行命令，无需 export"},
	{"enable", "当前终端设置代理变量（bash；未经安装脚本时用 eval \"$(connaio enable)\"）"},
	{"disable", "当前终端取消代理变量"},
})

func usage(intro string, commands [][2]string) string {
	w := 0
	for _, c := range commands {
		w = max(w, displayWidth(c[0]))
	}
	var b strings.Builder
	b.WriteString(intro + "\n\n")
	for _, c := range commands {
		b.WriteString("  " + c[0] + strings.Repeat(" ", w-displayWidth(c[0])+3) + c[1] + "\n")
	}
	return b.String()
}

// svc prefixes a service method's name as Wails binds it.
const svc = "github.com/ryanzhangtianran/Connaio/internal/app."

// client calls a running instance's services through its web front at base with token.
type client struct {
	base, token string
	http        *http.Client
}

var callSeq atomic.Uint64

// call calls svc+method with args into out: a string result comes as text, the rest as JSON.
func (c *client) call(out any, method string, args ...any) error {
	if args == nil {
		args = []any{}
	}
	id := fmt.Sprintf("cli-%d-%d", os.Getpid(), callSeq.Add(1))
	body, err := json.Marshal(map[string]any{"object": 0, "method": 0, "args": map[string]any{"call-id": id, "methodName": svc + method, "args": args}})
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, c.base+"/wails/runtime", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-wails-client-id", "cli")
	req.AddCookie(&http.Cookie{Name: "connaio_token", Value: c.token})
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("连不上 Connaio（%s）：%w", c.base, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return errors.New("访问令牌不正确：用 sudo 运行，或用 --token 指定")
	case resp.StatusCode != http.StatusOK:
		var e struct{ Message string }
		if json.Unmarshal(b, &e) == nil && e.Message != "" {
			return errors.New(e.Message)
		}
		return fmt.Errorf("%s：%s", method, strings.TrimSpace(string(b)))
	}
	if s, ok := out.(*string); ok && strings.HasPrefix(resp.Header.Get("Content-Type"), "text/plain") {
		*s = string(b)
		return nil
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(b, out)
}

// token is the given one, else the one in the data directory: dir's, else the system service's,
// else the user's.
func token(given, dir string) (string, error) {
	if given != "" {
		return given, nil
	}
	var dirs []string
	if dir != "" {
		dirs = []string{dir}
	} else {
		dirs = []string{"/var/lib/connaio-server", "/var/lib/connaio-web"}
		if c, err := os.UserConfigDir(); err == nil {
			dirs = append(dirs, filepath.Join(c, "Connaio"))
		}
	}
	var errs []error
	perm, allNotExist := false, true
	for _, d := range dirs {
		for _, name := range []string{"token", "web-token"} {
			b, err := os.ReadFile(filepath.Join(d, name))
			if err == nil {
				return strings.TrimSpace(string(b)), nil
			}
			if errors.Is(err, os.ErrPermission) {
				perm = true
			}
			if !errors.Is(err, os.ErrNotExist) {
				allNotExist = false
			}
			errs = append(errs, err)
		}
	}
	switch {
	case perm:
		return "", errors.New("无权限读取访问令牌（试试 sudo，或用 --token 指定）")
	case allNotExist:
		return "", errors.New("后台服务未启动（或通过 --token 指定访问令牌）")
	}
	return "", fmt.Errorf("读不到访问令牌：%w", errors.Join(errs...))
}

// Main runs one command, args after the command's name included, writing to out.
func Main(args []string, out io.Writer) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(out, Usage)
		return nil
	}
	if args[0] == "run" { // what follows is the command's own, flags too: nothing parsed here
		return runProxied(args[1:])
	}
	if args[0] == "disable" { // needs no running instance
		fmt.Fprint(out, unsetLines())
		return nil
	}
	name := args[0]
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	addr := fs.String("addr", defaultAddr(), "")
	given := fs.String("token", os.Getenv("CONNAIO_TOKEN"), "")
	dir := fs.String("data-dir", "", "")
	all := fs.Bool("a", false, "")
	// flags anywhere: before, between or after the arguments
	var positional []string
	for rest := args[1:]; ; {
		if err := fs.Parse(rest); err != nil {
			return fmt.Errorf("%w\n\n%s", err, Usage)
		}
		if rest = fs.Args(); len(rest) == 0 {
			break
		}
		positional, rest = append(positional, rest[0]), rest[1:]
	}
	c, err := connect(*addr, *given, *dir)
	if err != nil {
		return err
	}
	return run(c, name, positional, *all, *addr, out)
}

// processesKey is the override's list of the programs partial TUN captures, as the TUN page edits it.
const processesKey = "capture.processes"

// programs is that list. Never set, it comes back as {} (an unset value, as Wails sends it), not a
// list: read as none, as the TUN page does.
func (c *client) programs() ([]string, error) {
	list, err := c.list(processesKey)
	var out []string
	for _, p := range list {
		if s, ok := p.(string); ok {
			out = append(out, s)
		}
	}
	return out, err
}

// list is the setting at key as a list; unset reads as none.
func (c *client) list(key string) ([]any, error) {
	var v any
	if err := c.call(&v, "ProfileService.Value", key); err != nil {
		return nil, err
	}
	list, _ := v.([]any)
	return list, nil
}

// uidsKey is the TUN's include-uid: only these users' traffic goes through it (Linux auto-route).
const uidsKey = "tun.include-uid"

// tunUIDs is that list; empty, TUN takes every user.
func (c *client) tunUIDs() ([]uint32, error) {
	list, err := c.list(uidsKey)
	var out []uint32
	for _, x := range list {
		if f, ok := x.(float64); ok {
			out = append(out, uint32(f))
		}
	}
	return out, err
}

// lookupUID is a user given by name or UID, as this machine knows it: the CLI runs beside the core.
func lookupUID(s string) (uint32, error) {
	if n, err := strconv.ParseUint(s, 10, 32); err == nil {
		return uint32(n), nil
	}
	u, err := user.Lookup(s)
	if err != nil {
		return 0, fmt.Errorf("没有 %s 这个用户", s)
	}
	n, err := strconv.ParseUint(u.Uid, 10, 32)
	return uint32(n), err
}

// uidLabel is a UID with its user's name when there is one: alice(1000).
func uidLabel(uid uint32) string {
	id := strconv.FormatUint(uint64(uid), 10)
	if u, err := user.LookupId(id); err == nil {
		return u.Username + "(" + id + ")"
	}
	return id
}

// listenFile is where install.sh keeps the service's listen address, read by its unit and init script.
const listenFile = "/etc/default/connaio"

// userListenFile is where install.sh run without root keeps this user's instance's listen address.
const userListenFile = "Connaio/connaio.env"

// defaultAddr is the running instance's address: CONNAIO_ADDR, else this user's own instance's,
// else the service's.
func defaultAddr() string {
	file := listenFile
	if c, err := os.UserConfigDir(); err == nil {
		if _, err := os.Stat(filepath.Join(c, userListenFile)); err == nil {
			file = filepath.Join(c, userListenFile)
		}
	}
	return cmp.Or(os.Getenv("CONNAIO_ADDR"), listenAddr(file))
}

// listenAddr is where to reach the address file's CONNAIO_LISTEN: on loopback when it is every
// address (0.0.0.0, [::] or no host); 127.0.0.1:9090 without one.
func listenAddr(file string) string {
	b, _ := os.ReadFile(file)
	for _, l := range strings.Split(string(b), "\n") {
		v, ok := strings.CutPrefix(strings.TrimSpace(l), "CONNAIO_LISTEN=")
		if !ok {
			continue
		}
		host, port, err := net.SplitHostPort(strings.Trim(v, `"'`))
		if err != nil {
			break
		}
		if ip := net.ParseIP(host); host == "" || ip != nil && ip.IsUnspecified() {
			host = "127.0.0.1"
		}
		return net.JoinHostPort(host, port)
	}
	return "127.0.0.1:9090"
}

// connect is a client of the instance at addr, with the token given or the data directory's.
func connect(addr, given, dir string) (*client, error) {
	tok, err := token(given, dir)
	if err != nil {
		return nil, err
	}
	// minutes: adding a subscription downloads it, checks it and has the core load it (core.Reload)
	return &client{base: "http://" + addr, token: tok, http: &http.Client{Timeout: 3 * time.Minute}}, nil
}

var (
	modeLabel  = map[string]string{"rule": "规则", "global": "全局", "direct": "直连"}
	stateLabel = map[string]string{"running": "运行中", "connecting": "连接中", "retrying": "重试中", "stopped": "已停止"}
	vpnLabel   = map[string]string{"up": "已连接", "connecting": "连接中", "login": "待登录", "down": "未连接"}
)

// profileEntry is what the commands read of a profile.
type profileEntry struct {
	ID, Name, URL string
	Interval      int // auto-update hours, kept as it is when the link is edited
	UpdatedAt     time.Time
}

type group struct {
	Name, Type, Now string
	All             []struct {
		Name  string
		Delay int
	}
}

type resourceEntry struct {
	Name, Kind, Vehicle, UpdatedAt string
	Count                          int
}

// vpnState is what the commands read of a VPN.
type vpnState struct {
	Proxy      map[string]any
	State      string
	AuthURL    string
	NeedsLogin bool
	Active     bool
	Profile    bool
}

// connected says v can be disconnected: in the override, signed in or added by hand; a
// subscription's own node isn't (RemoveVPN leaves it be), nor one waiting to be signed in.
func (v vpnState) connected() bool { return v.Active && !v.NeedsLogin && !v.Profile }

// vpnLogout disconnects a VPN, saying so when there is nothing to disconnect.
func vpnLogout(c *client, name string) error {
	vpns, err := listVPNs(c)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(vpns, func(v vpnState) bool { return v.Proxy["name"] == name })
	switch {
	case i < 0:
		return errors.New("没有名为 " + name + " 的 VPN")
	case vpns[i].NeedsLogin:
		return errors.New(name + " 未登录")
	case !vpns[i].connected():
		return errors.New(name + " 来自订阅，无法断开；可在 VPN 页删除")
	}
	return c.call(nil, "ProfileService.RemoveVPN", name)
}

func listVPNs(c *client) ([]vpnState, error) {
	var vpns []vpnState
	err := c.call(&vpns, "ProfileService.VPNs")
	return vpns, err
}

// vpnLogin signs in a profile's VPN: EasyConnect asks for the account here, then waits for the
// tunnel; Tailscale prints its login link once the core has it.
func vpnLogin(c *client, name string, out io.Writer) error {
	vpns, err := listVPNs(c)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(vpns, func(v vpnState) bool { return v.Proxy["name"] == name })
	if i < 0 {
		return errors.New("没有名为 " + name + " 的 VPN")
	}
	if !vpns[i].NeedsLogin {
		return errors.New(name + " 无需登录；重新登录请先 connaio vpn logout " + name)
	}
	var user, pass, totp string
	if typ := vpns[i].Proxy["type"]; typ == "easyconnect" || typ == "ruijie" {
		in := bufio.NewReader(os.Stdin)
		ask := func(label string, hidden bool) (string, error) {
			fmt.Fprint(out, label)
			if fd := int(os.Stdin.Fd()); hidden && term.IsTerminal(fd) {
				b, err := term.ReadPassword(fd)
				fmt.Fprintln(out)
				return string(b), err
			}
			line, err := in.ReadString('\n')
			if err != nil && !errors.Is(err, io.EOF) {
				return "", err
			}
			return strings.TrimSpace(line), nil
		}
		if user, err = ask("用户名：", false); err == nil {
			if pass, err = ask("密码：", true); err == nil && typ == "easyconnect" {
				totp, err = ask("TOTP 密钥（没有则直接回车）：", true)
			}
		}
		if err != nil {
			return err
		}
	}
	return signIn(c, name, user, pass, totp, out)
}

// signIn signs a VPN in with the account given, then waits up to 30s for its tunnel, or for a
// Tailscale one's login link, and says which.
func signIn(c *client, name, user, pass, totp string, out io.Writer) error {
	if err := c.call(nil, "ProfileService.LoginVPN", name, user, pass, totp, ""); err != nil {
		return err
	}
	var vpns []vpnState
	var err error
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(time.Second) {
		if vpns, err = listVPNs(c); err != nil {
			return err
		}
		i := slices.IndexFunc(vpns, func(v vpnState) bool { return v.Proxy["name"] == name })
		switch {
		case i < 0:
		case vpns[i].State == "up":
			fmt.Fprintln(out, name+" 已连接")
			return nil
		case vpns[i].State == "login" && vpns[i].AuthURL != "":
			fmt.Fprintln(out, "在浏览器中打开以下链接登录 "+name+"：\n"+vpns[i].AuthURL)
			return nil
		}
	}
	fmt.Fprintln(out, "30 秒内未连上：用 connaio vpns 查看状态；账号有误时先 connaio vpn logout 再登录")
	return nil
}

func need(args []string, n int, form string) error {
	if len(args) < n {
		return fmt.Errorf("用法：connaio %s", form)
	}
	return nil
}

// run runs command name with its arguments through c.
func run(c *client, name string, args []string, all bool, addr string, out io.Writer) error {
	tw := &table{out: out}
	defer tw.flush()
	switch name {
	case "status":
		var st struct {
			Running bool
			Version string
			Error   string
		}
		var mode, enhanced string
		var profiles struct {
			Current  string
			Profiles []struct{ ID, Name string }
		}
		var tunnels []struct{ Name, State string }
		if err := c.call(&st, "CoreService.Status"); err != nil {
			return err
		}
		if st.Running { // the rest asks the core
			for _, e := range []error{c.call(&mode, "CoreService.Mode"), c.call(&enhanced, "EnhancedService.Mode"),
				c.call(&profiles, "ProfileService.Profiles"), c.call(&tunnels, "CoreService.ReverseTunnels")} {
				if e != nil {
					return e
				}
			}
		}
		core := "未运行"
		if st.Running {
			core = "运行中（" + st.Version + "）"
		} else if st.Error != "" {
			core = "未运行：" + st.Error
		}
		profile := "—"
		for _, p := range profiles.Profiles {
			if p.ID == profiles.Current {
				profile = p.Name
			}
		}
		tw.rule()
		tw.row("内核", core)
		tw.row("出站模式", cmp.Or(modeLabel[mode], mode, "—"))
		tw.row("TUN 模式", enhancedLabel(enhanced))
		tw.row("配置", profile)
		tw.rule()
		for _, t := range tunnels {
			tw.row("隧道 "+t.Name, cmp.Or(stateLabel[t.State], t.State))
		}
		if len(tunnels) > 0 {
			tw.rule()
		}
	case "mode":
		if len(args) == 0 {
			var mode string
			if err := c.call(&mode, "CoreService.Mode"); err != nil {
				return err
			}
			fmt.Fprintln(out, cmp.Or(modeLabel[mode], mode))
			return nil
		}
		mode := args[0]
		for k, v := range modeLabel {
			if v == mode {
				mode = k
			}
		}
		if modeLabel[mode] == "" {
			return errors.New("用法：connaio mode rule|global|direct")
		}
		return c.call(nil, "CoreService.SetMode", mode)
	case "groups":
		var groups []group
		if err := c.call(&groups, "CoreService.Groups"); err != nil {
			return err
		}
		for _, g := range groups {
			if g.Name == "GLOBAL" {
				continue
			}
			tw.row(g.Name, g.Type, "→ "+cmp.Or(g.Now, "—"))
			if all {
				for _, p := range g.All {
					mark := " "
					if p.Name == g.Now {
						mark = "*"
					}
					tw.row("  "+mark+" "+p.Name, delay(p.Delay))
				}
			}
		}
	case "select":
		if err := need(args, 2, "select <策略组> <节点>"); err != nil {
			return err
		}
		return c.call(nil, "CoreService.Select", args[0], args[1])
	case "test":
		if err := need(args, 1, "test <策略组>"); err != nil {
			return err
		}
		var delays map[string]int
		if err := c.call(&delays, "CoreService.TestGroup", args[0]); err != nil {
			return err
		}
		names := make([]string, 0, len(delays))
		for n := range delays {
			names = append(names, n)
		}
		slices.SortFunc(names, func(a, b string) int {
			return cmp.Or(cmp.Compare(rank(delays[a]), rank(delays[b])), strings.Compare(a, b))
		})
		for _, n := range names {
			tw.row(n, delay(delays[n]))
		}
	case "profiles", "profile":
		var profiles struct {
			Current  string
			Profiles []profileEntry
		}
		if err := c.call(&profiles, "ProfileService.Profiles"); err != nil {
			return err
		}
		if name == "profiles" {
			for _, p := range profiles.Profiles {
				mark, source := " ", "本地"
				if p.URL != "" {
					source = hostOf(p.URL) // the link holds its token: not shown on a screen others may see
				}
				if p.ID == profiles.Current {
					mark = "*"
				}
				tw.row(mark+" "+p.Name, source, p.UpdatedAt.Local().Format("2006-01-02 15:04"))
			}
			return nil
		}
		if len(args) >= 2 && args[0] == "add" {
			n := cmp.Or(strings.Join(args[2:], " "), hostOf(args[1]))
			return c.call(nil, "ProfileService.Add", n, args[1])
		}
		const form = "profile use|update|remove <名称>，profile edit <名称> <URL>，或 profile add <URL> [名称]"
		if err := need(args, 2, form); err != nil {
			return err
		}
		i := slices.IndexFunc(profiles.Profiles, func(p profileEntry) bool { return p.ID == args[1] || p.Name == args[1] })
		if i < 0 {
			return fmt.Errorf("没有名为 %s 的配置", args[1])
		}
		p := profiles.Profiles[i]
		switch args[0] {
		case "use":
			return c.call(nil, "ProfileService.Select", p.ID)
		case "update":
			return c.call(nil, "ProfileService.Update", p.ID)
		case "remove":
			return c.call(nil, "ProfileService.Remove", p.ID)
		case "edit":
			switch {
			case len(args) < 3:
				return errors.New("用法：connaio profile edit <名称> <URL>")
			case p.URL == "":
				return fmt.Errorf("%s 是本地配置，没有订阅地址", p.Name)
			}
			return c.call(nil, "ProfileService.Edit", p.ID, p.Name, args[2], p.Interval)
		}
		return errors.New("用法：connaio " + form)
	case "resources":
		var res []resourceEntry
		if len(args) == 1 && args[0] == "geo" {
			if err := c.call(nil, "CoreService.UpdateGeo"); err != nil {
				return err
			}
			fmt.Fprintln(out, "GeoIP 数据库已更新")
			return nil
		}
		if err := c.call(&res, "CoreService.Resources"); err != nil {
			return err
		}
		if len(args) == 0 {
			if len(res) == 0 {
				fmt.Fprintln(out, "暂无规则集或节点集")
				return nil
			}
			for _, r := range res {
				kind := "规则集"
				unit := "条"
				if r.Kind == "proxy" {
					kind, unit = "节点集", "个"
				}
				src := r.Vehicle
				if r.Vehicle == "HTTP" && r.UpdatedAt != "" {
					if t, err := time.Parse(time.RFC3339Nano, r.UpdatedAt); err == nil {
						src = t.Local().Format("2006-01-02 15:04")
					}
				}
				tw.row(r.Name, kind, fmt.Sprintf("%d %s", r.Count, unit), src)
			}
			return nil
		}
		if args[0] != "update" || len(args) > 2 {
			return errors.New("用法：connaio resources [update [名称]|geo]")
		}
		if len(args) == 2 {
			target := args[1]
			i := slices.IndexFunc(res, func(r resourceEntry) bool { return r.Name == target })
			if i < 0 {
				return fmt.Errorf("没有名为 %s 的规则集或节点集", target)
			}
			if res[i].Vehicle != "HTTP" {
				return fmt.Errorf("%s 不是远程资源，无需更新", target)
			}
			if err := c.call(nil, "CoreService.UpdateResource", res[i].Kind, res[i].Name); err != nil {
				return err
			}
			fmt.Fprintf(out, "已更新 %s\n", res[i].Name)
			return nil
		}
		updated := 0
		var errs []error
		for _, r := range res {
			if r.Vehicle != "HTTP" {
				continue
			}
			if err := c.call(nil, "CoreService.UpdateResource", r.Kind, r.Name); err != nil {
				errs = append(errs, fmt.Errorf("%s：%w", r.Name, err))
				continue
			}
			updated++
		}
		if updated == 0 && len(errs) == 0 {
			fmt.Fprintln(out, "没有可更新的远程规则集或节点集")
			return nil
		}
		fmt.Fprintf(out, "已更新 %d 个规则集/节点集\n", updated)
		return errors.Join(errs...)
	case "tunnels":
		var tunnels []struct {
			Name, State, Error string
			Forwards           []struct{ Remote, Local string }
		}
		if err := c.call(&tunnels, "CoreService.ReverseTunnels"); err != nil {
			return err
		}
		if len(tunnels) == 0 {
			fmt.Fprintln(out, "暂无隧道")
		}
		for _, t := range tunnels {
			tw.row(t.Name, cmp.Or(stateLabel[t.State], t.State), t.Error)
			for _, f := range t.Forwards {
				tw.row("  " + f.Remote + " → " + f.Local)
			}
		}
	case "tunnel":
		if err := need(args, 2, "tunnel start|stop <名称>"); err != nil {
			return err
		}
		if args[0] != "start" && args[0] != "stop" {
			return errors.New("用法：connaio tunnel start|stop <名称>")
		}
		return c.call(nil, "ProfileService.SetTunnelDisabled", args[1], args[0] == "stop")
	case "vpns":
		vpns, err := listVPNs(c)
		if err != nil {
			return err
		}
		if len(vpns) == 0 {
			fmt.Fprintln(out, "暂无 VPN")
		}
		for _, v := range vpns {
			tw.row(fmt.Sprint(v.Proxy["name"]), fmt.Sprint(v.Proxy["type"]), cmp.Or(vpnLabel[v.State], v.State, "—"))
		}
	case "vpn":
		form := "vpn reconnect|login|logout <名称>"
		if err := need(args, 2, form); err != nil {
			return err
		}
		switch args[0] {
		case "reconnect":
			return c.call(nil, "ProfileService.ReconnectVPN", args[1])
		case "logout":
			return vpnLogout(c, args[1])
		case "login":
			return vpnLogin(c, args[1], out)
		}
		return errors.New("用法：connaio " + form)
	case "enhanced":
		if len(args) == 0 {
			var mode string
			if err := c.call(&mode, "EnhancedService.Mode"); err != nil {
				return err
			}
			fmt.Fprintln(out, enhancedLabel(mode))
			return nil
		}
		if args[0] != "on" && args[0] != "off" {
			return errors.New("用法：connaio enhanced on|off")
		}
		return c.call(nil, "EnhancedService.SetFull", args[0] == "on")
	case "partial":
		var on bool
		if err := c.call(&on, "EnhancedService.Partial"); err != nil {
			return err
		}
		apps, err := c.programs()
		if err != nil {
			return err
		}
		if len(args) == 0 {
			tw.row("部分 TUN", map[bool]string{true: "开启", false: "关闭"}[on])
			tw.row("程序", cmp.Or(strings.Join(apps, "、"), "—"))
			return nil
		}
		switch {
		case args[0] == "on" || args[0] == "off":
			return c.call(nil, "EnhancedService.SetPartial", args[0] == "on")
		case (args[0] == "add" || args[0] == "remove") && len(args) == 2:
			// names compared as the TUN page does, ignoring case
			i := slices.IndexFunc(apps, func(a string) bool { return strings.EqualFold(a, args[1]) })
			switch {
			case args[0] == "add" && i < 0:
				apps = append(apps, args[1])
			case args[0] == "remove" && i >= 0:
				apps = slices.Delete(apps, i, i+1)
			default:
				return nil // already as asked
			}
			return c.call(nil, "ProfileService.Set", processesKey, apps)
		}
		return errors.New("用法：connaio partial [on|off]，或 partial add|remove <程序>")
	case "tun-users":
		uids, err := c.tunUIDs()
		if err != nil {
			return err
		}
		if len(args) == 0 {
			var names []string
			for _, u := range uids {
				names = append(names, uidLabel(u))
			}
			fmt.Fprintln(out, cmp.Or(strings.Join(names, "、"), "全部用户"))
			return nil
		}
		if len(args) != 2 || args[0] != "add" && args[0] != "remove" {
			return errors.New("用法：connaio tun-users [add|remove <用户>]")
		}
		uid, err := lookupUID(args[1])
		if err != nil {
			return err
		}
		i := slices.Index(uids, uid)
		switch {
		case args[0] == "add" && i < 0:
			uids = append(uids, uid)
		case args[0] == "remove" && i >= 0:
			uids = slices.Delete(uids, i, i+1)
		default:
			return nil // already as asked
		}
		return c.call(nil, "ProfileService.Set", uidsKey, uids) // never nil here: an emptied list goes as [], every user again
	case "connections":
		var conns []struct {
			Process, App, Source, Host, Port, Rule, Chain string
			Upload, Download                              int64
		}
		if err := c.call(&conns, "CoreService.Connections"); err != nil {
			return err
		}
		if len(conns) == 0 {
			fmt.Fprintln(out, "当前没有连接")
			return nil
		}
		tw.row("应用", "目标", "规则", "策略", "流量")
		tw.rule()
		for _, x := range conns {
			tw.row(cmp.Or(x.App, x.Process, x.Source, "—"), x.Host+":"+x.Port, cmp.Or(x.Rule, "—"), cmp.Or(x.Chain, "DIRECT"), "↑"+size(x.Upload)+" ↓"+size(x.Download))
		}
	case "close-all":
		return c.call(nil, "CoreService.CloseAll")
	case "restart":
		return c.call(nil, "CoreService.Restart")
	case "update":
		var u struct {
			Current string `json:"current"`
			Latest  string `json:"latest"`
			Newer   bool   `json:"newer"`
		}
		if err := c.call(&u, "SettingsService.CheckUpdate"); err != nil {
			return err
		}
		if !u.Newer {
			fmt.Fprintf(out, "已是最新版本（%s）\n", u.Current)
			return nil
		}
		fmt.Fprintf(out, "正在更新 %s → %s（校验 SHA-256）…\n", u.Current, u.Latest)
		c.http.Timeout = 10 * time.Minute
		if err := c.call(nil, "SettingsService.InstallUpdate"); err != nil {
			return err
		}
		fmt.Fprintf(out, "已安装 %s，服务正在重启\n", u.Latest)
		return nil
	case "enable":
		port, err := c.proxyPort()
		if err != nil {
			return err
		}
		fmt.Fprint(out, exportLines(os.Environ(), port))
	default:
		return fmt.Errorf("没有 %s 这个命令\n\n%s", name, Usage)
	}
	return nil
}

// table writes rows with their columns aligned by display width: tabwriter counts a Chinese
// character as one column where the terminal shows two.
type table struct {
	out  io.Writer
	rows [][]string
}

func (t *table) row(cells ...string) { t.rows = append(t.rows, cells) }

// rule adds a line, as wide as the table.
func (t *table) rule() { t.rows = append(t.rows, nil) }

func (t *table) flush() {
	var widths []int
	for _, r := range t.rows {
		for i, c := range r {
			if i == len(widths) {
				widths = append(widths, 0)
			}
			widths[i] = max(widths[i], displayWidth(c))
		}
	}
	width := 2 * max(len(widths)-1, 0)
	for _, w := range widths {
		width += w
	}
	for _, r := range t.rows {
		if r == nil {
			fmt.Fprintln(t.out, strings.Repeat("─", max(width, 32)))
			continue
		}
		var b strings.Builder
		for i, c := range r {
			b.WriteString(c)
			if i < len(r)-1 {
				b.WriteString(strings.Repeat(" ", widths[i]-displayWidth(c)+2))
			}
		}
		fmt.Fprintln(t.out, strings.TrimRight(b.String(), " "))
	}
	t.rows = nil
}

func displayWidth(s string) int { return ansi.StringWidth(s) }

func enhancedLabel(mode string) string {
	switch mode {
	case "tun":
		return "开启（全部流量）"
	case "process-tun":
		return "部分应用"
	}
	return "关闭"
}

// rank puts failed tests (0) last.
func rank(ms int) int {
	if ms <= 0 {
		return 1 << 30
	}
	return ms
}

func delay(ms int) string {
	if ms <= 0 {
		return "—"
	}
	return fmt.Sprintf("%d ms", ms)
}

func size(b int64) string {
	switch {
	case b < 1000:
		return fmt.Sprintf("%d B", b)
	case b < 1000*1000:
		return fmt.Sprintf("%.0f KB", float64(b)/1000)
	case b < 1000*1000*1000:
		return fmt.Sprintf("%.1f MB", float64(b)/1e6)
	}
	return fmt.Sprintf("%.2f GB", float64(b)/1e9)
}

// hostOf names a subscription after its link's host.
func hostOf(link string) string {
	if u, err := url.Parse(link); err == nil && u.Hostname() != "" {
		return u.Hostname()
	}
	return "订阅"
}
