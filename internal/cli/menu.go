package cli

import (
	"bufio"
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/huh"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// tabEntry defines a top-level tab in the gh-dash / mihomo-tui style navigation bar.
type tabEntry struct {
	id, label, key, num string
}

var tabs = []tabEntry{
	{"status", "状态", "s", "1"},
	{"mode", "出站模式", "m", "2"},
	{"nodes", "节点", "n", "3"},
	{"connections", "连接", "c", "4"},
	{"profiles", "配置", "p", "5"},
	{"vpn", "VPN", "v", "6"},
	{"tun", "TUN", "t", "7"},
	{"tunnels", "反向隧道", "r", "8"},
	{"service", "服务", "d", "9"},
	{"help", "帮助", "?", "0"},
}

const connectionsRefreshInterval = time.Second

// Dracula+ harmonized palette on transparent terminal background.
var (
	cText   = lipgloss.Color("#f8f8f2")
	cMuted  = lipgloss.Color("#8b92ab")
	cBorder = lipgloss.Color("#44475a")
	cSel    = lipgloss.Color("#3a3d52")
	cAccent = lipgloss.Color("#8be9fd")
	cTitle  = lipgloss.Color("#bd93f9")
	cOK     = lipgloss.Color("#50fa7b")
	cWarn   = lipgloss.Color("#f1fa8c")
	cErr    = lipgloss.Color("#ff5555")
	cBase   = lipgloss.Color("#282a36")

	modeColor = map[string]lipgloss.Color{"rule": cAccent, "global": cTitle, "direct": cOK}

	dim   = lipgloss.NewStyle().Foreground(cMuted)
	theme = formTheme()
)

func fg(c lipgloss.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }

// formTheme styles huh text-input and confirm dialogs inside the rounded workspace card.
func formTheme() *huh.Theme {
	t := huh.ThemeBase()
	t.Form.Base = lipgloss.NewStyle()
	f := &t.Focused
	f.Base, f.Card = lipgloss.NewStyle(), lipgloss.NewStyle()
	f.Title = fg(cText).Bold(true)
	f.Description = fg(cMuted)
	f.ErrorIndicator, f.ErrorMessage = fg(cErr).SetString(" *"), fg(cErr)
	f.FocusedButton = lipgloss.NewStyle().Padding(0, 2).MarginRight(1).Foreground(cBase).Background(cAccent).Bold(true)
	f.BlurredButton = lipgloss.NewStyle().Padding(0, 2).MarginRight(1).Foreground(cMuted).Background(cSel)
	f.Next = f.FocusedButton
	f.TextInput.Cursor, f.TextInput.Prompt = fg(cAccent), fg(cAccent)
	f.TextInput.Placeholder, f.TextInput.Text = fg(cMuted), fg(cText)
	t.Blurred = t.Focused
	t.Blurred.Title = fg(cMuted)
	return t
}

// Menu launches the interactive TUI when connaio is run without arguments in a terminal.
func Menu(in io.Reader, out io.Writer) error {
	last, err := tea.NewProgram(newModel(), tea.WithAltScreen(), tea.WithInput(in), tea.WithOutput(out)).Run()
	if m, ok := last.(model); ok && m.updated && err == nil {
		return syscall.Exec(exe(), os.Args, os.Environ())
	}
	return err
}

// listItem is a single row in a strictly column-aligned interactive list.
type listItem struct {
	label      string
	desc       string
	badge      string
	badgeColor lipgloss.Color
	value      string
	index      int
}

// listView renders an optional status header + divider and a scrollable, aligned selectable list.
type listView struct {
	header   string
	subtitle string
	items    []listItem
	cursor   int
	offset   int
	onSelect func(listItem) tea.Cmd
	onBack   func() tea.Cmd
}

type model struct {
	w, h    int
	tab     int
	session uint64 // monotonically incremented on tab switch so stale async results are ignored

	vp     viewport.Model
	list   *listView
	form   *huh.Form
	submit func() tea.Cmd
	subTit string // subtitle for active form or result view

	head    head
	busy    bool
	updated bool

	watchingConnections bool
	connectionsSession  uint64
}

type (
	contentMsg struct {
		session  uint64
		subtitle string
		body     string
		refresh  bool // refresh header after this result
	}
	listMsg struct {
		session uint64
		list    *listView
		refresh bool
	}
	formMsg struct {
		session  uint64
		subtitle string
		submit   func() tea.Cmd
		fields   []huh.Field
	}
	headMsg            head
	updatedMsg         struct{}
	connectionsTickMsg uint64
	connectionsMsg     struct {
		session uint64
		body    string
	}
	doneMsg struct {
		session uint64
		title   string
		err     error
	}
)

type head struct {
	mode  string
	color lipgloss.Color
	parts []part
}

type part struct {
	k, v string
	c    lipgloss.Color
}

func newModel() model {
	return model{
		head: head{mode: "读取中", color: cMuted},
		vp:   viewport.New(0, 0),
		busy: true,
	}
}

func (m model) Init() tea.Cmd {
	return tea.Batch(refreshHead, loadStatus(m.session))
}

func refreshHead() tea.Msg { return headMsg(summary()) }

// --- Layout math (strict width & height invariants) ---

func (m model) outerPadX() int {
	switch {
	case m.w >= 50:
		return 2
	case m.w >= 24:
		return 1
	default:
		return 0
	}
}

func (m model) frameW() int { return max(m.w-2*m.outerPadX(), 12) }

func (m model) topPad() int {
	if m.h >= 12 {
		return 1
	}
	return 0
}

func (m model) botPad() int {
	if m.h >= 12 {
		return 1
	}
	return 0
}

func (m model) tabGap() int {
	if m.h >= 14 {
		return 1
	}
	return 0
}

func (m model) cardOuterH() int {
	return max(m.h-m.topPad()-1-m.tabGap()-1-m.botPad(), 3)
}

func (m model) cardPadY() int {
	if m.cardOuterH() >= 8 {
		return 1
	}
	return 0
}

func (m model) cardPadX() int {
	if m.frameW() >= 36 {
		return 1
	}
	return 0
}

func (m model) cardBodyW() int { return max(m.frameW()-2-2*m.cardPadX(), 10) }

func (m model) gutter() int {
	if m.cardBodyW() >= 20 {
		return 2
	}
	return 0
}

func (m model) innerW() int { return max(m.cardBodyW()-2*m.gutter(), 8) }
func (m model) innerH() int { return max(m.cardOuterH()-2-2*m.cardPadY(), 1) }

func (m *model) layout() {
	m.vp.Width, m.vp.Height = m.innerW(), m.innerH()
	if m.form != nil {
		m.form = m.form.WithWidth(m.innerW())
	}
	if m.list == nil && m.form == nil && tabs[m.tab].id == "help" {
		m.vp.SetContent(renderHelp(m.innerW()))
	}
}

// --- Update loop ---

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.layout()
		return m, nil
	case headMsg:
		m.head = head(msg)
		return m, nil
	case contentMsg:
		if msg.session != m.session {
			return m, nil
		}
		m.busy, m.list, m.form, m.subTit = false, nil, nil, msg.subtitle
		m.vp.SetContent(msg.body)
		m.vp.GotoTop()
		if msg.refresh {
			return m, refreshHead
		}
		return m, nil
	case listMsg:
		if msg.session != m.session {
			return m, nil
		}
		m.busy, m.list, m.form, m.subTit = false, msg.list, nil, ""
		if msg.refresh {
			return m, refreshHead
		}
		return m, nil
	case formMsg:
		if msg.session != m.session {
			return m, nil
		}
		m.busy, m.list = false, nil
		return m, m.openForm(msg.subtitle, msg.submit, msg.fields...)
	case connectionsTickMsg:
		if m.watchingConnections && uint64(msg) == m.connectionsSession {
			return m, readConnections(m.connectionsSession)
		}
		return m, nil
	case connectionsMsg:
		if !m.watchingConnections || msg.session != m.connectionsSession {
			return m, nil
		}
		m.busy = false
		m.vp.SetContent(msg.body)
		m.vp.SetYOffset(m.vp.YOffset)
		return m, tea.Tick(connectionsRefreshInterval, func(time.Time) tea.Msg {
			return connectionsTickMsg(msg.session)
		})
	case doneMsg:
		if msg.session != m.session {
			return m, nil
		}
		body := fg(cOK).Bold(true).Render("✓ " + msg.title + "完成")
		if msg.err != nil {
			body = errLine(msg.err)
		}
		m.busy, m.list, m.form, m.subTit = false, nil, nil, ""
		m.vp.SetContent(body + "\n\n" + dim.Render("输出已显示在终端中，按 Esc 返回"))
		m.vp.GotoTop()
		return m, refreshHead
	case updatedMsg:
		m.updated = true
		return m, tea.Quit
	}

	if m.form != nil {
		return m.updateForm(msg)
	}

	if k, ok := msg.(tea.KeyMsg); ok {
		s := k.String()
		switch {
		case s == "ctrl+c" || s == "q":
			return m, tea.Quit
		case s == "tab":
			return m.switchTab((m.tab + 1) % len(tabs))
		case s == "shift+tab":
			return m.switchTab((m.tab + len(tabs) - 1) % len(tabs))
		case s == "right" || s == "l":
			return m.switchTab((m.tab + 1) % len(tabs))
		case s == "left" || s == "h":
			if m.list != nil && m.list.onBack != nil {
				return m.runStep(m.list.onBack)
			}
			return m.switchTab((m.tab + len(tabs) - 1) % len(tabs))
		case s == "esc":
			if m.list != nil && m.list.onBack != nil {
				return m.runStep(m.list.onBack)
			}
			if m.watchingConnections {
				return m.switchTab(0)
			}
			// If viewing an action result on an interactive tab, reload the tab's list.
			if m.list == nil && tabs[m.tab].id != "status" && tabs[m.tab].id != "help" {
				return m.switchTab(m.tab)
			}
			return m, nil
		default:
			if i := slices.IndexFunc(tabs, func(t tabEntry) bool { return t.key == s || t.num == s }); i >= 0 {
				return m.switchTab(i)
			}
		}

		if m.list != nil && !m.busy {
			switch s {
			case "up", "k":
				if len(m.list.items) > 0 {
					m.list.cursor = (m.list.cursor + len(m.list.items) - 1) % len(m.list.items)
				}
				return m, nil
			case "down", "j":
				if len(m.list.items) > 0 {
					m.list.cursor = (m.list.cursor + 1) % len(m.list.items)
				}
				return m, nil
			case "enter":
				if len(m.list.items) > 0 && m.list.onSelect != nil {
					it := m.list.items[m.list.cursor]
					return m.runStep(func() tea.Cmd { return m.list.onSelect(it) })
				}
				return m, nil
			}
		}

		if m.list == nil && !m.busy && s == "enter" {
			if tabs[m.tab].id == "status" {
				return m.switchTab(0)
			}
			if tabs[m.tab].id != "help" && tabs[m.tab].id != "connections" {
				return m.switchTab(m.tab)
			}
		}
	}

	var cmd tea.Cmd
	m.vp, cmd = m.vp.Update(msg)
	return m, cmd
}

