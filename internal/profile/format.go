package profile

import (
	"fmt"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// topScalarOrder orders the basic scalar settings grouped at the top of a Clash/Connaio config.
var topScalarOrder = []string{
	"mixed-port", "port", "socks-port", "redir-port", "tproxy-port",
	"allow-lan", "bind-address", "mode", "log-level", "ipv6",
	"find-process-mode", "unified-delay", "tcp-concurrent",
	"global-client-fingerprint", "geodata-mode", "geo-auto-update", "geo-update-interval",
	"keep-alive-interval",
}

// topSectionOrder orders the non-scalar sections in a natural reading order (capture/DNS -> outbounds -> rules -> overrides).
var topSectionOrder = []string{
	"capture", "tun", "dns", "sniffer", "hosts",
	"proxies", "proxy-providers", "proxy-groups",
	"reverse-tunnels", "tunnels", "listeners",
	"rule-providers", "rules", "sub-rules", "profile",
	"prepend-proxies", "append-proxies", "patch-proxies", "remove-proxies",
	"prepend-proxy-groups", "append-proxy-groups", "replace-proxy-groups", "group-members", "remove-proxy-groups",
	"prepend-rules", "append-rules", "remove-rules",
}

var dnsKeyOrder = []string{
	"enable", "ipv6", "enhanced-mode", "fake-ip-range", "fake-ip-filter-mode",
	"prefer-h3", "respect-rules", "use-hosts", "use-system-hosts", "use-system-resolvers",
	"default-nameserver", "nameserver", "proxy-server-nameserver",
	"direct-nameserver", "direct-nameserver-follow-policy",
	"nameserver-policy", "fallback", "fallback-filter", "fake-ip-filter",
}

var captureKeyOrder = []string{"mode", "processes"}

var namedSeqKeys = map[string]bool{
	"proxies": true, "proxy-groups": true, "reverse-tunnels": true,
	"tunnels": true, "listeners": true,
	"prepend-proxies": true, "append-proxies": true,
	"prepend-proxy-groups": true, "append-proxy-groups": true,
}

var spacedItemSections = map[string]bool{
	"proxies": true, "proxy-groups": true, "reverse-tunnels": true,
	"tunnels": true, "listeners": true,
	"proxy-providers": true, "rule-providers": true,
	"prepend-proxies": true, "append-proxies": true,
	"prepend-proxy-groups": true, "append-proxy-groups": true,
	"replace-proxy-groups": true, "patch-proxies": true,
}

// Format re-indents YAML to two spaces per level, orders top-level and common section keys into a
// readable Clash/Connaio layout (keeping comments and anchors safe), and inserts blank lines
// between sections and multi-line items.
func Format(text string) (string, error) {
	if strings.TrimSpace(text) == "" {
		return "", nil
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		return "", fmt.Errorf("不是有效的 YAML: %w", err)
	}
	if len(doc.Content) > 0 && doc.Content[0].Kind == yaml.MappingNode && !hasAlias(&doc) {
		reorderConfigRoot(doc.Content[0])
	}
	var b strings.Builder
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return "", err
	}
	if err := enc.Close(); err != nil {
		return "", err
	}
	return addReadableSpacing(b.String()), nil
}

func isSimpleScalar(n *yaml.Node) bool {
	return n.Kind == yaml.ScalarNode && !strings.Contains(n.Value, "\n") && n.Style != yaml.LiteralStyle && n.Style != yaml.FoldedStyle
}

func orderMapBy(m *yaml.Node, preferred []string) {
	if m.Kind != yaml.MappingNode {
		return
	}
	out := make([]*yaml.Node, 0, len(m.Content))
	used := make([]bool, len(m.Content)/2)
	for _, key := range preferred {
		for i := 0; i+1 < len(m.Content); i += 2 {
			if !used[i/2] && m.Content[i].Value == key {
				out = append(out, m.Content[i], m.Content[i+1])
				used[i/2] = true
			}
		}
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if !used[i/2] {
			out = append(out, m.Content[i], m.Content[i+1])
		}
	}
	m.Content = out
}

