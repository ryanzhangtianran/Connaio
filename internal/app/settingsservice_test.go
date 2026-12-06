package app

import (
	"testing"

	"github.com/ryanzhangtianran/Connaio/internal/profile"
)

func TestSettingsApplied(t *testing.T) {
	cs, ps, _ := startCore(t, "")
	for path, value := range map[string]any{
		"log-level":                "warning",
		"dns.enable":               true,
		"dns.enhanced-mode":        "redir-host",
		"dns.nameserver":           []string{"223.5.5.5"},
		"dns.use-system-resolvers": true,
		"capture.processes":        []string{"ghostty"},
	} {
		if err := ps.Set(path, value); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
	}
	if v, _ := ps.Value("dns.enhanced-mode"); v != "redir-host" {
		t.Fatalf("value %v", v)
	}
	if err := ps.Set("dns.enhanced-mode", "nonsense"); err == nil {
		t.Fatal("the core must reject an unknown enhanced-mode")
	}
	if v, _ := ps.Value("dns.enhanced-mode"); v != "redir-host" {
		t.Fatalf("rejected setting must roll back, got %v", v)
	}
	var cfg struct {
		LogLevel string `json:"log-level"`
	}
	if err := cs.core.Do(t.Context(), "GET", "/configs", nil, &cfg); err != nil || cfg.LogLevel != "warning" {
		t.Fatalf("log-level applied: %q %v", cfg.LogLevel, err)
	}
}

func TestRate(t *testing.T) {
	for b, want := range map[int64]string{0: "0 KB/s", 999_999: "999 KB/s", 1_000_000: "1.0 MB/s", 99_949_999: "99.9 MB/s", 99_950_000: "100 MB/s"} {
		if got := rate(b); got != want {
			t.Errorf("rate(%d) = %q, want %q", b, got, want)
		}
	}
}

// Partial enhancement doesn't offer Connaio itself, browsers or the listed Chinese apps, on any platform.
func TestLeftOut(t *testing.T) {
	for _, exec := range []string{"Connaio", "Google Chrome", "chrome.exe", "WeChat", "Feishu", "企业微信"} {
		if !leftOut(exec, "Connaio") {
			t.Errorf("%s offered", exec)
		}
	}
	for _, exec := range []string{"ghostty", "Code", "curl", "Telegram.exe"} {
		if leftOut(exec, "Connaio") {
			t.Errorf("%s left out", exec)
		}
	}
}

// Per-proxy 测速地址 takes an http(s) address; "" means the node's default.
func TestProxyTestURL(t *testing.T) {
	if _, err := cleanTestURL("ftp://a.com"); err == nil {
		t.Error("ftp accepted")
	}
	if u, err := cleanTestURL(" https://cp.cloudflare.com/generate_204 "); err != nil || u != "https://cp.cloudflare.com/generate_204" {
		t.Errorf("got %q, %v", u, err)
	}
	for _, blank := range []string{"", "  "} {
		if u, err := cleanTestURL(blank); err != nil || u != "" {
			t.Errorf("cleanTestURL(%q) = %q, %v", blank, u, err)
		}
	}

	// Add mode omits defaultTestURL on regular proxies, but keeps it on VPN proxies (e.g. Tailscale exit node).
	addMap := map[string]any{"name": "A", "type": "http", "test-url": defaultTestURL}
	if err := cleanProxyTestURL(addMap, false); err != nil {
		t.Fatal(err)
	}
	if _, ok := addMap["test-url"]; ok {
		t.Errorf("add mode kept default test-url on regular proxy: %v", addMap)
	}
	vpnAddMap := map[string]any{"name": "TS", "type": "tailscale", "test-url": defaultTestURL}
	if err := cleanProxyTestURL(vpnAddMap, false); err != nil {
		t.Fatal(err)
	}
	if vpnAddMap["test-url"] != defaultTestURL {
		t.Errorf("add mode dropped explicit gstatic test-url on tailscale: %v", vpnAddMap)
	}
	patchMap := map[string]any{"test-url": ""}
	if err := cleanProxyTestURL(patchMap, true); err != nil {
		t.Fatal(err)
	}
	if v, ok := patchMap["test-url"]; !ok || v != nil {
		t.Errorf("patch mode should set nil, got %v (present=%v)", v, ok)
	}

	store, err := profile.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AddProxy(map[string]any{
		"name": "Custom", "type": "http", "server": "127.0.0.1", "port": 8080,
		"test-url": "https://cp.cloudflare.com/generate_204",
	}, nil); err != nil {
		t.Fatal(err)
	}
	if err := store.AddProxy(map[string]any{
		"name": "TS", "type": "tailscale",
		"test-url": defaultTestURL,
	}, nil); err != nil {
		t.Fatal(err)
	}
	cs := &CoreService{store: store}
	custom := cs.proxyTestURLs()
	if got := testURLFor("Custom", "Http", custom); got != "https://cp.cloudflare.com/generate_204" {
		t.Errorf("custom node: got %q", got)
	}
	if got := testURLFor("Other", "Shadowsocks", custom); got != defaultTestURL {
		t.Errorf("default node: got %q", got)
	}
	if got := testURLFor("Campus", "EasyConnect", custom); got != vpnTestURL {
		t.Errorf("vpn node: got %q", got)
	}
	// Explicit gstatic test-url on a Tailscale node overrides its default ping / vpnTestURL.
	if got := testURLFor("TS", "Tailscale", custom); got != defaultTestURL {
		t.Errorf("custom tailscale node: got %q", got)
	}
}

// 不经代理 keeps plain host and range entries; one that could break a platform's list is refused.
func TestSetBypass(t *testing.T) {
	s := &SystemProxyService{settings: loadSettings(t.TempDir())}
	if err := s.SetBypass([]string{"*.corp.example", "10.1.0.0/16"}); err != nil || len(s.Bypass()) != 2 {
		t.Fatalf("got %v, %v", s.Bypass(), err)
	}
	for _, bad := range []string{"a b", "x';rm", "a;b", ""} {
		if err := s.SetBypass([]string{bad}); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