func (m model) runStep(fn func() tea.Cmd) (tea.Model, tea.Cmd) {
	if m.busy {
		return m, nil
	}
	m.busy = true
	m.list = nil
	m.vp.SetContent(dim.Render("◌ 处理中…"))
	return m, bg(fn)
}

func (m model) updateForm(msg tea.Msg) (tea.Model, tea.Cmd) {
	if k, ok := msg.(tea.KeyMsg); ok {
		switch k.String() {
		case "ctrl+c":
			return m, tea.Quit
		case "esc":
			m.form = nil
			return m.switchTab(m.tab)
		}
	}
	f, cmd := m.form.Update(msg)
	m.form = f.(*huh.Form)
	switch m.form.State {
	case huh.StateCompleted:
		submit := m.submit
		m.form, m.busy = nil, true
		m.vp.SetContent(dim.Render("◌ 处理中…"))
		return m, tea.Batch(cmd, bg(submit))
	case huh.StateAborted:
		m.form = nil
		return m.switchTab(m.tab)
	}
	return m, cmd
}

func (m *model) openForm(subtitle string, submit func() tea.Cmd, fields ...huh.Field) tea.Cmd {
	m.subTit, m.submit = subtitle, submit
	m.form = huh.NewForm(huh.NewGroup(fields...)).WithTheme(theme).WithShowHelp(false)
	m.layout()
	return m.form.Init()
}

// switchTab activates tabs[i] and begins loading its content immediately.
func (m model) switchTab(i int) (tea.Model, tea.Cmd) {
	m.tab = i
	m.session++
	m.watchingConnections = false
	m.form = nil
	m.list = nil
	m.subTit = ""
	sess := m.session
	id := tabs[i].id

	switch id {
	case "help":
		m.busy = false
		m.vp.SetContent(renderHelp(m.innerW()))
		m.vp.GotoTop()
		return m, nil
	case "service":
		m.busy = false
		m.list = serviceList(sess)
		return m, nil
	case "connections":
		m.watchingConnections = true
		m.connectionsSession++
		m.busy = true
		m.vp.SetContent(dim.Render("◌ 读取中…"))
		m.vp.GotoTop()
		return m, readConnections(m.connectionsSession)
	}

	m.busy = true
	m.vp.SetContent(dim.Render("◌ 读取中…"))
	m.vp.GotoTop()

	switch id {
	case "status":
		return m, tea.Batch(refreshHead, loadStatus(sess))
	case "mode":
		return m, bg(func() tea.Cmd { return loadMode(sess) })
	case "nodes":
		return m, bg(func() tea.Cmd { return loadGroups(sess) })
	case "profiles":
		return m, bg(func() tea.Cmd { return loadProfiles(sess) })
	case "vpn":
		return m, bg(func() tea.Cmd { return loadVPN(sess) })
	case "tun":
		return m, bg(func() tea.Cmd { return loadTUN(sess) })
	case "tunnels":
		return m, bg(func() tea.Cmd { return loadTunnels(sess) })
	}
	return m, nil
}

// --- Async helpers ---

func bg(step func() tea.Cmd) tea.Cmd {
	return func() tea.Msg {
		if c := step(); c != nil {
			return c()
		}
		return nil
	}
}

