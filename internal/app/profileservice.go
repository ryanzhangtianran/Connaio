package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ryanzhangtianran/Connaio/internal/core"
	"github.com/ryanzhangtianran/Connaio/internal/profile"
	"github.com/wailsapp/wails/v3/pkg/application"
	"go.yaml.in/yaml/v3"
)

type Profiles struct {
	Current  string            `json:"current"`
	Profiles []profile.Profile `json:"profiles"`
}

func init() {
	application.RegisterEvent[Profiles]("profiles")
	application.RegisterEvent[string]("setting") // dotted path of a setting that changed
	application.RegisterEvent[Offer]("offer")
}

// Offer is a subscription a provider's page offered (clash://install-config), for the 配置 page to
// fill in; the user adds it, a page can't by itself.
type Offer struct {
	URL  string `json:"url"`
	Name string `json:"name"`
}

// installConfig reads clash://install-config?url=…&name=… (connaio:// too); ok only for an http(s) link.
func installConfig(raw string) (Offer, bool) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "clash" && u.Scheme != "connaio") || u.Host != "install-config" {
		return Offer{}, false
	}
	link, err := url.Parse(u.Query().Get("url"))
	if err != nil || (link.Scheme != "http" && link.Scheme != "https") || link.Host == "" {
		return Offer{}, false
	}
	return Offer{URL: link.String(), Name: u.Query().Get("name")}, true
}

// ProfileService manages subscriptions and the override, and feeds the merged config to the core.
type ProfileService struct {
	store    *profile.Store
	core     *core.Core
	settings *settingsFile
	mu       sync.Mutex // one change at a time: read the old state, change, apply, roll back
	offerMu  sync.Mutex
	offer    *Offer // offered, not yet taken (Offered)
}

// offered keeps raw's subscription for the 配置 page, which takes it as it opens or, open, at once.
func (s *ProfileService) offered(raw string) bool {
	o, ok := installConfig(raw)
	if ok {
		s.offerMu.Lock()
		s.offer = &o
		s.offerMu.Unlock()
		emit("offer", o)
	}
	return ok
}

// Offered hands the 配置 page the subscription offered last, once; nil when none waits.
func (s *ProfileService) Offered() *Offer {
	s.offerMu.Lock()
	defer s.offerMu.Unlock()
	o := s.offer
	s.offer = nil
	return o
}

func (s *ProfileService) build(pending ...VPN) ([]byte, profile.LocalRules, error) {
	enhanced := s.settings.Get().Enhanced && (headless || s.core.Daemon()) // as EnhancedService.Enabled: headless, the core is its own child, root as Connaio is
	items, err := s.store.UserItems()
	if err != nil {
		return nil, nil, err
	}
	return s.store.BuildRuntime(enhanced, s.vpnRuleSources(items, pending...))
}

// WriteConfig builds config.yaml before the core starts; nothing is running yet to reload.
func (s *ProfileService) WriteConfig() error {
	b, _, err := s.build()
	if err != nil {
		return err
	}
	if err := profile.WriteAtomic(s.core.ConfigPath(), b, 0o600); err != nil {
		return err
	}
	s.store.PruneLocalRules(b)
	return nil
}

// apply rebuilds the config, has the core binary validate it, then swaps it in and reloads.
// A rejected config never replaces the running one.
func (s *ProfileService) apply() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.applyLocked()
}

func (s *ProfileService) applyLocked(pending ...VPN) error {
	b, files, err := s.build(pending...)
	if err != nil {
		return err
	}
	next := filepath.Join(s.core.Dir, "config.next.yaml")
	if err := os.WriteFile(next, b, 0o600); err != nil {
		return err
	}
	defer os.Remove(next)
	if err := s.core.Validate(context.Background(), next); err != nil {
		return err
	}
	path := s.core.ConfigPath()
	previous, readErr := os.ReadFile(path)
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		return readErr
	}
	payload := b
	if s.core.Daemon() {
		payload, err = files.DaemonPayload(b)
		if err != nil {
			return err
		}
	}
	if err := os.Rename(next, path); err != nil {
		return err
	}
	if err := s.core.Reload(context.Background(), payload); err != nil {
		if errors.Is(readErr, os.ErrNotExist) {
			return errors.Join(err, os.Remove(path))
		}
		return errors.Join(err, profile.WriteAtomic(path, previous, 0o600))
	}
	s.store.PruneLocalRules(b)
	return nil
}

