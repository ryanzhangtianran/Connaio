package app

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/ryanzhangtianran/Connaio/internal/profile"
)

// VPN is one VPN as the page sees it: the node, the rules that send traffic to it, and the subnet
// group that bypasses it on chosen networks. Connected ones live in the override as ordinary user
// items, so the rules and proxies pages show the same things; every one is also kept as a draft in
// the settings, so 断开 and 连接 need no retyping.
type VPN struct {
	Proxy map[string]any `json:"proxy"`
	Rules []string       `json:"rules"` // whole rule lines, in order
	Group map[string]any `json:"group"` // the subnet group, or nil when the VPN is always used
	// Active says the node is in the override (connected); false for a draft.
	Active bool `json:"active"`
	// State is up, connecting, login or down: for EasyConnect the tunnel's, for Tailscale its
	// login's (login: waiting to be signed in at AuthURL), else whether it is active.
	State   string   `json:"state"`
	AuthURL string   `json:"authURL,omitempty"`
	IPs     []string `json:"ips,omitempty"` // a Tailscale node's addresses in the tailnet
	// Routes are the subnets the tailnet's nodes advertise, for the page to pick from
	Routes []TailscaleRoute `json:"routes,omitempty"`
	// Kicked says the EasyConnect login is paused: the gateway kept ending the session, the
	// account probably signed in elsewhere; ReconnectVPN resumes it.
	Kicked bool `json:"kicked"`
	// Kicks is how often the gateway ended the session in the last 10 minutes.
	Kicks int `json:"kicks"`
	// Profile says the node comes from the profile, not the override: 保存 puts an override copy in
	// its place, 删除 hides it (DeleteVPN); there is no 断开.
	Profile bool `json:"profile"`
	// NeedsLogin says the profile's node is signed in by hand (LoginVPN): it lacks the account, or
	// the auth key. Until then the rules sending traffic to it are rejected.
	NeedsLogin bool `json:"needsLogin"`
}

func (v VPN) name() string { n, _ := v.Proxy["name"].(string); return n }

// vpnTypes are the node types the VPN page manages; besides them, an http node marked connaio-lan:
// another Connaio on the LAN that is connected to the VPN, used through its proxy port.
var vpnTypes = []string{"easyconnect", "ruijie", "wireguard", "openvpn", "tailscale"}

// isVPN says whether an override node is one of the VPN page's.
func isVPN(p map[string]any) bool {
	t, _ := p["type"].(string)
	lan, _ := p["connaio-lan"].(bool)
	return slices.Contains(vpnTypes, t) || lan
}

// groupOf names the subnet group that stands in for the node when networks bypass it.
func groupOf(name string) string { return name + " 路由" }

// VPNs lists every VPN: the connected ones from the override, then the drafts.
// tailscaleWait is how long a Tailscale status may take: a first start waits for the control server.
const tailscaleWait = 12 * time.Second

func (s *ProfileService) VPNs() ([]VPN, error) { return s.vpns(tailscaleWait) }

// vpns is VPNs with its own bound on the Tailscale status; the tray's tick asks with a short one.
func (s *ProfileService) vpns(tailscale time.Duration) ([]VPN, error) {
	active, err := s.activeVPNs()
	if err != nil {
		return nil, err
	}
	list := active
	var tunnels []EasyConnectTunnel
	if slices.ContainsFunc(active, func(v VPN) bool { return v.Proxy["type"] == "easyconnect" }) {
		tunnels, _ = easyConnects(s.core)
	}
	var rjTunnels []EasyConnectTunnel
	if slices.ContainsFunc(active, func(v VPN) bool { return v.Proxy["type"] == "ruijie" }) {
		rjTunnels, _ = ruijies(s.core)
	}
	var tails []TailscaleStatus
	if slices.ContainsFunc(active, func(v VPN) bool { return v.Proxy["type"] == "tailscale" }) {
		tails, _ = tailscales(s.core, tailscale)
	}
	for i := range list {
		if list[i].NeedsLogin {
			list[i].State = "login"
			continue
		}
		list[i].State = "up"
		if list[i].Proxy["type"] == "tailscale" {
			list[i].State = "connecting"
			for _, ts := range tails {
				if ts.Name == list[i].name() {
					list[i].State, list[i].AuthURL, list[i].IPs, list[i].Routes = tailscaleState(ts), ts.AuthURL, ts.IPs, ts.Routes
				}
			}
		}
		if list[i].Proxy["type"] == "easyconnect" {
			list[i].State = "down"
			for _, tn := range tunnels {
				if tn.Name == list[i].name() {
					list[i].State, list[i].Kicked, list[i].Kicks = tn.State, tn.Kicked, tn.Kicks
				}
			}
		}
		if list[i].Proxy["type"] == "ruijie" {
			list[i].State = "down"
			for _, tn := range rjTunnels {
				if tn.Name == list[i].name() {
					list[i].State, list[i].Kicked, list[i].Kicks = tn.State, tn.Kicked, tn.Kicks
				}
			}
		}
	}
	drafts := s.settings.Get().VPNs
	for _, name := range slices.Sorted(maps.Keys(drafts)) {
		if !slices.ContainsFunc(active, func(v VPN) bool { return v.name() == name }) {
			d := drafts[name]
			d.Active, d.State = false, "down"
			list = append(list, d)
		}
	}
	return list, nil
}