func showContent(sess uint64, subtitle, body string, refresh bool) tea.Cmd {
	return func() tea.Msg { return contentMsg{sess, subtitle, body, refresh} }
}

func showList(sess uint64, l *listView) tea.Cmd {
	return func() tea.Msg { return listMsg{sess, l, false} }
}

func showForm(sess uint64, subtitle string, submit func() tea.Cmd, fields ...huh.Field) tea.Cmd {
	return func() tea.Msg { return formMsg{sess, subtitle, submit, fields} }
}

func showOffline(sess uint64, err error) tea.Cmd {
	return showContent(sess, "", renderOffline(err), false)
}

func captureCmd(sess uint64, subtitle string, args ...string) tea.Cmd {
	return captureFn(sess, subtitle, func(out io.Writer) error { return Main(args, out) })
}

func captureFn(sess uint64, subtitle string, fn func(io.Writer) error) tea.Cmd {
	return func() tea.Msg {
		var b bytes.Buffer
		if err := fn(&b); err != nil {
			return contentMsg{sess, subtitle, errLine(err), false}
		}
		body := styleOutput(unruled(b.String()))
		if body == "" {
			body = fg(cOK).Bold(true).Render("✓ 操作已完成")
		}
		return contentMsg{sess, subtitle, body, true}
	}
}

// --- Tab loaders ---

func loadStatus(sess uint64) tea.Cmd {
	return func() tea.Msg {
		c, err := client0()
		if err != nil {
			return contentMsg{sess, "", renderOffline(err), false}
		}
		var b bytes.Buffer
		if err := run(c, "status", nil, false, defaultAddr(), &b); err != nil {
			return contentMsg{sess, "", renderOffline(err), false}
		}
		return contentMsg{sess, "", styleStatus(unruled(b.String())), false}
	}
}

func loadMode(sess uint64) tea.Cmd {
	c, err := client0()
	if err != nil {
		return showOffline(sess, err)
	}
	var cur string
	if err := c.call(&cur, "CoreService.Mode"); err != nil {
		return showOffline(sess, err)
	}
	cur = strings.TrimSpace(cur)
	modes := []struct {
		id, label string
		color     lipgloss.Color
	}{
		{"rule", "规则", cAccent},
		{"global", "全局", cTitle},
		{"direct", "直连", cOK},
	}
	var items []listItem
	cursor := 0
	for i, md := range modes {
		it := listItem{label: md.label, value: md.id}
		if cur == md.id {
			it.badge = "● 当前"
			it.badgeColor = md.color
			cursor = i
		}
		items = append(items, it)
	}
	return showList(sess, &listView{
		items:  items,
		cursor: cursor,
		onSelect: func(it listItem) tea.Cmd {
			return func() tea.Msg {
				var b bytes.Buffer
				if err := Main([]string{"mode", it.value}, &b); err != nil {
					return contentMsg{sess, "", errLine(err), false}
				}
				msg := loadMode(sess)()
				if lm, ok := msg.(listMsg); ok {
					lm.refresh = true
					return lm
				}
				return msg
			}
		},
	})
}

func loadGroups(sess uint64) tea.Cmd {
	c, err := client0()
	if err != nil {
		return showOffline(sess, err)
	}
	var all []group
	if err := c.call(&all, "CoreService.Groups"); err != nil {
		return showOffline(sess, err)
	}
	var groups []group
	var items []listItem
	for _, g := range all {
		if g.Name == "GLOBAL" {
			continue
		}
		desc := ""
		if g.Type != "Selector" {
			desc = "自动"
		}
		groups = append(groups, g)
		items = append(items, listItem{
			label:      g.Name,
			desc:       desc,
			badge:      "→ " + cmp.Or(g.Now, "—"),
			badgeColor: cAccent,
			index:      len(groups) - 1,
		})
	}
	if len(items) == 0 {
		return showContent(sess, "", dim.Render("暂无策略组"), false)
	}
	return showList(sess, &listView{
		items: items,
		onSelect: func(it listItem) tea.Cmd {
			return loadGroupNodes(sess, groups[it.index])
		},
	})
}

func loadGroupNodes(sess uint64, g group) tea.Cmd {
	const testVal = "\x00test"
	items := []listItem{{
		label: "测试延迟",
		value: testVal,
	}}
	cursor := 0
	if g.Type == "Selector" {
		for _, p := range g.All {
			b, bc := delayBadge(p.Delay)
			desc := ""
			if p.Name == g.Now {
				desc = "● 当前"
				cursor = len(items)
			}
			items = append(items, listItem{
				label:      p.Name,
				desc:       desc,
				badge:      b,
				badgeColor: bc,
				value:      p.Name,
			})
		}
	}
	sub := g.Name + "  " + dim.Render("当前 "+cmp.Or(g.Now, "—"))
	if g.Type != "Selector" {
		sub += dim.Render("（自动选择，不可手动切换）")
	}
	return showList(sess, &listView{
		subtitle: sub,
		items:    items,
		cursor:   cursor,
		onBack:   func() tea.Cmd { return loadGroups(sess) },
		onSelect: func(it listItem) tea.Cmd {
			if it.value == testVal {
				return captureCmd(sess, g.Name+" · 延迟测试", "test", g.Name)
			}
			return captureCmd(sess, g.Name+" · 切换节点", "select", g.Name, it.value)
		},
	})
}

func delayBadge(ms int) (string, lipgloss.Color) {
	switch {
	case ms <= 0:
		return delay(ms), cMuted
	case ms < 150:
		return delay(ms), cOK
	case ms < 400:
		return delay(ms), cWarn
	default:
		return delay(ms), cErr
	}
}

func readConnections(session uint64) tea.Cmd {
	return func() tea.Msg {
		c, err := client0()
		if err != nil {
			return connectionsMsg{session, renderOffline(err)}
		}
		var conns []struct {
			Process, App, Source, Host, Port, Rule, Chain string
			Upload, Download                              int64
		}
		if err := c.call(&conns, "CoreService.Connections"); err != nil {
			return connectionsMsg{session, renderOffline(err)}
		}
		if len(conns) == 0 {
			return connectionsMsg{session, dim.Render("当前没有连接")}
		}
		rows := make([][]string, 0, len(conns))
		for _, x := range conns {
			rows = append(rows, []string{
				cmp.Or(x.App, x.Process, x.Source, "—"),
				x.Host + ":" + x.Port,
				cmp.Or(x.Rule, "—"),
				cmp.Or(x.Chain, "DIRECT"),
				"↑" + size(x.Upload) + " ↓" + size(x.Download),
			})
		}
		return connectionsMsg{session, renderTable(
			[]string{"应用", "目标", "规则", "策略", "流量"},
			rows,
			func(col int, val string) string {
				switch col {
				case 1:
					return fg(cText).Render(val)
				case 3:
					if val == "DIRECT" {
						return fg(cOK).Render(val)
					}
					return fg(cAccent).Render(val)
				default:
					return dim.Render(val)
				}
			},
		)}
	}
}