// applyEnhancement commits TUN settings and the optional capture override under the
// same lock used for profile and rule edits. A failed apply restores both inputs.
func (s *ProfileService) applyEnhancement(on bool, mode string, partial *bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	restoreOverride := func() error { return nil }
	if mode != "" {
		old, err := s.store.Override()
		if err != nil {
			return err
		}
		if err := s.store.SetPath([]string{"capture", "mode"}, mode); err != nil {
			return err
		}
		restoreOverride = func() error { return s.store.SetOverride(old) }
	}
	previous := s.settings.Get()
	restoreSettings := func() error {
		return s.settings.Update(func(st *Settings) {
			st.Enhanced, st.Partial = previous.Enhanced, previous.Partial
		})
	}
	if err := s.settings.Update(func(st *Settings) {
		st.Enhanced = on
		if partial != nil {
			st.Partial = *partial
		}
	}); err != nil {
		return errors.Join(err, restoreOverride(), restoreSettings())
	}
	if err := s.applyLocked(); err != nil {
		return errors.Join(err, restoreOverride(), restoreSettings())
	}
	return nil
}

func (s *ProfileService) changed() {
	emit("profiles", s.Profiles())
}

func (s *ProfileService) Profiles() Profiles {
	current, list := s.store.List()
	return Profiles{Current: current, Profiles: list}
}

// clients try the subscription directly first, then through the core's mixed-port (blocked hosts).
func (s *ProfileService) clients() []*http.Client { return directThenProxy(s.core, 30*time.Second) }

// Add downloads a subscription; it is applied right away when it is the first profile.
func (s *ProfileService) Add(name, link string) error {
	p, err := s.store.AddRemote(name, link, s.clients()...)
	if err != nil {
		return err
	}
	return s.added(p.ID)
}

// AddLocal stores pasted Clash YAML as a profile.
func (s *ProfileService) AddLocal(name, content string) error {
	p, err := s.store.AddLocal(name, []byte(content))
	if err != nil {
		return err
	}
	return s.added(p.ID)
}

// added announces a new profile, and applies it when it is the one in use (the first).
func (s *ProfileService) added(id string) error {
	defer s.changed()
	s.mu.Lock()
	defer s.mu.Unlock()
	if current, _ := s.store.List(); current == id {
		// one the core rejects goes again: kept as the one in use, the next launch would start with it
		if err := s.applyLocked(); errors.Is(err, core.ErrInvalid) {
			return errors.Join(err, s.store.Remove(id))
		} else if err != nil {
			return err
		}
	}
	return nil
}

// ImportFile lets the user pick a Clash YAML file and adds it as a local profile named after it.
func (s *ProfileService) ImportFile() error {
	path, err := application.Get().Dialog.OpenFile().
		SetTitle("导入配置").
		CanChooseFiles(true).
		AddFilter("Clash 配置", "*.yaml;*.yml").
		PromptForSingleSelection()
	if err != nil || path == "" {
		return err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return s.AddLocal(strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)), string(b))
}

// Content is a profile's YAML, for editing it by hand.
func (s *ProfileService) Content(id string) (string, error) { return s.store.Content(id) }