// tailscaleState is the page's state for a Tailscale node's: in the tailnet, waiting to be signed in
// (or approved by the tailnet's admin), failed, or still starting.
func tailscaleState(ts TailscaleStatus) string {
	switch {
	case ts.State == "Running":
		return "up"
	case ts.State == "NeedsLogin" || ts.State == "NeedsMachineAuth":
		return "login"
	case ts.Error != "" || ts.State == "Stopped":
		return "down"
	}
	return "connecting"
}

func (s *ProfileService) activeVPNs() ([]VPN, error) {
	items, err := s.store.UserItems()
	if err != nil {
		return nil, err
	}
	var list []VPN
	for _, p := range items.Proxies {
		if !isVPN(p) {
			continue
		}
		v := VPN{Proxy: p, Active: true}
		name := v.name()
		if j := slices.IndexFunc(items.Groups, func(g map[string]any) bool { return g["name"] == groupOf(name) }); j >= 0 {
			v.Group = items.Groups[j]
		}
		for _, r := range items.Rules {
			if t := profile.RuleTarget(r); t == name || t == groupOf(name) {
				v.Rules = append(v.Rules, r)
			}
		}
		list = append(list, v)
	}
	// the profile's VPN nodes too: a subscription can carry one; its rules stay where the profile has them
	proxies, err := s.store.Value(false, []string{"proxies"})
	if err != nil {
		return nil, err
	}
	ps, _ := proxies.([]any)
	for _, x := range ps {
		p, _ := x.(map[string]any)
		if p == nil || !isVPN(p) || slices.ContainsFunc(list, func(v VPN) bool { return v.name() == p["name"] }) {
			continue
		}
		v := VPN{Proxy: maps.Clone(p), Active: true, Profile: true, NeedsLogin: p[profile.LoginKey] == true}
		delete(v.Proxy, profile.LoginKey)
		list = append(list, v)
	}
	return list, nil
}

// SetVPN connects v: its node, rules and group go into the override in one edit, replacing the
// VPN named replace (its old name, when renamed; "" for a new one), and the draft is kept.
func (s *ProfileService) SetVPN(v VPN, replace string) error {
	name := v.name()
	if name == "" || strings.Contains(name, ",") { // the name goes into rule lines
		return errors.New("VPN 需要一个不含逗号的名字")
	}
	active, err := s.activeVPNs()
	if err != nil {
		return err
	}
	if err := nameTaken(active, name, replace); err != nil {
		return err
	}
	s.saveDraft(v, replace)
	return s.edit(func() error {
		for _, old := range []string{replace, name} {
			if err := s.clearVPN(old); err != nil {
				return err
			}
		}
		if err := s.store.AddProxy(v.Proxy, nil); err != nil {
			return err
		}
		if v.Group != nil {
			v.Group = maps.Clone(v.Group) // a draft's own map, which the pages read
			v.Group["name"] = groupOf(name)
			if err := s.store.AddGroup(v.Group); err != nil {
				return err
			}
		}
		for i := len(v.Rules) - 1; i >= 0; i-- { // prepending in reverse keeps the order
			if err := s.store.PrependRule(v.Rules[i]); err != nil {
				return err
			}
		}
		return nil
	})
}

