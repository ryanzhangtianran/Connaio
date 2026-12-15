package app

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/ryanzhangtianran/Connaio/internal/profile"
)

// The VPN page's state goes into the override as a node, rules and a subnet group, and comes back
// the same; saving again replaces all three, and removing leaves nothing behind.
func TestVPNRoundTrip(t *testing.T) {
	cs, s, _ := startCore(t, "prepend-rules:\n  - DOMAIN,mine.com,DIRECT\n")
	v := VPN{
		Proxy: map[string]any{"name": "VPN", "type": "easyconnect", "server": "vpn.example.edu.cn", "port": 443, "username": "alice", "password": "secret", "udp": true},
		Rules: []string{"EASYCONNECT,VPN,VPN 路由", "IP-CIDR,10.0.0.0/8,VPN 路由,no-resolve", "DOMAIN-SUFFIX,example.edu.cn,VPN 路由"},
		Group: map[string]any{"type": "subnet", "default": "VPN", "rules": map[string]any{"SSID:Campus": "DIRECT"}},
	}
	if err := s.SetVPN(v, ""); err != nil {
		t.Fatal(err)
	}
	list, err := s.VPNs()
	if err != nil || len(list) != 1 || !list[0].Active {
		t.Fatal(err, list)
	}
	got := &list[0]
	if !reflect.DeepEqual(got.Rules, v.Rules) || got.Group["name"] != "VPN 路由" || got.Proxy["server"] != "vpn.example.edu.cn" {
		t.Errorf("read back %+v", got)
	}
	items, _ := s.UserItems()
	if len(items.Rules) != 4 || items.Rules[3] != "DOMAIN,mine.com,DIRECT" {
		t.Errorf("rules %v", items.Rules)
	}
	if !slices.Equal(items.RuleSizes, []int{3, 1}) {
		t.Fatalf("original rule counts %v", items.RuleSizes)
	}
	if rules, err := cs.Rules(); err != nil || len(rules) != 3 || rules[0].Payload != "local_vpn" || rules[0].Proxy != "VPN 路由" || rules[1].Payload != "local_direct_domain" {
		t.Fatalf("first VPN apply: %+v, %v", rules, err)
	}
	res, err := cs.Resources()
	if err != nil || !slices.ContainsFunc(res, func(r Resource) bool {
		return r.Name == "local_vpn" && r.Vehicle == "File" && r.Count == 3
	}) {
		t.Fatalf("VPN file: %+v, %v", res, err)
	}

	if err := s.MoveRule(3, -1); err != nil {
		t.Fatal(err)
	}
	if items, err := s.UserItems(); err != nil || !slices.Equal(items.RuleSizes, []int{1, 3}) || items.Rules[0] != "DOMAIN,mine.com,DIRECT" {
		t.Fatal(items.Rules, err)
	}
	if err := s.MoveRule(1, -1); err != nil {
		t.Fatal(err)
	}
	if err := s.EditRule(1, "IP-CIDR,192.0.2.16/32,VPN 路由,no-resolve"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteRule(2); err != nil {
		t.Fatal(err)
	}
	if items, err := s.UserItems(); err != nil || !slices.Equal(items.RuleSizes, []int{2, 1}) || len(items.RuleVPNs) != 2 {
		t.Fatal(items.RuleSizes, err)
	}
	if rules, err := cs.Rules(); err != nil || len(rules) != 3 || rules[0].Payload != "local_vpn" || rules[1].Payload != "local_direct_domain" {
		t.Fatal(rules, err)
	}

	v.Group = nil
	v.Rules = []string{"EASYCONNECT,VPN,VPN"}
	if err := s.SetVPN(v, "VPN"); err != nil {
		t.Fatal(err)
	}
	list, _ = s.VPNs()
	got = &list[0]
	if got.Group != nil || !reflect.DeepEqual(got.Rules, v.Rules) {
		t.Errorf("after resave %+v", got)
	}
	items, _ = s.UserItems()
	if len(items.Groups) != 0 || len(items.Proxies) != 1 {
		t.Errorf("leftovers: groups %v proxies %v", items.Groups, items.Proxies)
	}

	if err := s.RemoveVPN("VPN"); err != nil {
		t.Fatal(err)
	}
	if list, _ = s.VPNs(); len(list) != 1 || list[0].Active { // disconnected, kept as a draft
		t.Errorf("after disconnect: %+v", list)
	}
	if err := s.DeleteVPN("VPN"); err != nil {
		t.Fatal(err)
	}
	if list, _ = s.VPNs(); len(list) != 0 {
		t.Errorf("still there: %+v", list)
	}
	items, _ = s.UserItems()
	if len(items.Rules) != 1 || len(items.Proxies) != 0 {
		t.Errorf("leftovers: %v %v", items.Rules, items.Proxies)
	}
}

// A VPN written into the override by hand, with no draft, is kept as one on disconnect.
func TestRemoveHandWrittenVPN(t *testing.T) {
	_, s, _ := startCore(t, "prepend-proxies:\n  - {name: TS, type: http, server: 1.2.3.4, port: 7890, connaio-lan: true}\nprepend-rules:\n  - IP-CIDR,10.0.0.0/8,TS,no-resolve\n")
	if err := s.RemoveVPN("TS"); err != nil {
		t.Fatal(err)
	}
	list, _ := s.VPNs()
	if len(list) != 1 || list[0].Active || list[0].Proxy["server"] != "1.2.3.4" || !reflect.DeepEqual(list[0].Rules, []string{"IP-CIDR,10.0.0.0/8,TS,no-resolve"}) {
		t.Fatalf("after disconnect: %+v", list)
	}
}

// TestSaveVPN: saving a disconnected VPN connects nothing; a connected one takes the change. A LAN
// Connaio (an http node marked connaio-lan) is a VPN; reconnecting one puts it back.
func TestSaveVPN(t *testing.T) {
	_, s, _ := startCore(t, "")
	lan := VPN{
		Proxy: map[string]any{"name": "宿舍", "type": "http", "server": "192.168.1.20", "port": 7890, "connaio-lan": true},
		Rules: []string{"IP-CIDR,10.0.0.0/8,宿舍,no-resolve"},
	}
	if err := s.SaveVPN(lan, ""); err != nil {
		t.Fatal(err)
	}
	if items, _ := s.UserItems(); len(items.Proxies) != 0 {
		t.Fatalf("saving connected it: %v", items.Proxies)
	}
	if err := s.SetVPN(lan, ""); err != nil {
		t.Fatal(err)
	}
	lan.Proxy["port"] = 7891
	if err := s.SaveVPN(lan, "宿舍"); err != nil {
		t.Fatal(err)
	}
	list, _ := s.VPNs()
	if len(list) != 1 || !list[0].Active || list[0].Proxy["port"] != 7891 {
		t.Fatalf("a connected LAN VPN after saving: %+v", list)
	}
	if err := s.ReconnectVPN("宿舍"); err != nil {
		t.Fatal(err)
	}
	if list, _ = s.VPNs(); len(list) != 1 || !list[0].Active {
		t.Fatalf("after reconnecting: %+v", list)
	}
	if err := s.ReconnectVPN("nope"); err == nil {
		t.Fatal("reconnecting a VPN that isn't connected")
	}
}

// Reconnecting a profile's VPN reloads it, leaving no override copy that would hide the subscription's
// later changes.
func TestReconnectProfileVPN(t *testing.T) {
	_, s, _ := startCore(t, "")
	if _, err := s.store.AddLocal("sub", []byte("proxies:\n  - {name: LAN, type: http, server: 192.168.1.20, port: 7890, connaio-lan: true}\nrules:\n  - IP-CIDR,10.0.0.0/8,LAN,no-resolve\n  - MATCH,DIRECT\n")); err != nil {
		t.Fatal(err)
	}
	if err := s.apply(); err != nil {
		t.Fatal(err)
	}
	if err := s.ReconnectVPN("LAN"); err != nil {
		t.Fatal(err)
	}
	if items, _ := s.UserItems(); len(items.Proxies) != 0 {
		t.Fatalf("an override copy made: %v", items.Proxies)
	}
}

// A VPN node the profile brings is listed as connected and the profile's, without a core.
func TestProfileVPN(t *testing.T) {
	store, _ := profile.Open(t.TempDir())
	if _, err := store.AddLocal("sub", []byte("proxies:\n  - {name: Campus, type: wireguard, server: 1.2.3.4, port: 51820}\n  - {name: B, type: ss, server: 1.2.3.4, port: 1, cipher: none, password: x}\nrules:\n  - IP-CIDR,10.0.0.0/8,Campus\n")); err != nil {
		t.Fatal(err)
	}
	s := &ProfileService{store: store, settings: loadSettings(t.TempDir())}
	list, err := s.activeVPNs()
	if err != nil || len(list) != 1 || list[0].name() != "Campus" || !list[0].Profile || !list[0].Active {
		t.Fatalf("%v %+v", err, list)
	}
	if err := store.AddProxy(map[string]any{"name": "Campus", "type": "wireguard", "server": "5.6.7.8"}, nil); err != nil {
		t.Fatal(err)
	}
	if list, _ = s.activeVPNs(); len(list) != 1 || list[0].Profile || list[0].Proxy["server"] != "5.6.7.8" {
		t.Fatalf("the override copy should replace it: %+v", list)
	}
	// DeleteVPN's two steps: the copy goes, then the profile's is hidden with its rules
	for range 2 {
		if err := store.RemoveProxy("Campus"); err != nil {
			t.Fatal(err)
		}
	}
	if list, _ = s.activeVPNs(); len(list) != 0 {
		t.Fatalf("a deleted profile VPN should be gone: %+v", list)
	}
	if rules, _ := store.Value(false, []string{"rules"}); slices.Contains(rules.([]any), any("IP-CIDR,10.0.0.0/8,Campus")) {
		t.Fatalf("its rules should go with it: %v", rules)
	}
}

// A profile's EasyConnect without the account waits to be signed in (the core takes the config
// with it standing by); LoginVPN puts a copy with the account in, RemoveVPN takes it out again.
func TestLoginProfileVPN(t *testing.T) {
	cs, s, _ := startCore(t, "")
	p, err := s.store.AddLocal("sub", []byte("proxies:\n  - {name: 校园网, type: easyconnect, server: vpn.example.invalid}\n  - {name: ts, type: tailscale}\n"+
		// a subnet group defaulting to it, as a subscription has one: the core loads it whatever its order
		"proxy-groups:\n  - {name: ts-Group, type: subnet, default: ts, rules: {\"SSID:Home\": DIRECT}}\n"+
		"rules:\n  - IP-CIDR,10.0.0.0/8,校园网\n  - IP-CIDR,172.16.10.0/24,ts-Group\n  - MATCH,DIRECT\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.edit(func() error { return s.store.Select(p.ID) }); err != nil {
		t.Fatal("the core should take the waiting nodes:", err)
	}
	waiting := func(name string) bool {
		list, err := s.VPNs()
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(list, func(v VPN) bool { return v.name() == name })
		return i >= 0 && list[i].NeedsLogin && list[i].State == "login" && list[i].Proxy[profile.LoginKey] == nil
	}
	if !waiting("校园网") || !waiting("ts") {
		t.Fatal("both should wait to be signed in")
	}
	if groups, _ := cs.Groups(); slices.ContainsFunc(groups, func(g Group) bool { return g.Name == "校园网" }) {
		t.Fatal("the stand-in group is listed to pick")
	}
	if err := s.ReconnectVPN("校园网"); err == nil {
		t.Fatal("reconnect before signing in")
	}
	if err := s.LoginVPN("校园网", "alice", "", "", ""); err == nil {
		t.Fatal("signed in without a password")
	}
	if err := s.LoginVPN("校园网", "alice", "secret", "", ""); err != nil {
		t.Fatal(err)
	}
	items, _ := s.store.UserItems()
	if len(items.Proxies) != 1 || items.Proxies[0]["username"] != "alice" || waiting("校园网") {
		t.Fatalf("signed in: %+v", items.Proxies)
	}
	if err := s.LoginVPN("校园网", "alice", "secret", "", ""); err == nil {
		t.Fatal("signed in twice")
	}
	if err := s.RemoveVPN("校园网"); err != nil || !waiting("校园网") {
		t.Fatal("signing out should leave it waiting again:", err)
	}
	// a Tailscale one takes the name given (the core starts it, its login left waiting)
	if err := s.LoginVPN("ts", "", "", "", "mybox"); err != nil {
		t.Fatal(err)
	}
	items, _ = s.store.UserItems()
	if len(items.Proxies) != 1 || items.Proxies[0]["hostname"] != "mybox" {
		t.Fatalf("named: %+v", items.Proxies)
	}
	if err := s.RemoveVPN("ts"); err != nil || !waiting("ts") {
		t.Fatal(err)
	}
}

// The LAN ranges sent to a VPN, directly or through its subnet group, are the system proxy's to
// keep; a public range, or one sent elsewhere, isn't.
func TestVPNSubnets(t *testing.T) {
	store, _ := profile.Open(t.TempDir())
	if _, err := store.AddLocal("sub", []byte("proxies:\n  - {name: ts, type: tailscale}\n  - {name: B, type: ss, server: 1.2.3.4, port: 1, cipher: none, password: x}\n"+
		"proxy-groups:\n  - {name: ts-Group, type: subnet, default: ts, rules: {\"SSID:Home\": DIRECT}}\n"+
		"rules:\n  - IP-CIDR,172.16.10.0/24,ts-Group,no-resolve\n  - IP-CIDR,100.64.0.0/10,ts\n  - IP-CIDR,10.1.0.0/16,ts\n  - IP-CIDR,192.168.0.0/16,B\n  - MATCH,DIRECT\n")); err != nil {
		t.Fatal(err)
	}
	s := &ProfileService{store: store, settings: loadSettings(t.TempDir())}
	got := fmt.Sprint(s.vpnSubnets())
	if got != "[10.1.0.0/16 172.16.10.0/24]" {
		t.Fatalf("got %s", got)
	}
}

func TestRuijieMTURoundTrip(t *testing.T) {
	_, s, _ := startCore(t, "")
	v := VPN{Proxy: map[string]any{
		"name": "RJ", "type": "ruijie", "server": "127.0.0.1", "port": 1,
		"username": "test", "password": "test", "mtu": 1280,
	}}
	if err := s.SetVPN(v, ""); err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		list, err := s.VPNs()
		if err != nil || len(list) != 1 {
			t.Fatalf("VPN count %d, error %v", len(list), err)
		}
		for _, node := range []VPN{list[0], s.settings.Get().VPNs["RJ"]} {
			got, exists := node.Proxy["mtu"]
			if exists != (want != "") || (exists && fmt.Sprint(got) != want) {
				t.Fatalf("got MTU %v, want %q", got, want)
			}
		}
	}
	check("1280")
	if err := s.EditProxy("RJ", map[string]any{"mtu": 1400}, ""); err != nil {
		t.Fatal(err)
	}
	check("1400")
	if err := s.EditProxy("RJ", map[string]any{"mtu": nil}, ""); err != nil {
		t.Fatal(err)
	}
	check("")
	if err := s.SaveVPN(v, "RJ"); err != nil {
		t.Fatal(err)
	}
	check("1280")
	delete(v.Proxy, "mtu")
	if err := s.SaveVPN(v, "RJ"); err != nil {
		t.Fatal(err)
	}
	check("")
}

// Editing a connected VPN node via EditProxy (the 策略 page's ProxyDialog) must also update its
// saved draft in settings.json.
func TestEditProxySyncsVPNDraft(t *testing.T) {
	_, s, _ := startCore(t, "")
	v := VPN{
		Proxy: map[string]any{"name": "TS", "type": "tailscale", "hostname": "box1"},
		Rules: []string{"IP-CIDR,100.64.0.0/10,TS"},
	}
	if err := s.SetVPN(v, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.EditProxy("TS", map[string]any{"test-url": "https://cp.cloudflare.com/generate_204", "ephemeral": true}, ""); err != nil {
		t.Fatal(err)
	}
	draft := s.settings.Get().VPNs["TS"]
	if draft.Proxy["test-url"] != "https://cp.cloudflare.com/generate_204" || draft.Proxy["ephemeral"] != true {
		t.Fatalf("draft not synced after EditProxy: %+v", draft.Proxy)
	}
}