// BuiltContent returns the editable YAML for profile id (merged with defaults, overrides and
// enhanced mode for the active profile; the profile's own YAML for a non-active profile).
func (s *ProfileService) BuiltContent(id string) (string, error) {
	enhanced := s.settings.Get().Enhanced && (headless || s.core.Daemon())
	b, err := s.store.EditableFor(id, enhanced)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// SetBuiltContent saves edits to the YAML returned by BuiltContent, writing only the changed keys
// into the override (for the active profile) or into that profile, validating with the core and
// rolling back automatically if the core rejects the result.
func (s *ProfileService) SetBuiltContent(id, content string) error {
	enhanced := s.settings.Get().Enhanced && (headless || s.core.Daemon())
	current, _ := s.store.List()
	if id != "" && id != current {
		s.mu.Lock()
		defer s.mu.Unlock()
		old, err := s.store.Content(id)
		if err != nil {
			return err
		}
		if err := s.store.ApplyBuilt(id, enhanced, content); err != nil {
			return err
		}
		built, err := s.store.BuildFor(id, enhanced)
		if err != nil {
			return errors.Join(err, s.store.SetContent(id, old))
		}
		next := filepath.Join(s.core.Dir, "config.check.yaml")
		if err := os.WriteFile(next, built, 0o600); err != nil {
			return errors.Join(err, s.store.SetContent(id, old))
		}
		defer os.Remove(next)
		if err := s.core.Validate(context.Background(), next); err != nil {
			return errors.Join(err, s.store.SetContent(id, old))
		}
		return nil
	}
	return s.edit(func() error { return s.store.ApplyBuilt(id, enhanced, content) })
}

// SetContent saves a hand-edited profile; for the profile in use it is applied, and restored if the
// core rejects it.
func (s *ProfileService) SetContent(id, content string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, err := s.store.Content(id)
	if err != nil {
		return err
	}
	if err := s.store.SetContent(id, content); err != nil {
		return err
	}
	return s.applyOrRestore(id, old)
}

// applyOrRestore applies the config when profile id is the one in use, putting old back as its
// content if the core rejects it. Callers hold s.mu.
func (s *ProfileService) applyOrRestore(id, old string) error {
	if current, _ := s.store.List(); current != id {
		return nil
	}
	if err := s.applyLocked(); err != nil {
		return errors.Join(err, s.store.SetContent(id, old))
	}
	return nil
}

// Update re-downloads a subscription; one the core rejects is put back, so later edits keep
// working (its UpdatedAt stays bumped, which holds the auto-update off for an interval).
func (s *ProfileService) Update(id string) error {
	_, old, err := s.store.UpdateWithPrevious(id, s.clients()...)
	if err != nil {
		return err
	}
	defer s.changed()
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.applyOrRestore(id, old)
}

func (s *ProfileService) Remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	wasCurrent, _ := s.store.List()
	if err := s.store.Remove(id); err != nil {
		return err
	}
	defer s.changed()
	if wasCurrent == id {
		return s.applyLocked()
	}
	return nil
}

// Edit sets a profile's name and, for a subscription, its link and auto-update hours (0: never).
func (s *ProfileService) Edit(id, name, link string, interval int) error {
	if err := s.store.Edit(id, name, link, interval); err != nil {
		return err
	}
	s.changed()
	return nil
}

// UpdateAll updates every subscription, one after another; the failures come back together, by name.
func (s *ProfileService) UpdateAll() error {
	_, list := s.store.List()
	var errs []error
	for _, p := range list {
		if p.URL == "" {
			continue
		}
		if err := s.Update(p.ID); err != nil {
			errs = append(errs, fmt.Errorf("%s：%w", p.Name, err))
		}
	}
	return errors.Join(errs...)
}

// Select switches profiles; on a rejected config the previous one stays selected and running.
func (s *ProfileService) Select(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	previous, _ := s.store.List()
	if err := s.store.Select(id); err != nil {
		return err
	}
	defer s.changed()
	if err := s.applyLocked(); err != nil {
		if previous != "" {
			_ = s.store.Select(previous)
		}
		return err
	}
	return nil
}

// OverrideParts is the override as the page edits it: what any Clash client reads, and what only
// Connaio's core does (profile.Store.SplitOverride).
type OverrideParts struct {
	Clash   string `json:"clash"`
	Connaio string `json:"connaio"`
}

func (s *ProfileService) OverrideParts() (OverrideParts, error) {
	clash, connaio, err := s.store.SplitOverride()
	if err != nil {
		return OverrideParts{}, err
	}
	format := func(text string) string {
		if f, err := profile.FormatBlock(text); err == nil && strings.TrimSpace(text) != "" {
			return f
		}
		return text
	}
	return OverrideParts{format(clash), format(connaio)}, nil
}

// SetOverrideParts saves the two parts as the override, Connaio's items first, and applies it.
func (s *ProfileService) SetOverrideParts(p OverrideParts) error {
	return s.edit(func() error { return s.store.JoinOverride(p.Clash, p.Connaio) })
}

// ImportOverride merges a chosen YAML file into the override (profile.Store.ImportOverride) and
// applies it; nothing happens when no file is chosen.
func (s *ProfileService) ImportOverride() error {
	path, err := application.Get().Dialog.OpenFile().
		SetTitle("导入覆写").
		CanChooseFiles(true).
		AddFilter("YAML", "*.yaml;*.yml").
		PromptForSingleSelection()
	if err != nil || path == "" {
		return err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return s.MergeOverride(string(b))
}

// MergeOverride merges YAML text into the override and applies it: ImportOverride's file.
func (s *ProfileService) MergeOverride(text string) error {
	return s.edit(func() error { return s.store.ImportOverride(text) })
}

// edit runs a change to the override and applies it; if the core rejects the result the override
// is restored, so a bad form entry never breaks the running config. The whole sequence holds the
// lock: two edits at once would otherwise roll each other's work back.
func (s *ProfileService) edit(change func() error, pending ...VPN) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.editLocked(change, pending...)
}