func loadProfiles(sess uint64) tea.Cmd {
	c, err := client0()
	if err != nil {
		return showOffline(sess, err)
	}
	var ps struct {
		Current  string
		Profiles []profileEntry
	}
	if err := c.call(&ps, "ProfileService.Profiles"); err != nil {
		return showOffline(sess, err)
	}
	var rows [][]string
	for _, p := range ps.Profiles {
		mark, source := "  ", "本地"
		if p.URL != "" {
			source = hostOf(p.URL)
		}
		if p.ID == ps.Current {
			mark = "* "
		}
		rows = append(rows, []string{mark + p.Name, source, p.UpdatedAt.Local().Format("2006-01-02 15:04")})
	}
	header := ""
	if len(rows) > 0 {
		header = renderTable(nil, rows, func(col int, val string) string {
			if col == 0 {
				if strings.HasPrefix(val, "* ") {
					return fg(cOK).Bold(true).Render("● ") + fg(cText).Bold(true).Render(val[2:])
				}
				return fg(cText).Render(val)
			}
			return dim.Render(val)
		})
	}
	items := []listItem{
		{label: "使用配置", value: "use"},
		{label: "更新订阅", value: "update"},
		{label: "更新规则集", value: "update-resources"},
		{label: "更新 GeoIP 数据库", value: "update-geo"},
		{label: "添加订阅", value: "add"},
		{label: "修改订阅地址", value: "edit"},
		{label: "删除配置", value: "remove"},
	}
	return showList(sess, &listView{
		header: header,
		items:  items,
		onSelect: func(it listItem) tea.Cmd {
			switch it.value {
			case "add":
				return addProfileForm(sess)
			case "update-resources":
				return captureCmd(sess, "更新规则集", "resources", "update")
			case "update-geo":
				return captureCmd(sess, "更新 GeoIP 数据库", "resources", "geo")
			default:
				return pickProfileList(sess, it.value)
			}
		},
	})
}

func addProfileForm(sess uint64) tea.Cmd {
	link, name := "", ""
	return showForm(sess, "添加订阅", func() tea.Cmd { return captureCmd(sess, "添加订阅", "profile", "add", link, name) },
		huh.NewInput().Title("订阅地址").Placeholder("https://…").Value(&link).Validate(func(s string) error {
			if !strings.HasPrefix(s, "http://") && !strings.HasPrefix(s, "https://") {
				return errors.New("以 http:// 或 https:// 开头")
			}
			return nil
		}),
		huh.NewInput().Title("名称").Placeholder("留空则使用域名").Value(&name))
}

func pickProfileList(sess uint64, action string) tea.Cmd {
	c, err := client0()
	if err != nil {
		return showOffline(sess, err)
	}
	var ps struct {
		Current  string
		Profiles []profileEntry
	}
	if err := c.call(&ps, "ProfileService.Profiles"); err != nil {
		return showOffline(sess, err)
	}
	var items []listItem
	cursor := 0
	for i, p := range ps.Profiles {
		if (action == "update" || action == "edit") && p.URL == "" {
			continue
		}
		it := listItem{label: p.Name, desc: p.URL, index: i}
		if p.ID == ps.Current {
			it.badge = "● 使用中"
			it.badgeColor = cOK
			cursor = len(items)
		}
		items = append(items, it)
	}
	if len(items) == 0 {
		msg := "暂无配置"
		if action == "update" || action == "edit" {
			msg = "暂无远程订阅"
		}
		return showContent(sess, "", dim.Render(msg), false)
	}
	sub := map[string]string{
		"use":    "选择要使用的配置",
		"update": "选择要更新的订阅",
		"edit":   "选择要修改地址的订阅",
		"remove": "选择要删除的配置",
	}[action]
	return showList(sess, &listView{
		subtitle: sub,
		items:    items,
		cursor:   cursor,
		onBack:   func() tea.Cmd { return loadProfiles(sess) },
		onSelect: func(it listItem) tea.Cmd {
			p := ps.Profiles[it.index]
			switch action {
			case "edit":
				link := p.URL
				return showForm(sess, "修改订阅地址 · "+p.Name, func() tea.Cmd {
					return captureCmd(sess, "修改订阅地址", "profile", "edit", p.ID, link)
				}, huh.NewInput().Title(p.Name+" 的订阅地址").Value(&link).Validate(func(s string) error {
					if !strings.HasPrefix(s, "http://") && !strings.HasPrefix(s, "https://") {
						return errors.New("以 http:// 或 https:// 开头")
					}
					return nil
				}))
			case "remove":
				sure := false
				return showForm(sess, "删除配置", func() tea.Cmd {
					if !sure {
						return loadProfiles(sess)
					}
					return captureCmd(sess, "删除配置", "profile", "remove", p.ID)
				}, huh.NewConfirm().Title("确定删除 "+p.Name+"？").Description("配置文件一并删除，无法恢复").Affirmative("删除").Negative("取消").Value(&sure))
			default:
				return captureCmd(sess, sub, "profile", action, p.ID)
			}
		},
	})
}

func loadVPN(sess uint64) tea.Cmd {
	c, err := client0()
	if err != nil {
		return showOffline(sess, err)
	}
	vpns, err := listVPNs(c)
	if err != nil {
		return showOffline(sess, err)
	}
	var rows [][]string
	for _, v := range vpns {
		rows = append(rows, []string{
			fmt.Sprint(v.Proxy["name"]),
			fmt.Sprint(v.Proxy["type"]),
			cmp.Or(vpnLabel[v.State], v.State, "—"),
		})
	}
	header := dim.Render("暂无 VPN")
	if len(rows) > 0 {
		header = renderTable(nil, rows, func(col int, val string) string {
			switch col {
			case 0:
				return fg(cText).Render(val)
			case 2:
				return styleValue(val)
			default:
				return dim.Render(val)
			}
		})
	}
	items := []listItem{
		{label: "登录 VPN", value: "login"},
		{label: "断开 VPN", value: "logout"},
	}
	return showList(sess, &listView{
		header: header,
		items:  items,
		onSelect: func(it listItem) tea.Cmd {
			return pickVPNList(sess, it.value)
		},
	})
}

func pickVPNList(sess uint64, action string) tea.Cmd {
	c, err := client0()
	if err != nil {
		return showOffline(sess, err)
	}
	vpns, err := listVPNs(c)
	if err != nil {
		return showOffline(sess, err)
	}
	var items []listItem
	for i, v := range vpns {
		if action == "login" && v.NeedsLogin || action == "logout" && v.connected() {
			items = append(items, listItem{
				label: fmt.Sprint(v.Proxy["name"]),
				desc:  fmt.Sprint(v.Proxy["type"]),
				index: i,
			})
		}
	}
	if len(items) == 0 {
		msg := map[string]string{"login": "没有待登录的 VPN", "logout": "没有已连接的 VPN"}[action]
		return showContent(sess, "", dim.Render(msg), false)
	}
	sub := map[string]string{"login": "选择要登录的 VPN", "logout": "选择要断开的 VPN"}[action]
	return showList(sess, &listView{
		subtitle: sub,
		items:    items,
		onBack:   func() tea.Cmd { return loadVPN(sess) },
		onSelect: func(it listItem) tea.Cmd {
			v := vpns[it.index]
			name := fmt.Sprint(v.Proxy["name"])
			if action == "logout" {
				return captureCmd(sess, "断开 VPN", "vpn", "logout", name)
			}
			signInWith := func(user, pass, totp string) tea.Cmd {
				return captureFn(sess, "登录 VPN · "+name, func(out io.Writer) error { return signIn(c, name, user, pass, totp, out) })
			}
			typ := v.Proxy["type"]
			if typ != "easyconnect" && typ != "ruijie" {
				return signInWith("", "", "")
			}
			user, pass, totp := "", "", ""
			fields := []huh.Field{
				huh.NewInput().Title("用户名").Value(&user),
				huh.NewInput().Title("密码").EchoMode(huh.EchoModePassword).Value(&pass),
			}
			if typ == "easyconnect" {
				fields = append(fields, huh.NewInput().Title("TOTP 密钥").Description("没有则留空").EchoMode(huh.EchoModePassword).Value(&totp))
			}
			return showForm(sess, "登录 VPN · "+name, func() tea.Cmd { return signInWith(user, pass, totp) }, fields...)
		},
	})
}

