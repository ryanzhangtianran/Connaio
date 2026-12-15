package profile

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLocalRuleFiles(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	const source = `capture: {mode: process-tun, processes: [My App, Terminal]}
rule-providers:
  local_reject_ip: {type: file, behavior: classical, path: ./existing.txt}
prepend-rules:
  - DOMAIN,missing.example,Gone
  - IP-CIDR,192.0.2.9/32,REJECT,no-resolve
  - DOMAIN-SUFFIX,example.org,DIRECT
  - AND,((PROCESS-ANCESTOR,My App),(DST-PORT,443)),DIRECT
rules:
  - RULE-SET,local_reject_ip,DIRECT
  - MATCH,DIRECT
`
	if err := s.SetOverride(source); err != nil {
		t.Fatal(err)
	}
	b, files, err := s.BuildRuntime(true, nil)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := parseMap(b)
	if err != nil {
		t.Fatal(err)
	}
	c := cfg["capture"].(map[string]any)
	if c["mode"] != "process-tun" || c["processes"] != nil || c["rule-set"] != "local_capture" {
		t.Fatal(c)
	}
	want := []any{"RULE-SET,local_reject_ip_2,REJECT", "RULE-SET,local_direct_domain,DIRECT", "AND,((PROCESS-ANCESTOR,My App),(DST-PORT,443)),DIRECT", "RULE-SET,local_reject_ip,DIRECT", "MATCH,DIRECT"}
	if !slices.Equal(cfg["rules"].([]any), want) {
		t.Fatal(cfg["rules"])
	}
	payload, err := files.DaemonPayload(b)
	if err != nil {
		t.Fatal(err)
	}
	daemon, err := parseMap(payload)
	if err != nil {
		t.Fatal(err)
	}
	dp := daemon["rule-providers"].(map[string]any)
	if dp["local_reject_ip"].(map[string]any)["path"] != "./existing.txt" {
		t.Fatal(dp)
	}
	var old string
	for name, content := range map[string]string{
		"local_capture":       "PROCESS-ANCESTOR,My App\nPROCESS-ANCESTOR,Terminal\n",
		"local_reject_ip_2":   "IP-CIDR,192.0.2.9/32,no-resolve\n",
		"local_direct_domain": "DOMAIN-SUFFIX,example.org\n",
	} {
		p := cfg["rule-providers"].(map[string]any)[name].(map[string]any)
		if p["type"] != "file" || p["format"] != "text" || p["behavior"] != "classical" {
			t.Fatal(p)
		}
		path := filepath.Join(dir, p["path"].(string))
		if name == "local_reject_ip_2" {
			old = path
		}
		data, err := os.ReadFile(path)
		if err != nil || string(data) != content {
			t.Fatalf("%s: %q %v", name, data, err)
		}
		d := dp[name].(map[string]any)
		if d["type"] != "inline" || d["path"] != nil {
			t.Fatal(d)
		}
		lines := d["payload"].([]any)
		for i, line := range strings.Split(strings.TrimSuffix(content, "\n"), "\n") {
			if lines[i] != line {
				t.Fatal(lines)
			}
		}
	}
	if got, err := s.Override(); err != nil || got != source {
		t.Fatal(got, err)
	}
	editor, err := s.EditableFor("", true)
	if err != nil || bytes.Contains(editor, []byte("local_capture")) || !bytes.Contains(editor, []byte("IP-CIDR,192.0.2.9/32,REJECT,no-resolve")) {
		t.Fatalf("%s %v", editor, err)
	}
	if err := s.SetOverride(strings.Replace(source, "192.0.2.9", "192.0.2.10", 1)); err != nil {
		t.Fatal(err)
	}
	next, _, err := s.BuildRuntime(false, nil)
	if err != nil || bytes.Contains(next, []byte("local_capture")) {
		t.Fatalf("%s %v", next, err)
	}
	if data, err := os.ReadFile(old); err != nil || string(data) != "IP-CIDR,192.0.2.9/32,no-resolve\n" {
		t.Fatal("pending edit overwrote live file")
	}
	s.PruneLocalRules(next)
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("stale file after successful edit")
	}
}