func (s *ProfileService) editLocked(change func() error, pending ...VPN) error {
	old, err := s.store.Override()
	if err != nil {
		return err
	}
	if err := change(); err != nil {
		return err
	}
	if err := s.applyLocked(pending...); err != nil {
		return errors.Join(err, s.store.SetOverride(old))
	}
	return nil
}

// UserItems are the proxies, groups, rules and tunnels added from the GUI (kept in the override).
// Rules are the ones the config kept, in the core's order (see ownRules): the Rules page skips the capture filter.
func (s *ProfileService) UserItems() (profile.UserItems, error) {
	items, err := s.store.UserItems()
	if err != nil {
		return items, err
	}
	items.Rules, _, err = s.ownRules()
	if err != nil || s.settings == nil {
		return items, err
	}
	items.RuleVPNs = s.vpnRuleSources(items)
	items.RuleSizes = profile.RuleSizes(items.Rules, items.RuleVPNs)
	return items, nil
}

// Match saved routes exactly. SetVPN applies the new rules before it commits
// the draft, so the first reload must include its pending version too.
func (s *ProfileService) vpnRuleSources(items profile.UserItems, pending ...VPN) map[string]string {
	if s.settings == nil {
		return nil
	}
	sources := make(map[string]string)
	drafts := s.settings.Get().VPNs
	for _, v := range pending {
		if drafts == nil {
			drafts = make(map[string]VPN)
		}
		drafts[v.name()] = v
	}
	visible := make(map[string]bool, len(items.Rules))
	for _, line := range items.Rules {
		visible[line] = true
	}
	for _, p := range items.Proxies {
		name, _ := p["name"].(string)
		v, ok := drafts[name]
		if !ok || !isVPN(p) || p["type"] != v.Proxy["type"] {
			continue
		}
		for _, line := range v.Rules {
			target := profile.RuleTarget(line)
			if (target == name || target == groupOf(name)) && visible[line] {
				sources[line] = name
			}
		}
	}
	return sources
}

// ownRules are the GUI-added rules the config kept, first after the capture filter, and at[i] the
// prepend-rules index of configured rule i: Merge drops one whose policy is gone, which would
// otherwise shift every index after it onto the wrong rule.
func (s *ProfileService) ownRules() (rules []string, at []int, err error) {
	items, err := s.store.UserItems()
	if err != nil {
		return nil, nil, err
	}
	v, err := s.store.Value(false, []string{"rules"})
	if err != nil {
		return nil, nil, err
	}
	list, _ := v.([]any)
	for i, r := range items.Rules {
		if len(at) < len(list) && list[len(at)] == any(r) {
			rules, at = append(rules, r), append(at, i)
		}
	}
	return rules, at, nil
}

// AddRule makes rule permanent by prepending it in the override.
// AddRule puts rule ahead of the rest of the user's rules but behind the connected VPNs' routes:
// a rule such as PROCESS-NAME,ssh,DIRECT would otherwise take what is for a VPN's subnets off it,
// and where it landed would depend on whether the VPN was connected before or after it was added.
func (s *ProfileService) AddRule(rule string) error {
	vpns, err := s.activeVPNs()
	if err != nil {
		return err
	}
	targets := map[string]bool{}
	for _, v := range vpns {
		targets[v.name()], targets[groupOf(v.name())] = true, true
	}
	return s.edit(func() error {
		return s.store.InsertRule(rule, func(r string) bool { return targets[profile.RuleTarget(r)] })
	})
}

func (s *ProfileService) RemoveRule(rule string) error {
	return s.edit(func() error { return s.store.RemoveRule(rule) })
}

// AddProxy adds a node, also placing it at the front of the given groups. extra is YAML merged
// over the form's fields, for settings the form doesn't cover.
func (s *ProfileService) AddProxy(proxy map[string]any, extra string, groups []string) error {
	if err := profile.MergeYAML(proxy, extra); err != nil {
		return err
	}
	if err := cleanProxyTestURL(proxy, false); err != nil {
		return err
	}
	return s.edit(func() error { return s.store.AddProxy(proxy, groups) })
}

