package panels

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/kocierik/lazyansible/internal/core"
)

// RunRequestMsg is sent when the user presses Enter on a playbook.
type RunRequestMsg struct {
	Playbook *core.Playbook
	Limit    string
	Check    bool
	Diff     bool
	Tags     string
}

// PlaybooksPanel lists discovered playbooks and tracks run options.
type PlaybooksPanel struct {
	playbooks []*core.Playbook
	cursor    int
	focused   bool
	width     int
	height    int

	checkMode    bool
	diffMode     bool
	activeTags   string // set via tags overlay
	limit        string // set from inventory panel
	extraVarsRaw string // set via extra-vars overlay

	filter lineFilter
	rows   []int // playbook index shown on each content row
}

func NewPlaybooksPanel(playbooks []*core.Playbook, width, height int) *PlaybooksPanel {
	return &PlaybooksPanel{playbooks: playbooks, width: width, height: height}
}

func (p *PlaybooksPanel) SetSize(w, h int)  { p.width = w; p.height = h }
func (p *PlaybooksPanel) SetFocused(f bool) { p.focused = f }

// SetPlaybooks replaces the list, keeping the selection where possible.
func (p *PlaybooksPanel) SetPlaybooks(pbs []*core.Playbook) {
	old := p.SelectedPlaybook()
	p.playbooks = pbs
	p.cursor = 0
	if old != nil {
		p.SelectByName(old.Name)
	}
}

// visible returns the playbooks that pass the filter; cursor indexes into it.
func (p *PlaybooksPanel) visible() []*core.Playbook {
	if p.filter.query == "" {
		return p.playbooks
	}
	var out []*core.Playbook
	for _, pb := range p.playbooks {
		if p.filter.matches(pb.Name) {
			out = append(out, pb)
		}
	}
	return out
}

// FilterActive reports whether the filter input has the keyboard.
func (p *PlaybooksPanel) FilterActive() bool { return p.filter.active }

// ClearFilter removes the filter and reports whether there was one.
func (p *PlaybooksPanel) ClearFilter() bool {
	had := p.filter.query != ""
	pb := p.SelectedPlaybook()
	p.filter = lineFilter{}
	if had && pb != nil {
		p.SelectByName(pb.Name)
	}
	return had
}

// ClickRow moves the cursor to the playbook on the given content row.
func (p *PlaybooksPanel) ClickRow(row int) {
	if row >= 0 && row < len(p.rows) && p.rows[row] >= 0 {
		p.cursor = p.rows[row]
	}
}

func (p *PlaybooksPanel) SetLimit(limit string)     { p.limit = limit }
func (p *PlaybooksPanel) SetActiveTags(tags string) { p.activeTags = tags }
func (p *PlaybooksPanel) SetExtraVars(raw string)   { p.extraVarsRaw = raw }
func (p *PlaybooksPanel) SetCheckMode(v bool)       { p.checkMode = v }
func (p *PlaybooksPanel) SetDiffMode(v bool)        { p.diffMode = v }
func (p *PlaybooksPanel) CurrentLimit() string      { return p.limit }
func (p *PlaybooksPanel) CheckMode() bool           { return p.checkMode }
func (p *PlaybooksPanel) DiffMode() bool            { return p.diffMode }

// SelectedTags returns the active tags as a slice (split by comma).
func (p *PlaybooksPanel) SelectedTags() []string {
	if p.activeTags == "" {
		return nil
	}
	var tags []string
	for _, t := range strings.Split(p.activeTags, ",") {
		if s := strings.TrimSpace(t); s != "" {
			tags = append(tags, s)
		}
	}
	return tags
}

// SelectByName moves the cursor to the playbook whose name matches and reports
// whether it exists. A filter that hides it is dropped.
func (p *PlaybooksPanel) SelectByName(name string) bool {
	for i, pb := range p.playbooks {
		if pb.Name == name {
			p.filter = lineFilter{}
			p.cursor = i
			return true
		}
	}
	return false
}

func (p *PlaybooksPanel) SelectedPlaybook() *core.Playbook {
	if vis := p.visible(); p.cursor < len(vis) {
		return vis[p.cursor]
	}
	return nil
}

func (p *PlaybooksPanel) Update(msg tea.Msg) tea.Cmd {
	if !p.focused {
		return nil
	}
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return nil
	}
	if p.filter.active {
		p.filter.update(key)
		p.cursor = 0
		return nil
	}
	switch key.String() {
	case "/":
		p.filter.active = true
	case "j", "down":
		if p.cursor < len(p.visible())-1 {
			p.cursor++
		}
	case "k", "up":
		if p.cursor > 0 {
			p.cursor--
		}
	case "g", "home":
		p.cursor = 0
	case "G", "end":
		p.cursor = max(0, len(p.visible())-1)
	case "c":
		p.checkMode = !p.checkMode
	case "d":
		p.diffMode = !p.diffMode
	case "enter", "r":
		if pb := p.SelectedPlaybook(); pb != nil {
			return func() tea.Msg {
				return RunRequestMsg{
					Playbook: pb,
					Limit:    p.limit,
					Check:    p.checkMode,
					Diff:     p.diffMode,
					Tags:     p.activeTags,
				}
			}
		}
	}
	return nil
}