func loadTUN(sess uint64) tea.Cmd {
	c, err := client0()
	if err != nil {
		return showOffline(sess, err)
	}
	// Single connectivity check succeeded; fetch all 3 TUN fields cleanly.
	var enh, partBuf, usr bytes.Buffer
	if err := run(c, "enhanced", nil, false, "", &enh); err != nil {
		return showOffline(sess, err)
	}
	_ = run(c, "partial", nil, false, "", &partBuf)
	_ = run(c, "tun-users", nil, false, "", &usr)

	rows := [][2]string{
		{"TUN 模式", strings.TrimSpace(enh.String())},
	}
	for _, l := range strings.Split(strings.TrimSpace(partBuf.String()), "\n") {
		if idx := strings.Index(l, "  "); idx > 0 {
			rows = append(rows, [2]string{strings.TrimSpace(l[:idx]), strings.TrimSpace(l[idx:])})
		}
	}
	rows = append(rows, [2]string{"走 TUN 的用户", strings.TrimSpace(usr.String())})

	header := renderKVRows(rows, false)
	items := []listItem{
		{label: "接管全部流量", value: "enhanced on"},
		{label: "关闭全部接管", value: "enhanced off"},
		{label: "只接管选中的程序", value: "partial on"},
		{label: "关闭部分接管", value: "partial off"},
		{label: "添加程序", value: "add"},
		{label: "移除程序", value: "remove"},
		{label: "添加走 TUN 的用户（仅 Linux）", value: "add-user"},
		{label: "移除走 TUN 的用户", value: "remove-user"},
	}
	return showList(sess, &listView{
		header: header,
		items:  items,
		onSelect: func(it listItem) tea.Cmd {
			switch it.value {
			case "add":
				name := ""
				return showForm(sess, "添加程序", func() tea.Cmd {
					return captureCmd(sess, "添加程序", "partial", "add", name)
				}, huh.NewInput().Title("程序名").Placeholder("如 python、git、uv").Value(&name))
			case "remove":
				return removeProgramList(sess)
			case "add-user", "remove-user":
				name := ""
				verb, _, _ := strings.Cut(it.value, "-")
				return showForm(sess, it.label, func() tea.Cmd {
					return captureCmd(sess, it.label, "tun-users", verb, name)
				}, huh.NewInput().Title("用户名或 UID").Value(&name))
			default:
				return captureCmd(sess, it.label, strings.Fields(it.value)...)
			}
		},
	})
}

func removeProgramList(sess uint64) tea.Cmd {
	c, err := client0()
	if err != nil {
		return showOffline(sess, err)
	}
	apps, err := c.programs()
	if err != nil {
		return showOffline(sess, err)
	}
	if len(apps) == 0 {
		return showContent(sess, "", dim.Render("没有已添加的程序"), false)
	}
	var items []listItem
	for _, a := range apps {
		items = append(items, listItem{label: a, value: a})
	}
	return showList(sess, &listView{
		subtitle: "选择要移除的程序",
		items:    items,
		onBack:   func() tea.Cmd { return loadTUN(sess) },
		onSelect: func(it listItem) tea.Cmd {
			return captureCmd(sess, "移除程序", "partial", "remove", it.value)
		},
	})
}

func loadTunnels(sess uint64) tea.Cmd {
	c, err := client0()
	if err != nil {
		return showOffline(sess, err)
	}
	var tunnels []struct{ Name, State string }
	if err := c.call(&tunnels, "CoreService.ReverseTunnels"); err != nil {
		return showOffline(sess, err)
	}
	if len(tunnels) == 0 {
		return showContent(sess, "", dim.Render("暂无反向隧道"), false)
	}
	var items []listItem
	for i, t := range tunnels {
		st := cmp.Or(stateLabel[t.State], t.State)
		bc, dot := cWarn, "○ "
		if t.State == "running" {
			bc, dot = cOK, "● "
		}
		items = append(items, listItem{
			label:      t.Name,
			badge:      dot + st,
			badgeColor: bc,
			index:      i,
		})
	}
	return showList(sess, &listView{
		items: items,
		onSelect: func(it listItem) tea.Cmd {
			t := tunnels[it.index]
			action := "stop"
			if t.State == "stopped" {
				action = "start"
			}
			return captureCmd(sess, "反向隧道 · "+t.Name, "tunnel", action, t.Name)
		},
	})
}

func serviceList(sess uint64) *listView {
	items := []listItem{
		{label: "重启服务", value: "restart"},
		{label: "启动服务", value: "start"},
		{label: "停止服务", value: "stop"},
		{label: "查看日志", value: "logs"},
		{label: "更新 Connaio", value: "self-update"},
	}
	return &listView{
		items: items,
		onSelect: func(it listItem) tea.Cmd {
			switch it.value {
			case "logs":
				return runTerm(sess, "查看日志", logs)
			case "self-update":
				return tea.Exec(termRun(func() error { return Main([]string{"update"}, os.Stdout) }), func(err error) tea.Msg {
					if err != nil {
						return doneMsg{sess, "更新 Connaio", err}
					}
					return updatedMsg{}
				})
			default:
				return runTerm(sess, it.label, func() error { return service(it.value) })
			}
		},
	}
}

// --- View rendering (gh-dash / mihomo-tui layout) ---

func (m model) View() string {
	if m.w == 0 {
		return ""
	}
	padL := strings.Repeat(" ", m.outerPadX())
	var out []string
	if m.topPad() > 0 {
		out = append(out, strings.Repeat(" ", m.w))
	}
	out = append(out, padRight(padL+m.headerView(), m.w))
	if m.tabGap() > 0 {
		out = append(out, strings.Repeat(" ", m.w))
	}
	out = append(out, padRight(padL+m.tabsView(), m.w))
	for _, line := range strings.Split(m.cardView(), "\n") {
		out = append(out, padRight(padL+line, m.w))
	}
	if m.botPad() > 0 {
		out = append(out, strings.Repeat(" ", m.w))
	}
	for len(out) < m.h {
		out = append(out, strings.Repeat(" ", m.w))
	}
	return strings.Join(out[:m.h], "\n")
}