// Proxy is a proxy's fields as the core gets them (profile, override and patches merged).
func (s *ProfileService) Proxy(name string) (map[string]any, error) {
	v, err := s.store.Value(false, []string{"proxies"})
	if err != nil {
		return nil, err
	}
	list, _ := v.([]any)
	for _, p := range list {
		if m, ok := p.(map[string]any); ok && m["name"] == name {
			return m, nil
		}
	}
	return nil, fmt.Errorf("没有名为 %s 的代理", name)
}

// EditProxy changes the named proxy by patch, only the fields edited (a null removes one), with
// extra YAML merged over it as in AddProxy.
func (s *ProfileService) EditProxy(name string, patch map[string]any, extra string) error {
	if err := profile.MergeYAML(patch, extra); err != nil {
		return err
	}
	if err := cleanProxyTestURL(patch, true); err != nil {
		return err
	}
	if err := s.edit(func() error { return s.store.EditProxy(name, patch) }); err != nil {
		return err
	}
	if s.settings != nil {
		if active, err := s.activeVPNs(); err == nil {
			if i := slices.IndexFunc(active, func(v VPN) bool { return v.name() == name && !v.Profile }); i >= 0 {
				s.saveDraft(active[i], "")
			}
		}
	}
	return nil
}

// cleanProxyTestURL validates and normalizes proxy["test-url"] in place. When patch is true, an
// empty URL is kept as nil so applyPatch deletes any previous value; otherwise the key is removed.
// For non-VPN nodes on add, defaultTestURL is omitted since it is already their default.
func cleanProxyTestURL(proxy map[string]any, patch bool) error {
	raw, ok := proxy["test-url"]
	if !ok || raw == nil {
		return nil
	}
	s, ok := raw.(string)
	if !ok {
		return errors.New("测速地址须为 http 或 https 地址")
	}
	u, err := cleanTestURL(s)
	if err != nil {
		return err
	}
	if u == "" || (!patch && !isVPN(proxy) && u == defaultTestURL) {
		if patch {
			proxy["test-url"] = nil
		} else {
			delete(proxy, "test-url")
		}
		return nil
	}
	proxy["test-url"] = u
	return nil
}

func (s *ProfileService) RemoveProxy(name string) error {
	return s.edit(func() error { return s.store.RemoveProxy(name) })
}

func (s *ProfileService) AddGroup(group map[string]any) error {
	return s.edit(func() error { return s.store.AddGroup(group) })
}

// Group is the named group as the config has it, for editing.
func (s *ProfileService) Group(name string) (map[string]any, error) {
	v, err := s.store.Value(false, []string{"proxy-groups"})
	if err != nil {
		return nil, err
	}
	list, _ := v.([]any)
	for _, g := range list {
		if m, ok := g.(map[string]any); ok && m["name"] == name {
			return m, nil
		}
	}
	return nil, fmt.Errorf("没有名为 %s 的策略组", name)
}

// EditGroup replaces the named group; its name stays.
func (s *ProfileService) EditGroup(name string, group map[string]any) error {
	return s.edit(func() error { return s.store.EditGroup(name, group) })
}

func (s *ProfileService) RemoveGroup(name string) error {
	return s.edit(func() error { return s.store.RemoveGroup(name) })
}

func (s *ProfileService) AddTunnel(tunnel map[string]any) error {
	return s.edit(func() error { return s.store.AddTunnel(tunnel) })
}

func (s *ProfileService) EditTunnel(name string, tunnel map[string]any) error {
	return s.edit(func() error { return s.store.EditTunnel(name, tunnel) })
}

// SetTunnelDisabled stops a tunnel (kept in the config, not connected) or starts it again.
func (s *ProfileService) SetTunnelDisabled(name string, disabled bool) error {
	return s.edit(func() error { return s.store.SetTunnelDisabled(name, disabled) })
}

func (s *ProfileService) RemoveTunnel(name string) error {
	return s.edit(func() error { return s.store.RemoveTunnel(name) })
}

// EditRule rewrites the GUI-added rule at index (excluding the core's capture filter), where it stands.
func (s *ProfileService) EditRule(index int, rule string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	own, at, err := s.ownRules()
	if err != nil {
		return err
	}
	if index < 0 || index >= len(at) {
		return errors.New("只能编辑自己添加的规则")
	}
	change := func() error { return s.store.ReplaceRule(at[index], rule) }
	return s.editRouteLocked(change, own[index], rule)
}