func reorderConfigRoot(root *yaml.Node) {
	type pair struct {
		k, v   *yaml.Node
		scalar bool
		rank   int
		orig   int
	}
	n := len(root.Content) / 2
	pairs := make([]pair, 0, n)
	for i := 0; i < n; i++ {
		k, v := root.Content[2*i], root.Content[2*i+1]
		switch k.Value {
		case "dns":
			orderMapBy(v, dnsKeyOrder)
		case "capture":
			orderMapBy(v, captureKeyOrder)
		case "replace-proxy-groups":
			if v.Kind == yaml.MappingNode {
				for j := 1; j < len(v.Content); j += 2 {
					orderKeys(v.Content[j])
				}
			}
		default:
			if namedSeqKeys[k.Value] && v.Kind == yaml.SequenceNode {
				for _, item := range v.Content {
					orderKeys(item)
				}
			}
		}
		sc := isSimpleScalar(v)
		rank := 0
		if sc {
			if idx := slices.Index(topScalarOrder, k.Value); idx >= 0 {
				rank = idx
			} else {
				rank = len(topScalarOrder) + i
			}
		} else {
			if idx := slices.Index(topSectionOrder, k.Value); idx >= 0 {
				rank = idx
			} else {
				rank = len(topSectionOrder) + i
			}
		}
		pairs = append(pairs, pair{k: k, v: v, scalar: sc, rank: rank, orig: i})
	}
	slices.SortStableFunc(pairs, func(a, b pair) int {
		if a.scalar != b.scalar {
			if a.scalar {
				return -1
			}
			return 1
		}
		if a.rank != b.rank {
			return a.rank - b.rank
		}
		return a.orig - b.orig
	})
	out := make([]*yaml.Node, 0, len(root.Content))
	for _, p := range pairs {
		out = append(out, p.k, p.v)
	}
	root.Content = out
}

func maxLine(n *yaml.Node) int {
	m := n.Line
	if n.Kind == yaml.ScalarNode && strings.Contains(n.Value, "\n") {
		m += strings.Count(n.Value, "\n")
	}
	for _, c := range n.Content {
		if cm := maxLine(c); cm > m {
			m = cm
		}
	}
	return m
}

func firstLineWithComments(lines []string, oneBased int) int {
	idx := oneBased - 1
	for idx > 0 {
		prev := strings.TrimSpace(lines[idx-1])
		if strings.HasPrefix(prev, "#") {
			idx--
			continue
		}
		break
	}
	return idx
}

// addReadableSpacing inserts single blank lines between top-level sections (keeping grouped basic
// scalars together) and between multi-line items inside proxies/proxy-groups/providers sections.
func addReadableSpacing(encoded string) string {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(encoded), &doc); err != nil || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return encoded
	}
	trailingNL := strings.HasSuffix(encoded, "\n")
	lines := strings.Split(strings.TrimSuffix(encoded, "\n"), "\n")
	root := doc.Content[0]
	blankBefore := map[int]bool{}

	for i := 0; i+1 < len(root.Content); i += 2 {
		k, v := root.Content[i], root.Content[i+1]
		if i > 0 {
			prevVal := root.Content[i-1]
			if !(isSimpleScalar(prevVal) && isSimpleScalar(v)) {
				if idx := firstLineWithComments(lines, k.Line); idx > 0 {
					blankBefore[idx] = true
				}
			}
		}
		if !spacedItemSections[k.Value] {
			continue
		}
		switch v.Kind {
		case yaml.SequenceNode:
			for j := 1; j < len(v.Content); j++ {
				prev, cur := v.Content[j-1], v.Content[j]
				if maxLine(prev) > prev.Line || maxLine(cur) > cur.Line {
					if idx := firstLineWithComments(lines, cur.Line); idx > 0 {
						blankBefore[idx] = true
					}
				}
			}
		case yaml.MappingNode:
			for j := 2; j+1 < len(v.Content); j += 2 {
				pk, pv := v.Content[j-2], v.Content[j-1]
				ck, cv := v.Content[j], v.Content[j+1]
				if maxLine(pv) > pk.Line || maxLine(cv) > ck.Line {
					if idx := firstLineWithComments(lines, ck.Line); idx > 0 {
						blankBefore[idx] = true
					}
				}
			}
		}
	}

	out := make([]string, 0, len(lines)+len(blankBefore))
	for i, line := range lines {
		if blankBefore[i] && len(out) > 0 && strings.TrimSpace(out[len(out)-1]) != "" {
			out = append(out, "")
		}
		out = append(out, line)
	}
	res := strings.Join(out, "\n")
	if trailingNL {
		res += "\n"
	}
	return res
}
