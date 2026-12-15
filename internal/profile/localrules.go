package profile

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

const localDir = "connaio_ruleset/local"

// LocalRules tracks only the files generated for this build.
type LocalRules map[string][]string

type localBuild struct {
	files LocalRules
	vpns  map[string]string
}

// RuleSizes is shared by the runtime builder and the editor. Only adjacent
// routes with the same VPN and policy may share a row without changing order.
func RuleSizes(rules []string, vpns map[string]string) []int {
	var sizes []int
	var prevVPN, prevTarget string
	for _, rule := range rules {
		vpn := vpns[rule]
		var target string
		if vpn != "" {
			_, target, _ = ruleCondition(rule, true)
		}
		if target != "" && target == prevTarget && vpn == prevVPN {
			sizes[len(sizes)-1]++
		} else {
			sizes = append(sizes, 1)
		}
		prevVPN, prevTarget = vpn, target
	}
	return sizes
}

func (s *Store) writeLocalRules(cfg map[string]any, pre []any, local *localBuild) error {
	files := local.files
	providers, _ := cfg["rule-providers"].(map[string]any)
	if providers == nil {
		if cfg["rule-providers"] != nil {
			return fmt.Errorf("rule-providers 不是字典")
		}
		providers = map[string]any{}
	}
	add := func(base string, lines []string) string {
		name := base
		for n := 2; ; n++ {
			if _, used := providers[name]; !used {
				break
			}
			name = fmt.Sprintf("%s_%d", base, n)
		}
		files[name] = lines
		providers[name] = map[string]any{"type": "file", "behavior": "classical", "format": "text"}
		return name
	}

	capture, _ := cfg["capture"].(map[string]any)
	if ps, _ := capture["processes"].([]any); len(ps) > 0 && capture["mode"] == "process-tun" && capture["rule-set"] == nil {
		var lines []string
		for _, p := range ps {
			name, ok := p.(string)
			// Names containing separators cannot round-trip through classical text.
			if !ok || name == "" || strings.ContainsAny(name, ",\r\n") || strings.TrimSpace(name) != name {
				lines = nil
				break
			}
			lines = append(lines, "PROCESS-ANCESTOR,"+name)
		}
		if len(lines) > 0 {
			capture["rule-set"] = add("local_capture", lines)
			delete(capture, "processes")
		}
	}

	rules, _ := cfg["rules"].([]any)
	var own []string
	for _, original := range pre {
		if rule, ok := original.(string); ok && len(own) < len(rules) && rules[len(own)] == rule {
			own = append(own, rule)
		}
	}
	var vpnSets []string
	var output []any
	offset := 0
	for _, size := range RuleSizes(own, local.vpns) {
		lines := own[offset : offset+size]
		offset += size
		rule := lines[0]
		if local.vpns[rule] != "" {
			if _, target, ok := ruleCondition(rule, true); ok {
				conditions := make([]string, len(lines))
				for j, line := range lines {
					conditions[j], _, _ = ruleCondition(line, true)
				}
				name := add("local_vpn", conditions)
				vpnSets = append(vpnSets, name)
				rule = "RULE-SET," + name + "," + target
			}
		} else if condition, target, ok := localCondition(rule); ok {
			name := add(localRuleName(condition, target), []string{condition})
			rule = "RULE-SET," + name + "," + target
		}
		output = append(output, rule)
	}
	if len(own) > 0 {
		cfg["rules"] = append(output, rules[len(own):]...)
	}
	if len(files) == 0 {
		return nil
	}
	cfg["rule-providers"] = providers
	// Version the directory, leaving filenames readable. A rejected build
	// must never overwrite files referenced by the previous config.
	h := sha256.New()
	for _, name := range slices.Sorted(maps.Keys(files)) {
		fmt.Fprintf(h, "%s\n%s\n", name, strings.Join(files[name], "\n"))
	}
	version := fmt.Sprintf("set-%x", h.Sum(nil)[:8])
	dir := filepath.Join(filepath.Dir(s.dir), localDir, version)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// A classical provider has exactly one policy. With multiple exits or
	// interleaved routes, keep a single text file but send each section
	// inline so an earlier policy cannot capture another section's traffic.
	disk := files
	if len(vpnSets) > 1 {
		disk = maps.Clone(files)
		var combined []string
		for _, name := range vpnSets {
			combined = append(combined, "# "+name)
			combined = append(combined, files[name]...)
			providers[name] = inlineProvider(files[name])
			delete(disk, name)
		}
		disk[vpnSets[0]] = combined
	}
	for name, lines := range disk {
		p := providers[name].(map[string]any)
		if p["type"] == "file" {
			p["path"] = "./" + localDir + "/" + version + "/" + name + ".txt"
		}
		path := filepath.Join(dir, name+".txt")
		data := []byte(strings.Join(lines, "\n") + "\n")
		if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, data) {
			continue
		}
		if err := WriteAtomic(path, data, 0o600); err != nil {
			return err
		}
	}
	return nil
}

