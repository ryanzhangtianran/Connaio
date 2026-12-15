package app

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ryanzhangtianran/Connaio/internal/profile"
)

const localProfile = `proxies:
  - {name: hk, type: socks5, server: 127.0.0.1, port: 1}
proxy-groups:
  - {name: 代理, type: select, proxies: [hk, DIRECT]}
rules:
  - MATCH,代理
`

// Needs a built core: CONNAIO_CORE=/path/to/connaio-core go test -run TestProfileService .
func TestProfileService(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cs, s, _ := startCore(t, "")
	c := cs.core

	hasProxy := func(name string) bool {
		var resp struct {
			Proxies map[string]any `json:"proxies"`
		}
		_ = c.Do(ctx, http.MethodGet, "/proxies", nil, &resp)
		_, ok := resp.Proxies[name]
		return ok
	}
	if hasProxy("hk") {
		t.Fatal("empty config should not have hk yet")
	}
	if err := s.AddLocal("本地", localProfile); err != nil {
		t.Fatal(err)
	}
	if !hasProxy("hk") {
		t.Fatal("first profile is applied to the running core")
	}

	parts, _ := s.OverrideParts()
	bad := parts
	bad.Clash += "prepend-rules:\n  - NOT-A-RULE,x,DIRECT\n"
	if err := s.SetOverrideParts(bad); err == nil {
		t.Fatal("the core must reject an invalid rule")
	}
	if p, _ := s.OverrideParts(); strings.Contains(p.Clash, "NOT-A-RULE") {
		t.Fatalf("rejected override must be rolled back, got %q", p.Clash)
	}
	if !hasProxy("hk") {
		t.Fatal("running config survives a rejected override")
	}

	parts.Clash += "mode: global\n"
	if err := s.SetOverrideParts(parts); err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Mode string `json:"mode"`
	}
	if err := c.Do(ctx, http.MethodGet, "/configs", nil, &cfg); err != nil || cfg.Mode != "global" {
		t.Fatalf("override applied: %q %v", cfg.Mode, err)
	}
}