// headerView renders Brand on the left and status indicators on the right, inset 1 col inside the card edges.
func (m model) headerView() string {
	iw := max(m.frameW()-2, 8)
	left := fg(cTitle).Bold(true).Render("◆") + " " + fg(cText).Bold(true).Render("Connaio")

	dot := "●"
	if m.head.mode == "未连接" || m.head.mode == "无权限" || m.head.mode == "读取中" || m.head.mode == "内核未运行" {
		dot = "○"
	}
	var segs []string
	segs = append(segs, fg(m.head.color).Bold(true).Render(dot+" "+m.head.mode))
	for _, p := range m.head.parts {
		segs = append(segs, dim.Render(p.k+" ")+fg(cmp.Or(p.c, cText)).Render(p.v))
	}
	right := strings.Join(segs, "   ")

	lw := lipgloss.Width(left)
	rw := lipgloss.Width(right)
	var line string
	switch {
	case lw+2+rw <= iw:
		line = left + strings.Repeat(" ", iw-lw-rw) + right
	case lw+2 < iw:
		line = left + "  " + trim(right, iw-lw-2)
	default:
		line = trim(left, iw)
	}
	return " " + line + " "
}

// tabsView renders horizontal navigation tabs flush with the card width; windows cleanly if narrow.
func (m model) tabsView() string {
	fw := m.frameW()
	activeSt := lipgloss.NewStyle().Bold(true).Foreground(cAccent).Background(cSel).Padding(0, 1)
	idleSt := lipgloss.NewStyle().Foreground(cMuted).Padding(0, 1)

	rendered := make([]string, len(tabs))
	widths := make([]int, len(tabs))
	total := 0
	for i, t := range tabs {
		if i == m.tab {
			rendered[i] = activeSt.Render(t.label)
		} else {
			rendered[i] = idleSt.Render(t.label)
		}
		widths[i] = lipgloss.Width(rendered[i])
		total += widths[i]
		if i > 0 {
			total++
		}
	}
	if total <= fw {
		return strings.Join(rendered, " ")
	}
	// Narrow terminal: window tabs around active m.tab with ‹ / › markers.
	lo, hi := m.tab, m.tab
	used := widths[m.tab]
	avail := max(fw-4, widths[m.tab])
	for {
		expanded := false
		if hi+1 < len(tabs) && used+1+widths[hi+1] <= avail {
			hi++
			used += 1 + widths[hi]
			expanded = true
		}
		if lo-1 >= 0 && used+1+widths[lo-1] <= avail {
			lo--
			used += 1 + widths[lo]
			expanded = true
		}
		if !expanded {
			break
		}
	}
	var parts []string
	if lo > 0 {
		parts = append(parts, dim.Render("‹"))
	}
	parts = append(parts, rendered[lo:hi+1]...)
	if hi < len(tabs)-1 {
		parts = append(parts, dim.Render("›"))
	}
	return trim(strings.Join(parts, " "), fw)
}

// cardView renders the main rounded workspace card using Lip Gloss native RoundedBorder.
func (m model) cardView() string {
	bw, iw, ih, g := m.cardBodyW(), m.innerW(), m.innerH(), m.gutter()
	borderColor := cBorder
	if m.form != nil {
		borderColor = cAccent
	}

	var body string
	switch {
	case m.form != nil:
		var lines []string
		if m.subTit != "" && ih > 3 {
			lines = append(lines, renderSubHeader(m.subTit, "Esc 取消", iw), "")
		}
		lines = append(lines, strings.Split(m.form.View(), "\n")...)
		body = indentLines(lines, g, bw, ih)
	case m.list != nil:
		body = m.list.render(bw, iw, ih, g)
	default:
		var lines []string
		if m.subTit != "" && ih > 3 {
			lines = append(lines, renderSubHeader(m.subTit, "Esc 返回", iw), "")
		}
		wrapped := lipgloss.NewStyle().Width(iw).Render(m.vp.View())
		lines = append(lines, strings.Split(wrapped, "\n")...)
		body = indentLines(lines, g, bw, ih)
	}

	st := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(borderColor).
		Padding(m.cardPadY(), m.cardPadX()).
		Width(m.frameW() - 2).
		Height(m.cardOuterH() - 2)
	return st.Render(body)
}

func indentLines(lines []string, gutter, bw, h int) string {
	pad := strings.Repeat(" ", gutter)
	out := make([]string, 0, h)
	for i := 0; i < len(lines) && len(out) < h; i++ {
		if lines[i] == "" {
			out = append(out, strings.Repeat(" ", bw))
		} else {
			out = append(out, padRight(pad+lines[i], bw))
		}
	}
	for len(out) < h {
		out = append(out, strings.Repeat(" ", bw))
	}
	return strings.Join(out, "\n")
}

func renderSubHeader(leftText, hint string, w int) string {
	l := fg(cText).Bold(true).Render(leftText)
	r := dim.Render(hint)
	lw, rw := lipgloss.Width(l), lipgloss.Width(r)
	if lw+2+rw <= w {
		return l + strings.Repeat(" ", w-lw-rw) + r
	}
	return trim(l, w)
}

// render draws a strictly column-aligned list inside bw×h, with ▎ placed in the left gutter so
// header text, divider, selected rows, and unselected rows all start on the exact same column.
func (l *listView) render(bw, iw, h, gutter int) string {
	pad := strings.Repeat(" ", gutter)
	var top []string
	if l.header != "" {
		for _, hl := range strings.Split(l.header, "\n") {
			top = append(top, padRight(pad+hl, bw))
		}
		top = append(top, "", padRight(pad+fg(cBorder).Render(strings.Repeat("─", iw)), bw), "")
	}
	if l.subtitle != "" {
		hint := ""
		if l.onBack != nil {
			hint = "Esc 返回"
		}
		top = append(top, padRight(pad+renderSubHeader(l.subtitle, hint, iw), bw), "")
	}

	avail := max(h-len(top), 1)
	step := 1
	if avail >= 10 && len(l.items) > 1 {
		step = 2
	}
	visible := avail
	if step == 2 {
		visible = (avail + 1) / 2
	}
	if len(l.items) > visible {
		if l.cursor < l.offset {
			l.offset = l.cursor
		}
		if l.cursor >= l.offset+visible {
			l.offset = l.cursor - visible + 1
		}
	} else {
		l.offset = 0
	}

	// Calculate unified label column width across all items.
	maxLabel := 0
	for _, it := range l.items {
		maxLabel = max(maxLabel, ansi.StringWidth(it.label))
	}
	labelCol := min(maxLabel+3, max(iw/2, 12))

	lines := append([]string{}, top...)
	end := min(l.offset+visible, len(l.items))
	for i := l.offset; i < end && len(lines) < h; i++ {
		if step == 2 && i > l.offset {
			lines = append(lines, "")
			if len(lines) >= h {
				break
			}
		}
		lines = append(lines, renderListRow(l.items[i], i == l.cursor, labelCol, iw, bw, gutter))
	}
	return fitLines(lines, bw, h)
}