// A route edited in the rules page keeps its source while it still targets
// the same VPN. Commit the updated draft only after a successful reload.
func (s *ProfileService) editRouteLocked(change func() error, old, next string) error {
	items, err := s.store.UserItems()
	if err != nil {
		return err
	}
	if s.settings != nil {
		if name := s.vpnRuleSources(items)[old]; name != "" {
			v := s.settings.Get().VPNs[name]
			v.Rules = slices.Clone(v.Rules)
			if target := profile.RuleTarget(next); target == name || target == groupOf(name) {
				for i, line := range v.Rules {
					if line == old {
						v.Rules[i] = next
					}
				}
			} else {
				v.Rules = slices.DeleteFunc(v.Rules, func(line string) bool { return line == old })
			}
			if err := s.editLocked(change, v); err != nil {
				return err
			}
			s.saveDraft(v, "")
			return nil
		}
	}
	return s.editLocked(change)
}

// MoveRule swaps two visible rows, keeping grouped VPN routes together.
func (s *ProfileService) MoveRule(index, delta int) error {
	return s.edit(func() error {
		own, at, err := s.ownRules()
		if err != nil {
			return err
		}
		items, err := s.store.UserItems()
		if err != nil {
			return err
		}
		sizes := profile.RuleSizes(own, s.vpnRuleSources(items))
		start := 0
		for i, size := range sizes {
			middle := start + size
			if i+1 < len(sizes) && ((delta == 1 && index == start) || (delta == -1 && index == middle)) {
				return s.store.SwapRuleRows(at[start:middle], at[middle:middle+sizes[i+1]])
			}
			start = middle
		}
		return errors.New("只能调整自己添加的规则的顺序")
	})
}

// DeleteRule removes the rule at index (excluding the core's capture filter): a GUI-added one from the override,
// one of the profile's by hiding it, so the profile's other rules keep following the subscription.
func (s *ProfileService) DeleteRule(index int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	own, _, err := s.ownRules()
	if err != nil {
		return err
	}
	if index >= 0 && index < len(own) {
		rule := own[index]
		return s.editRouteLocked(func() error { return s.store.RemoveRule(rule) }, rule, "")
	}
	v, err := s.store.Value(false, []string{"rules"})
	if err != nil {
		return err
	}
	list, _ := v.([]any)
	if index < 0 || index >= len(list) {
		return fmt.Errorf("没有第 %d 条规则", index)
	}
	rule, _ := list[index].(string)
	if strings.HasPrefix(strings.ToUpper(rule), "MATCH,") {
		return errors.New("MATCH 是兜底规则，不能删除")
	}
	return s.editLocked(func() error { return s.store.HideRule(rule) })
}

// Set writes a dotted setting such as "dns.enhanced-mode" into the override and applies it.
func (s *ProfileService) Set(path string, value any) error {
	if err := s.edit(func() error { return s.store.SetPath(strings.Split(path, "."), value) }); err != nil {
		return err
	}
	emit("setting", path)
	return nil
}

// Format re-indents YAML (two spaces, comments kept); profiles are stored formatted anyway.
func (s *ProfileService) Format(text string) (string, error) { return profile.Format(text) }

// SetText is Set with the value typed as YAML, as in the override: "true", "7890", "[a, b]",
// "{enable: true}"; anything else is a string.
func (s *ProfileService) SetText(path, text string) error {
	path = strings.TrimSpace(path)
	if path == "" || strings.Contains(path, "..") || strings.HasPrefix(path, ".") || strings.HasSuffix(path, ".") {
		return fmt.Errorf("字段格式不对：%q", path)
	}
	var value any
	if err := yaml.Unmarshal([]byte(text), &value); err != nil {
		return fmt.Errorf("值无法解析：%w", err)
	}
	return s.Set(path, value)
}

// Value reads a dotted setting from the effective config (defaults, profile and override merged).
// capture.* reads as if enhanced, so the chosen scope shows while enhanced mode is off too.
func (s *ProfileService) Value(path string) (any, error) {
	enhanced := s.settings.Get().Enhanced && (headless || s.core.Daemon()) || strings.HasPrefix(path, "capture.")
	return s.store.Value(enhanced, strings.Split(path, "."))
}

func (s *ProfileService) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	go func() {
		t := time.NewTicker(10 * time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-t.C:
				for _, id := range s.store.Due(now) {
					if err := s.Update(id); err != nil {
						notify("error", "订阅自动更新失败（%s）：%v", id, err)
					}
				}
			}
		}
	}()
	return nil
}