// Needs a built core: CONNAIO_CORE=/path/to/connaio-core go test -run TestUserItemsApplied .
func TestUserItemsApplied(t *testing.T) {
	cs, s, _ := startCore(t, "prepend-proxy-groups:\n  - {name: 代理, type: select, proxies: [DIRECT]}\n")

	bad := map[string]any{"name": "broken", "type": "ss", "server": "1.2.3.4", "port": 8388, "cipher": "no-such-cipher", "password": "x"}
	if err := s.AddProxy(bad, "", nil); err == nil {
		t.Fatal("the core must reject an unknown cipher")
	}
	if items, _ := s.UserItems(); len(items.Proxies) != 0 {
		t.Fatalf("rejected proxy must be rolled back: %+v", items)
	}

	node := map[string]any{"name": "my-socks", "type": "socks5", "server": "127.0.0.1", "port": 1}
	if err := s.AddProxy(node, "udp: true\n", []string{"代理"}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddGroup(map[string]any{"name": "自动", "type": "url-test", "proxies": []any{"my-socks", "DIRECT"}, "url": "https://www.gstatic.com/generate_204", "interval": 300}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddRule("DOMAIN-SUFFIX,example.com,自动"); err != nil {
		t.Fatal(err)
	}
	if err := s.AddTunnel(map[string]any{"name": "vps", "type": "wireguard", "server": "127.0.0.1", "port": 1, "ip": "10.8.0.2",
		"password": "correct horse battery",
		"forwards": []any{map[string]any{"remote": "127.0.0.1:18080", "local": "127.0.0.1:80"}}}); err != nil {
		t.Fatal(err)
	}

	groups, _ := cs.Groups()
	byName := map[string]Group{}
	for _, g := range groups {
		byName[g.Name] = g
	}
	if _, ok := byName["自动"]; !ok || len(byName["代理"].All) == 0 || byName["代理"].All[0].Name != "my-socks" {
		t.Fatalf("groups in the core: %+v", groups)
	}
	names, _ := cs.ProxyNames()
	if !slices.Contains(names, "my-socks") || slices.Contains(names, "GLOBAL") {
		t.Fatalf("proxy names %v", names)
	}
	rules, _ := cs.Rules()
	if len(rules) == 0 || rules[0].Type != "RuleSet" || rules[0].Payload != "local_自动_domain" || rules[0].Proxy != "自动" {
		t.Fatalf("rules in the core: %+v", rules)
	}
	if tunnels, _ := cs.ReverseTunnels(); len(tunnels) != 1 || tunnels[0].Name != "vps" {
		t.Fatalf("tunnel in the core: %+v", tunnels)
	}

	for _, err := range []error{s.RemoveRule("DOMAIN-SUFFIX,example.com,自动"), s.RemoveGroup("自动"), s.RemoveProxy("my-socks"), s.RemoveTunnel("vps")} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if names, _ = cs.ProxyNames(); slices.Contains(names, "my-socks") || slices.Contains(names, "自动") {
		t.Fatalf("removed items still in the core: %v", names)
	}
}

// The dialogs' output shapes must pass the core's validation.
func TestFormShapes(t *testing.T) {
	_, s, _ := startCore(t, "")
	vless := map[string]any{"name": "v", "type": "vless", "server": "1.2.3.4", "port": 443, "uuid": "b831381d-6324-4d53-ad4f-8cda48b30811",
		"flow": "xtls-rprx-vision", "tls": true, "servername": "www.example.com", "client-fingerprint": "chrome",
		"reality-opts": map[string]any{"public-key": "eOb1IqlNqhHeaJbIG1YnK5m4_V9bM0E8HeWdnmqWVlE", "short-id": "ab"}}
	if err := s.AddProxy(vless, "udp: true\n", []string{"代理"}); err != nil {
		t.Fatalf("vless form: %v", err)
	}
	ws := map[string]any{"name": "t", "type": "trojan", "server": "1.2.3.4", "port": 443, "password": "x", "network": "ws",
		"ws-opts": map[string]any{"path": "/ws", "headers": map[string]any{"Host": "cdn.example.com"}}}
	if err := s.AddProxy(ws, "", nil); err != nil {
		t.Fatalf("trojan ws form: %v", err)
	}
	wg := map[string]any{"name": "vps", "type": "wireguard", "server": "127.0.0.1", "port": 1, "ip": "10.8.0.2",
		"password": "correct horse battery",
		"forwards": []any{map[string]any{"remote": "0.0.0.0:8080", "local": "127.0.0.1:80"}}}
	if err := s.AddTunnel(wg); err != nil {
		t.Fatalf("wireguard form: %v", err)
	}
	delete(wg, "forwards")
	wg["name"] = "bad"
	if err := s.AddTunnel(wg); err == nil {
		t.Fatal("tunnel without forwards must be rejected")
	}
}

func TestSetText(t *testing.T) {
	_, s, _ := startCore(t, "")
	if err := s.SetText("dns.enable", "true"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetText("dns.nameserver", "[223.5.5.5, 119.29.29.29]"); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Value("dns.enable"); v != true {
		t.Fatalf("dns.enable = %v", v)
	}
	if v, _ := s.Value("dns.nameserver"); len(v.([]any)) != 2 {
		t.Fatalf("dns.nameserver = %v", v)
	}
	if err := s.SetText("dns..x", "1"); err == nil {
		t.Fatal("a malformed path must be refused")
	}
}

func TestDeleteRule(t *testing.T) {
	cs, s, _ := startCore(t, "prepend-rules:\n  - DOMAIN,mine.com,DIRECT\n") // then the empty profile's MATCH,DIRECT
	if err := s.DeleteRule(1); err == nil {
		t.Fatal("the catch-all MATCH must not be deletable")
	}
	if err := s.DeleteRule(0); err != nil {
		t.Fatal(err)
	}
	if rules, _ := cs.Rules(); len(rules) != 1 || rules[0].Type != "Match" {
		t.Fatalf("rules %+v", rules)
	}
	if _, err := (&ToolService{cs: cs}).DNSLeakTest(); err == nil {
		t.Fatal("with MATCH,DIRECT there is no proxy whose DNS could leak")
	}
}

// A provider's 一键导入 link offers its http(s) subscription; anything else offers nothing.
func TestInstallConfig(t *testing.T) {
	o, ok := installConfig("clash://install-config?url=https%3A%2F%2Fsub.example.com%2Fapi%3Ftoken%3Dx&name=%E6%9C%BA%E5%9C%BA")
	if !ok || o.URL != "https://sub.example.com/api?token=x" || o.Name != "机场" {
		t.Fatalf("got %+v %v", o, ok)
	}
	for _, raw := range []string{"clash://install-config?url=file%3A%2F%2F%2Fetc%2Fpasswd", "https://install-config?url=https%3A%2F%2Fa.com", "clash://other?url=https%3A%2F%2Fa.com", "clash://install-config"} {
		if _, ok := installConfig(raw); ok {
			t.Errorf("%s offered", raw)
		}
	}
}

// TestOwnRulesSkipDropped: a GUI rule whose policy is gone is dropped from the config, and the
// core's numbering then maps past it, not onto the next rule.
func TestOwnRulesSkipDropped(t *testing.T) {
	store, err := profile.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetOverride("prepend-rules:\n  - DOMAIN,a.com,Gone\n  - DOMAIN,b.com,DIRECT\n  - DOMAIN,c.com,DIRECT\n"); err != nil {
		t.Fatal(err)
	}
	s := &ProfileService{store: store}
	rules, at, err := s.ownRules()
	if err != nil || !slices.Equal(rules, []string{"DOMAIN,b.com,DIRECT", "DOMAIN,c.com,DIRECT"}) || !slices.Equal(at, []int{1, 2}) {
		t.Fatalf("%v %v %v", rules, at, err)
	}
	if items, _ := s.UserItems(); len(items.Rules) != 2 {
		t.Fatalf("UserItems rules %v", items.Rules)
	}
}

func TestLocalRuleLifecycle(t *testing.T) {
	cs, s, _ := startCore(t, "")
	const ip = "IP-CIDR,192.0.2.5/32,REJECT,no-resolve"
	const domain = "DOMAIN,example.com,DIRECT"
	if err := s.AddRule(ip); err != nil {
		t.Fatal(err)
	}
	if err := s.AddRule(domain); err != nil {
		t.Fatal(err)
	}
	if err := s.MoveRule(1, -1); err != nil {
		t.Fatal(err)
	}
	rules, err := cs.Rules()
	if err != nil || len(rules) != 3 || rules[0].Type != "RuleSet" || rules[0].Proxy != "REJECT" || rules[1].Proxy != "DIRECT" || rules[2].Type != "Match" {
		t.Fatalf("rules %+v, %v", rules, err)
	}
	res, err := cs.Resources()
	if err != nil || len(res) != 2 || res[0].Vehicle != "File" || res[0].Count != 1 || res[1].Count != 1 {
		t.Fatalf("resources %+v, %v", res, err)
	}
	if err := s.EditRule(0, "IP-CIDR,invalid,DIRECT"); err == nil {
		t.Fatal("bad IP accepted")
	}
	if items, err := s.UserItems(); err != nil || !slices.Equal(items.Rules, []string{ip, domain}) {
		t.Fatal(items.Rules, err)
	}
	if err := s.EditRule(0, "IP-CIDR,192.0.2.6/32,DIRECT"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteRule(1); err != nil {
		t.Fatal(err)
	}
	if items, err := s.UserItems(); err != nil || !slices.Equal(items.Rules, []string{"IP-CIDR,192.0.2.6/32,DIRECT"}) {
		t.Fatal(items.Rules, err)
	}
}

func TestLocalRuleVPNSource(t *testing.T) {
	dir := t.TempDir()
	store, err := profile.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := &ProfileService{store: store, settings: loadSettings(dir)}
	p := map[string]any{"name": "Campus", "type": "ruijie"}
	const saved = "IP-CIDR,192.0.2.5/32,Campus,no-resolve"
	const extra = "IP-CIDR,192.0.2.6/32,Campus,no-resolve"
	if err := store.AddProxy(p, nil); err != nil {
		t.Fatal(err)
	}
	for _, rule := range []string{saved, extra} {
		if err := store.PrependRule(rule); err != nil {
			t.Fatal(err)
		}
	}
	s.saveDraft(VPN{Proxy: p, Rules: []string{saved}}, "")
	items, err := s.UserItems()
	if err != nil || len(items.RuleVPNs) != 1 || items.RuleVPNs[saved] != "Campus" {
		t.Fatalf("origin=%v err=%v", items.RuleVPNs, err)
	}
}