func renderListRow(it listItem, selected bool, labelCol, iw, bw, gutter int) string {
	badgeW := ansi.StringWidth(it.badge)
	labelW := ansi.StringWidth(it.label)

	rightBudget := 0
	if badgeW > 0 {
		rightBudget = badgeW + 2
	}
	descBudget := max(iw-labelCol-rightBudget, 0)
	desc := it.desc
	if descBudget == 0 {
		desc = ""
	} else if ansi.StringWidth(desc) > descBudget {
		desc = ansi.Truncate(desc, descBudget, "…")
	}

	label := it.label
	if labelW > labelCol-1 {
		label = ansi.Truncate(label, max(labelCol-1, 1), "…")
		labelW = ansi.StringWidth(label)
	}
	padAfterLabel := max(labelCol-labelW, 1)
	used := labelW + padAfterLabel + ansi.StringWidth(desc)
	padBeforeBadge := max(iw-used-badgeW, 0)

	if selected {
		bgSt := lipgloss.NewStyle().Background(cSel)
		pSt := bgSt.Foreground(cAccent).Bold(true)
		lSt := bgSt.Foreground(cAccent).Bold(true)
		dSt := bgSt.Foreground(cText)
		if strings.HasPrefix(desc, "● ") {
			dSt = bgSt.Foreground(cOK).Bold(true)
		}
		bSt := bgSt.Foreground(cmp.Or(it.badgeColor, cAccent)).Bold(true)
		prefix := ""
		if gutter >= 2 {
			prefix = pSt.Render("▎ ")
		}
		row := prefix +
			lSt.Render(label) +
			bgSt.Render(strings.Repeat(" ", padAfterLabel)) +
			dSt.Render(desc) +
			bgSt.Render(strings.Repeat(" ", padBeforeBadge)) +
			bSt.Render(it.badge)
		if rem := bw - lipgloss.Width(row); rem > 0 {
			row += bgSt.Render(strings.Repeat(" ", rem))
		}
		return trim(row, bw)
	}

	dSt := dim
	if strings.HasPrefix(desc, "● ") {
		dSt = fg(cOK)
	}
	bSt := fg(cmp.Or(it.badgeColor, cMuted))
	row := strings.Repeat(" ", gutter) +
		fg(cText).Render(label) +
		strings.Repeat(" ", padAfterLabel) +
		dSt.Render(desc) +
		strings.Repeat(" ", padBeforeBadge) +
		bSt.Render(it.badge)
	return padRight(row, bw)
}

func fitLines(lines []string, w, h int) string {
	out := make([]string, 0, h)
	for i := 0; i < len(lines) && len(out) < h; i++ {
		out = append(out, padRight(lines[i], w))
	}
	for len(out) < h {
		out = append(out, strings.Repeat(" ", w))
	}
	return strings.Join(out, "\n")
}

// --- Formatting helpers ---

func renderOffline(err error) string {
	return fg(cWarn).Render("○ " + strings.TrimSpace(err.Error()))
}

func renderKVRows(rows [][2]string, spaced bool) string {
	maxK := 0
	for _, r := range rows {
		maxK = max(maxK, ansi.StringWidth(r[0]))
	}
	var lines []string
	for _, r := range rows {
		pad := strings.Repeat(" ", maxK-ansi.StringWidth(r[0])+4)
		lines = append(lines, dim.Render(r[0])+pad+styleValue(r[1]))
	}
	if spaced {
		return strings.Join(lines, "\n\n")
	}
	return strings.Join(lines, "\n")
}

func renderHelp(w int) string {
	keys := [][2]string{
		{"Tab / ← →", "切换标签（1–9、0 或字母键直达）"},
		{"↑ ↓ / j k", "移动选项或滚动"},
		{"Enter / Esc", "确认刷新 / 返回取消"},
		{"q", "退出"},
	}
	cmds := [][2]string{
		{"status / mode", "查看运行状态或切换出站模式"},
		{"groups / select / test", "策略组、切换节点与延迟测试"},
		{"profiles / resources", "配置订阅与规则集、GeoIP 更新"},
		{"vpns / vpn", "查看、登录或断开 VPN"},
		{"enhanced / partial", "TUN 全量、部分程序与用户（tun-users）"},
		{"tunnels / connections", "反向隧道启停与当前连接"},
		{"run / enable / update", "代理运行、终端变量与版本更新（完整参数见 help）"},
	}
	col := 0
	for _, r := range append(append([][2]string{}, keys...), cmds...) {
		col = max(col, ansi.StringWidth(r[0]))
	}
	format := func(rows [][2]string) string {
		var lines []string
		for _, r := range rows {
			pad := strings.Repeat(" ", col-ansi.StringWidth(r[0])+4)
			lines = append(lines, fg(cAccent).Render(r[0])+pad+fg(cText).Render(r[1]))
		}
		return strings.Join(lines, "\n\n")
	}
	div := fg(cBorder).Render(strings.Repeat("─", max(w, 8)))
	return fg(cText).Bold(true).Render("快捷键") + "\n\n" +
		format(keys) + "\n\n" +
		div + "\n\n" +
		fg(cText).Bold(true).Render("命令行") + "  " + dim.Render("connaio <命令>") + "\n\n" +
		format(cmds)
}

func styleStatus(text string) string {
	if text == "" {
		return ""
	}
	blocks := strings.Split(text, "\n\n")
	var out []string
	for idx, blk := range blocks {
		var rows [][2]string
		var raw []string
		for _, l := range strings.Split(blk, "\n") {
			if i := strings.Index(l, "  "); i > 0 && !strings.HasPrefix(l, " ") {
				rows = append(rows, [2]string{strings.TrimSpace(l[:i]), strings.TrimSpace(l[i:])})
			} else if strings.TrimSpace(l) != "" {
				raw = append(raw, l)
			}
		}
		if len(rows) > 0 && len(raw) == 0 {
			if idx == 0 {
				out = append(out, fg(cText).Bold(true).Render("运行概览")+"\n\n"+renderKVRows(rows, true))
			} else {
				out = append(out, fg(cText).Bold(true).Render("反向隧道")+"\n\n"+renderKVRows(rows, true))
			}
		} else {
			out = append(out, styleOutput(blk))
		}
	}
	return strings.Join(out, "\n\n")
}

func errLine(err error) string {
	msg := strings.TrimSpace(err.Error())
	head, detail, hasDetail := strings.Cut(msg, "\n")
	if !hasDetail {
		if h, d, ok := strings.Cut(head, "："); ok && strings.TrimSpace(d) != "" {
			head, detail, hasDetail = h, d, true
		}
	}
	out := fg(cErr).Bold(true).Render("✗ ") + fg(cErr).Render(head)
	if hasDetail {
		detail = strings.TrimSpace(detail)
		out += "\n" + dim.Render("  "+strings.ReplaceAll(detail, "\n", "\n  "))
	}
	return out
}