// saveDraft keeps v as its draft, in place of the one named replace when renamed.
func (s *ProfileService) saveDraft(v VPN, replace string) {
	draft := v
	draft.Active, draft.State, draft.Kicked, draft.Kicks, draft.AuthURL, draft.IPs, draft.Routes = false, "", false, 0, "", nil, nil
	_ = s.settings.Update(func(st *Settings) {
		if st.VPNs == nil {
			st.VPNs = map[string]VPN{}
		}
		if replace != "" && replace != v.name() {
			delete(st.VPNs, replace)
		}
		st.VPNs[v.name()] = draft
	})
}

// SaveVPN keeps v's settings without connecting: a connected VPN (named replace, or v's own name
// for a new one) takes them at once, as SetVPN; a disconnected one only in its draft.
func (s *ProfileService) SaveVPN(v VPN, replace string) error {
	if v.name() == "" || strings.Contains(v.name(), ",") {
		return errors.New("VPN 需要一个不含逗号的名字")
	}
	active, err := s.activeVPNs()
	if err != nil {
		return err
	}
	if slices.ContainsFunc(active, func(a VPN) bool { return a.name() == cmp.Or(replace, v.name()) }) {
		return s.SetVPN(v, replace)
	}
	if err := nameTaken(active, v.name(), replace); err != nil {
		return err
	}
	s.saveDraft(v, replace)
	return nil
}

// nameTaken refuses name when another connected VPN has it (replace being the one renamed).
func nameTaken(active []VPN, name, replace string) error {
	if name != replace && slices.ContainsFunc(active, func(a VPN) bool { return a.name() == name }) {
		return errors.New("已有名为 " + name + " 的 VPN")
	}
	return nil
}

// ReconnectVPN connects a connected VPN again: an EasyConnect one drops its tunnel and logs in
// anew (also after a pause for being signed in elsewhere); the others leave the config and come
// back, which rebuilds their outbound.
func (s *ProfileService) ReconnectVPN(name string) error {
	active, err := s.activeVPNs()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(active, func(v VPN) bool { return v.name() == name })
	if i < 0 {
		return errors.New(name + " 未连接")
	}
	if active[i].NeedsLogin {
		return errors.New(name + " 未登录")
	}
	if active[i].Proxy["type"] == "easyconnect" {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return s.core.Do(ctx, http.MethodPost, "/easyconnect/reconnect", map[string]string{"name": name}, nil)
	}
	if active[i].Proxy["type"] == "ruijie" {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return s.core.Do(ctx, http.MethodPost, "/ruijie/reconnect", map[string]string{"name": name}, nil)
	}
	v := active[i]
	if v.Profile { // reloading restarts it; SetVPN would freeze an override copy over the subscription's node
		return s.apply()
	}
	if err := s.RemoveVPN(name); err != nil {
		return err
	}
	return s.SetVPN(v, name) // a profile's VPN is still there: replaced, not taken
}

// LoginVPN signs in a profile's VPN that waits for it: a copy of its node, with the account for
// EasyConnect, goes into the override in its place (SetVPN), so it stays signed in across restarts
// until RemoveVPN takes the copy out. A Tailscale one starts then, named hostname when given, and
// reports its login link.
func (s *ProfileService) LoginVPN(name, username, password, totp, hostname string) error {
	active, err := s.activeVPNs()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(active, func(v VPN) bool { return v.name() == name })
	if i < 0 {
		return errors.New("没有名为 " + name + " 的 VPN")
	}
	if !active[i].NeedsLogin {
		return errors.New(name + " 无需登录")
	}
	p := maps.Clone(active[i].Proxy)
	if p["type"] == "easyconnect" || p["type"] == "ruijie" {
		if username == "" || password == "" {
			if p["type"] == "ruijie" {
				return errors.New("Ruijie 登录需要用户名和密码")
			}
			return errors.New("EasyConnect 登录需要用户名和密码")
		}
		p["username"], p["password"] = username, password
		if p["port"] == nil {
			p["port"] = 443 // the core wants it set
		}
		if p["type"] == "easyconnect" && totp != "" {
			p["totp-secret"] = totp
		}
	}
	if p["type"] == "tailscale" && hostname != "" { // else the core names it after the computer
		p["hostname"] = hostname
	}
	return s.SetVPN(VPN{Proxy: p}, name)
}