var unsafeName = regexp.MustCompile(`[^\p{L}\p{N}]+`)

func localRuleName(condition, target string) string {
	kind, _, _ := strings.Cut(condition, ",")
	switch {
	case strings.HasPrefix(kind, "DOMAIN"):
		kind = "domain"
	case strings.HasPrefix(kind, "PROCESS"):
		kind = "process"
	case kind == "SRC-IP-CIDR":
		kind = "src_ip"
	default:
		kind = "ip"
	}
	// Policy names can contain emoji, paths and other filesystem separators.
	name := strings.Trim(unsafeName.ReplaceAllString(strings.ToLower(target), "_"), "_")
	if name == "" {
		return "local_" + kind
	}
	runes := []rune(name)
	return "local_" + string(runes[:min(len(runes), 40)]) + "_" + kind
}

// A classical provider skips malformed conditions instead of rejecting the
// config. Leave complex rules and conditions requiring core validation intact.
func localCondition(rule string) (string, string, bool) {
	return ruleCondition(rule, false)
}

func ruleCondition(rule string, vpn bool) (string, string, bool) {
	f := strings.Split(rule, ",")
	if len(f) < 3 || strings.ContainsAny(rule, "\r\n") {
		return "", "", false
	}
	for i := range f {
		f[i] = strings.TrimSpace(f[i])
	}
	if f[1] == "" || f[2] == "" {
		return "", "", false
	}
	f[0] = strings.ToUpper(f[0])
	switch f[0] {
	case "IP-CIDR", "IP-CIDR6", "SRC-IP-CIDR":
		if _, err := netip.ParsePrefix(f[1]); err != nil {
			return "", "", false
		}
		for _, flag := range f[3:] {
			if flag != "src" && flag != "no-resolve" {
				return "", "", false
			}
		}
	case "RUIJIE", "EASYCONNECT", "GEOSITE", "GEOIP":
		if !vpn || (len(f) != 3 && !(f[0] == "GEOIP" && len(f) == 4 && f[3] == "no-resolve")) {
			return "", "", false
		}
	case "DOMAIN", "DOMAIN-SUFFIX", "DOMAIN-KEYWORD", "DOMAIN-WILDCARD", "PROCESS-NAME", "PROCESS-PATH", "PROCESS-ANCESTOR", "PROCESS-ANCESTOR-PATH":
		if len(f) != 3 {
			return "", "", false
		}
	default:
		return "", "", false
	}
	target := f[2]
	return strings.Join(append(f[:2], f[3:]...), ","), target, true
}

func inlineProvider(lines []string) map[string]any {
	return map[string]any{"type": "inline", "behavior": "classical", "payload": lines}
}

// The privileged daemon has a separate home. Transfer only the providers we
// just generated, never files specified by a subscription.
func (files LocalRules) DaemonPayload(config []byte) ([]byte, error) {
	if len(files) == 0 {
		return config, nil
	}
	cfg, err := parseMap(config)
	if err != nil {
		return nil, err
	}
	providers, ok := cfg["rule-providers"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("缺少本地规则集")
	}
	for name, lines := range files {
		providers[name] = inlineProvider(lines)
	}
	return yaml.Marshal(cfg)
}

var generatedRuleDir = regexp.MustCompile("^set-[0-9a-f]{16}$")
var generatedRuleFile = regexp.MustCompile(`^local_[\p{L}\p{N}_]+\.txt$`)

// PruneLocalRules runs only after config.yaml and the running core agree.
func (s *Store) PruneLocalRules(config []byte) {
	dir := filepath.Join(filepath.Dir(s.dir), localDir)
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if !e.IsDir() || !generatedRuleDir.MatchString(e.Name()) || bytes.Contains(config, []byte(e.Name()+"/")) {
			continue
		}
		subdir := filepath.Join(dir, e.Name())
		files, _ := os.ReadDir(subdir)
		for _, file := range files {
			if file.Type().IsRegular() && generatedRuleFile.MatchString(file.Name()) {
				_ = os.Remove(filepath.Join(subdir, file.Name()))
			}
		}
		_ = os.Remove(subdir) // only if empty
	}
}