func renderTable(headers []string, rows [][]string, styleCell func(col int, val string) string) string {
	cols := len(headers)
	for _, r := range rows {
		cols = max(cols, len(r))
	}
	widths := make([]int, cols)
	for i, h := range headers {
		widths[i] = max(widths[i], ansi.StringWidth(h))
	}
	for _, r := range rows {
		for i, c := range r {
			widths[i] = max(widths[i], ansi.StringWidth(c))
		}
	}
	var lines []string
	if len(headers) > 0 {
		var b strings.Builder
		for i, h := range headers {
			b.WriteString(dim.Bold(true).Render(h))
			if i < len(headers)-1 {
				b.WriteString(strings.Repeat(" ", widths[i]-ansi.StringWidth(h)+3))
			}
		}
		lines = append(lines, b.String(), "")
	}
	for _, r := range rows {
		var b strings.Builder
		for i, c := range r {
			b.WriteString(styleCell(i, c))
			if i < len(r)-1 {
				b.WriteString(strings.Repeat(" ", widths[i]-ansi.StringWidth(c)+3))
			}
		}
		lines = append(lines, b.String())
	}
	return strings.Join(lines, "\n")
}

func styleOutput(text string) string {
	if text == "" {
		return ""
	}
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		if strings.Contains(l, "\x1b[") || strings.TrimSpace(l) == "" {
			continue
		}
		if strings.HasPrefix(l, "* ") {
			lines[i] = fg(cOK).Bold(true).Render("● ") + fg(cText).Bold(true).Render(l[2:])
			continue
		}
		lines[i] = fg(cText).Render(l)
	}
	return strings.Join(lines, "\n")
}

func styleValue(v string) string {
	switch {
	case strings.HasPrefix(v, "运行中"), strings.HasPrefix(v, "开启"), strings.HasPrefix(v, "已连接"), v == "直连":
		return fg(cOK).Render("● " + v)
	case v == "规则":
		return fg(cAccent).Bold(true).Render("● " + v)
	case v == "全局":
		return fg(cTitle).Bold(true).Render("● " + v)
	case strings.HasPrefix(v, "关闭"), strings.HasPrefix(v, "未运行"), strings.HasPrefix(v, "离线"), strings.HasPrefix(v, "已停止"), strings.HasPrefix(v, "待登录"), strings.HasPrefix(v, "未连接"):
		return fg(cWarn).Render("○ " + v)
	default:
		return fg(cText).Render(v)
	}
}

func unruled(out string) string {
	var lines []string
	for _, l := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		if strings.Trim(l, "─") == "" && l != "" {
			l = ""
		}
		if l == "" && (len(lines) == 0 || lines[len(lines)-1] == "") {
			continue
		}
		lines = append(lines, l)
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

func trim(s string, w int) string { return lipgloss.NewStyle().MaxWidth(w).Render(s) }

func padRight(s string, w int) string {
	s = trim(s, w)
	if d := w - lipgloss.Width(s); d > 0 {
		return s + strings.Repeat(" ", d)
	}
	return s
}

// --- Client & System service helpers ---

func client0() (*client, error) {
	c, err := connect(defaultAddr(), os.Getenv("CONNAIO_TOKEN"), "")
	if err == nil {
		c.http.Timeout = 10 * time.Second
	}
	return c, err
}

func summary() head {
	h := head{mode: "未连接", color: cWarn}
	if systemd() {
		active, _ := exec.Command("systemctl", systemctl("is-active", "connaio")...).Output()
		state := map[string]part{"active": {"服务", "运行中", cOK}, "inactive": {"服务", "未运行", cWarn}, "failed": {"服务", "出错", cErr}}
		svc, ok := state[strings.TrimSpace(string(active))]
		if !ok {
			svc = part{"服务", "未安装", cWarn}
		}
		h.parts = append(h.parts, svc)
	} else if _, err := os.Stat(initScript); err == nil {
		svc := part{"服务", "运行中", cOK}
		if exec.Command(initScript, "status").Run() != nil {
			svc = part{"服务", "未运行", cWarn}
		}
		h.parts = append(h.parts, svc)
	}
	c, err := client0()
	if err != nil {
		if strings.Contains(err.Error(), "无权限") {
			h.mode = "无权限"
		}
		return h
	}
	var st struct {
		Running bool
		Version string
	}
	if err := c.call(&st, "CoreService.Status"); err != nil {
		return h
	}
	if !st.Running {
		h.mode, h.color = "内核未运行", cErr
		return h
	}
	h.parts = append(h.parts, part{"内核", st.Version, ""})
	var mode string
	if c.call(&mode, "CoreService.Mode") == nil {
		h.mode, h.color = cmp.Or(modeLabel[mode], mode), cmp.Or(modeColor[mode], cAccent)
	}
	var ps struct {
		Current  string
		Profiles []struct{ ID, Name string }
	}
	if c.call(&ps, "ProfileService.Profiles") == nil {
		for _, p := range ps.Profiles {
			if p.ID == ps.Current {
				h.parts = append(h.parts, part{"配置", p.Name, ""})
			}
		}
	}
	return h
}

type termRun func() error

func (f termRun) Run() error {
	err := f()
	if err != nil {
		fmt.Println(errLine(err))
	}
	fmt.Print(dim.Render("\n↩ 按回车返回菜单 "))
	_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
	return err
}
func (termRun) SetStdin(io.Reader)  {}
func (termRun) SetStdout(io.Writer) {}
func (termRun) SetStderr(io.Writer) {}

func runTerm(sess uint64, title string, fn func() error) tea.Cmd {
	return tea.Exec(termRun(fn), func(err error) tea.Msg { return doneMsg{sess, title, err} })
}

const (
	initScript = "/etc/init.d/connaio"
	initLog    = "/var/log/connaio.log"
)

func systemd() bool {
	if home, err := os.UserHomeDir(); err == nil && own() {
		_, err = os.Stat(filepath.Join(home, ".config/systemd/user/connaio.service"))
		return err == nil
	}
	_, err := os.Stat("/run/systemd/system")
	return err == nil
}

func service(action string) error {
	switch {
	case own() && !systemd():
		return errors.New("没有 systemd 用户服务：请再次运行安装命令启动 Connaio")
	case !systemd():
		return system(initScript, action)
	}
	return system("systemctl", systemctl(action, "connaio")...)
}

func logs() error {
	switch {
	case own() && systemd():
		return system("journalctl", "--user-unit", "connaio", "-n", "50", "--no-pager")
	case own():
		base := filepath.Dir(filepath.Dir(exe()))
		p := filepath.Join(base, "connaio-server", "connaio.log")
		if _, err := os.Stat(p); err != nil {
			if leg := filepath.Join(base, "connaio-web", "connaio.log"); func() bool { _, e := os.Stat(leg); return e == nil }() {
				p = leg
			}
		}
		return system("tail", "-n", "50", p)
	case !systemd():
		return system("tail", "-n", "50", initLog)
	}
	return system("journalctl", "-u", "connaio", "-n", "50", "--no-pager")
}

func exe() string {
	p, _ := os.Executable()
	return p
}

func own() bool {
	home, err := os.UserHomeDir()
	return err == nil && os.Geteuid() != 0 && strings.HasPrefix(exe(), filepath.Join(home, ".local/share/connaio")+"/")
}

func systemctl(args ...string) []string {
	if own() {
		return append([]string{"--user"}, args...)
	}
	return args
}

func system(name string, args ...string) error {
	if os.Geteuid() != 0 && !own() {
		name, args = "sudo", append([]string{"-E", name}, args...)
	}
	c := exec.Command(name, args...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	return c.Run()
}