func (p *PlaybooksPanel) View() string {
	if len(p.playbooks) == 0 {
		return mutedText("No playbooks found.\nPlace *.yml files in your project directory.")
	}

	var lines []string
	p.rows = nil
	add := func(line string, index int) {
		lines = append(lines, line)
		p.rows = append(p.rows, index)
	}

	// ── Active option badges ───────────────────────────────────────────────
	var badges []string
	if p.checkMode {
		badges = append(badges, flagStyle.Render("✓check"))
	}
	if p.diffMode {
		badges = append(badges, flagStyle.Render("±diff"))
	}
	if p.limit != "" {
		badges = append(badges, limitStyle.Render("⊢ "+truncate(p.limit, 14)))
	}
	if p.activeTags != "" {
		badges = append(badges, tagsStyle.Render("# "+truncate(p.activeTags, 14)))
	}
	if p.extraVarsRaw != "" {
		badges = append(badges, extraVarsStyle.Render("-e "+truncate(p.extraVarsRaw, 12)))
	}
	if len(badges) > 0 {
		add(lipgloss.NewStyle().MaxWidth(p.width).Render(strings.Join(badges, " ")), -1)
	}
	if p.filter.shown() {
		add(p.filter.view(p.width), -1)
	}

	// ── Playbook list: one row each, plus two detail rows for the selection ─
	vis := p.visible()
	start, end := window(p.cursor, len(vis), p.height-len(lines)-2)
	for i := start; i < end; i++ {
		pb := vis[i]
		hosts := make([]string, 0, len(pb.Hosts))
		for _, h := range pb.Hosts {
			hosts = append(hosts, cleanHost(h))
		}
		hostsStr := strings.Join(hosts, ", ")

		if i != p.cursor {
			name := truncate(pb.Name, p.width-2)
			hint := ""
			if room := p.width - 2 - len([]rune(name)) - 4; hostsStr != "" && room >= 3 {
				hint = pbPathStyle.Render("  [" + truncate(hostsStr, room) + "]")
			}
			add(hostStyle.Render("  "+name)+hint, i)
			continue
		}

		// The selection stays visible without focus: it is what a run would use.
		style := pbSelectedStyle
		if !p.focused {
			style = style.UnsetBackground()
		}
		add(style.Render("▶ "+truncate(pb.Name, p.width-2)), i)
		if hostsStr == "" {
			hostsStr = "(not set)"
		}
		add(pbHostsStyle.Render(truncate("  hosts: "+hostsStr, p.width)), i)
		if len(pb.Tags) > 0 {
			add(pbTagLineStyle.Render(truncate("  tags: "+strings.Join(pb.Tags, ", "), p.width)), i)
		} else {
			path := []rune(pb.Path)
			if keep := p.width - 3; len(path) > keep && keep > 0 {
				path = append([]rune("…"), path[len(path)-keep:]...)
			}
			add(pbPathStyle.Render(truncate("  "+string(path), p.width)), i)
		}
	}
	return strings.Join(lines, "\n")
}

// cleanHost converts a raw Ansible hosts value into a human-friendly label.
// Jinja2 expressions like {{ target | default('all') }} become $target.
func cleanHost(h string) string {
	trimmed := strings.TrimSpace(h)
	if !strings.Contains(trimmed, "{{") {
		return trimmed
	}
	// Extract the variable name from {{ varname | ... }}
	inner := trimmed
	inner = strings.TrimPrefix(inner, "{{")
	inner = strings.TrimSuffix(inner, "}}")
	inner = strings.TrimSpace(inner)
	// Drop any filters (pipe onwards)
	if idx := strings.Index(inner, "|"); idx >= 0 {
		inner = inner[:idx]
	}
	varName := strings.TrimSpace(inner)
	if varName == "" {
		return "(dynamic)"
	}
	return "$" + varName
}

var (
	pbSelectedStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#06B6D4")).
			Bold(true).
			Background(lipgloss.Color("#1F2937"))

	pbTagLineStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#6B7280")).
			Italic(true)

	flagStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#F59E0B")).
			Background(lipgloss.Color("#1F2937")).
			Padding(0, 1)

	limitStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#22C55E")).
			Background(lipgloss.Color("#1F2937")).
			Padding(0, 1)

	tagsStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#06B6D4")).
			Background(lipgloss.Color("#1F2937")).
			Padding(0, 1)

	extraVarsStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#A78BFA")).
			Background(lipgloss.Color("#1F2937")).
			Padding(0, 1)

	pbHostsStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#22C55E")).
			Italic(true)

	pbPathStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#6B7280")).
			Italic(true)
)