// RemoveVPN disconnects: the node, rules and group leave the override; the draft stays, taken from
// the override first, so one written or edited there by hand neither vanishes nor reconnects stale.
func (s *ProfileService) RemoveVPN(name string) error {
	return s.edit(func() error {
		active, err := s.activeVPNs()
		if err != nil {
			return err
		}
		if i := slices.IndexFunc(active, func(v VPN) bool { return v.name() == name && !v.Profile }); i >= 0 {
			s.saveDraft(active[i], "")
		}
		return s.clearVPN(name)
	})
}

// DeleteVPN disconnects and forgets the draft too. A subscription's VPN is deleted as the 策略 page
// deletes the subscription's nodes: listed under remove-proxies, its rules dropped at Merge.
func (s *ProfileService) DeleteVPN(name string) error {
	if err := s.RemoveVPN(name); err != nil {
		return err
	}
	active, err := s.activeVPNs()
	if err != nil {
		return err
	}
	if slices.ContainsFunc(active, func(v VPN) bool { return v.name() == name && v.Profile }) {
		if err := s.edit(func() error { return s.store.RemoveProxy(name) }); err != nil {
			return err
		}
	}
	return s.settings.Update(func(st *Settings) { delete(st.VPNs, name) })
}

// clearVPN removes the named VPN's node, group and rules from the override, if it is there.
func (s *ProfileService) clearVPN(name string) error {
	if name == "" {
		return nil
	}
	active, err := s.activeVPNs()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(active, func(v VPN) bool { return v.name() == name })
	if i < 0 || active[i].Profile { // the profile's stays; an override copy replaces it at Merge
		return nil
	}
	for _, r := range active[i].Rules {
		if err := s.store.RemoveRule(r); err != nil {
			return err
		}
	}
	if active[i].Group != nil {
		if err := s.store.RemoveGroup(groupOf(name)); err != nil {
			return err
		}
	}
	return s.store.RemoveProxy(name)
}

// vpnSubnets are the LAN ranges the rules send to a VPN, or to a group standing in for one (its
// subnet group, the default or a member being the VPN): the system proxy must not bypass them as
// LAN. Sorted, so a caller can tell whether they changed.
func (s *ProfileService) vpnSubnets() []netip.Prefix {
	active, err := s.activeVPNs()
	if err != nil || len(active) == 0 {
		return nil
	}
	targets := map[string]bool{}
	for _, v := range active {
		targets[v.name()] = true
	}
	groups, _ := s.store.Value(false, []string{"proxy-groups"})
	list, _ := groups.([]any)
	for _, x := range list {
		g, _ := x.(map[string]any)
		members, _ := g["proxies"].([]any)
		if d, _ := g["default"].(string); targets[d] || slices.ContainsFunc(members, func(m any) bool { n, _ := m.(string); return targets[n] }) {
			if n, _ := g["name"].(string); n != "" {
				targets[n] = true
			}
		}
	}
	rules, _ := s.store.Value(false, []string{"rules"})
	lines, _ := rules.([]any)
	var out []netip.Prefix
	for _, x := range lines {
		r, _ := x.(string)
		f := strings.Split(r, ",")
		if len(f) < 3 || !strings.EqualFold(strings.TrimSpace(f[0]), "IP-CIDR") || !targets[profile.RuleTarget(r)] {
			continue
		}
		if p, err := netip.ParsePrefix(strings.TrimSpace(f[1])); err == nil && p.Addr().IsPrivate() && !slices.Contains(out, p.Masked()) {
			out = append(out, p.Masked())
		}
	}
	slices.SortFunc(out, func(a, b netip.Prefix) int {
		return cmp.Or(a.Addr().Compare(b.Addr()), cmp.Compare(a.Bits(), b.Bits()))
	})
	return out
}

// Network is what the core sees of the current network, for subnet group conditions.
type Network struct {
	SSID   string `json:"ssid"`
	Router string `json:"router"`
}

func (s *CoreService) CurrentNetwork() (Network, error) {
	var n Network
	err := s.core.Do(context.Background(), http.MethodGet, "/network", nil, &n)
	return n, err
}