func TestLocalCondition(t *testing.T) {
	for _, rule := range []string{"IP-CIDR,bad,DIRECT", "RULE-SET,existing,DIRECT", "MATCH,DIRECT", "DOMAIN,x\nDOMAIN,y,DIRECT", "UNKNOWN,a,DIRECT"} {
		if _, _, ok := localCondition(rule); ok {
			t.Errorf("unexpected provider for %q", rule)
		}
	}
	for _, rule := range []string{"IP-CIDR6,2001:db8::/32,DIRECT,src,no-resolve", "SRC-IP-CIDR,192.0.2.1/32,DIRECT", "PROCESS-ANCESTOR,My App,DIRECT"} {
		cond, target, ok := localCondition(rule)
		if !ok || target != "DIRECT" || cond != strings.Replace(rule, ",DIRECT", "", 1) {
			t.Error(rule, cond, target)
		}
	}
}

func TestVPNRuleFile(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	const a = "IP-CIDR,192.0.2.8/32,Campus,no-resolve"
	const b = "DOMAIN-SUFFIX,example.org,Campus"
	const c = "IP-CIDR,198.51.100.0/24,Lab,no-resolve"
	const manual = "DOMAIN,private.example,Campus"
	origins := map[string]string{a: "Campus", b: "Campus", c: "Lab"}
	for _, tc := range []struct {
		own, want []string
		spans     []int
	}{
		{[]string{a, b, manual}, []string{"RULE-SET,local_vpn,Campus", "RULE-SET,local_campus_domain,Campus"}, []int{2, 1}},
		{[]string{a, manual, b, c}, []string{"RULE-SET,local_vpn,Campus", "RULE-SET,local_campus_domain,Campus", "RULE-SET,local_vpn_2,Campus", "RULE-SET,local_vpn_3,Lab"}, []int{1, 1, 1, 1}},
	} {
		yaml := "append-proxies:\n  - {name: Campus, type: ruijie}\n  - {name: Lab, type: ruijie}\nprepend-rules:\n  - " + strings.Join(tc.own, "\n  - ") + "\nrules: [\"MATCH,DIRECT\"]\n"
		if err := s.SetOverride(yaml); err != nil {
			t.Fatal(err)
		}
		config, files, err := s.BuildRuntime(false, origins)
		if err != nil {
			t.Fatal(err)
		}
		s.PruneLocalRules(config)
		cfg, err := parseMap(config)
		if err != nil {
			t.Fatal(err)
		}
		if got := RuleSizes(tc.own, origins); !slices.Equal(got, tc.spans) {
			t.Fatal(got)
		}
		rules := cfg["rules"].([]any)
		if len(rules) != len(tc.want)+1 || rules[len(tc.want)] != "MATCH,DIRECT" {
			t.Fatal(rules)
		}
		for i, want := range tc.want {
			if rules[i] != want {
				t.Fatal(rules)
			}
		}
		paths, err := filepath.Glob(filepath.Join(dir, localDir, "set-*", "local_vpn*.txt"))
		if err != nil || len(paths) != 1 || filepath.Base(paths[0]) != "local_vpn.txt" {
			t.Fatal(paths, err)
		}
		data, err := os.ReadFile(paths[0])
		if err != nil || !bytes.Contains(data, []byte("IP-CIDR,192.0.2.8/32,no-resolve\n")) || !bytes.Contains(data, []byte("DOMAIN-SUFFIX,example.org\n")) || bytes.Contains(data, []byte("private.example")) {
			t.Fatalf("%q %v", data, err)
		}
		if len(tc.own) == 4 {
			providers := cfg["rule-providers"].(map[string]any)
			for set, cond := range map[string]string{"local_vpn": "IP-CIDR,192.0.2.8/32,no-resolve", "local_vpn_2": "DOMAIN-SUFFIX,example.org", "local_vpn_3": "IP-CIDR,198.51.100.0/24,no-resolve"} {
				p := providers[set].(map[string]any)
				if p["type"] != "inline" || !slices.Equal(p["payload"].([]any), []any{cond}) {
					t.Fatal(p)
				}
			}
		}
		payload, err := files.DaemonPayload(config)
		if err != nil || bytes.Contains(payload, []byte("type: file")) {
			t.Fatalf("%s, %v", payload, err)
		}
	}
}
