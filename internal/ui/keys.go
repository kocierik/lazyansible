package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/kocierik/lazyansible/internal/core"
)

const anyPanel core.Panel = -1

// binding documents one shortcut. The help screen and the command palette are
// both generated from this table, so they cannot drift apart.
type binding struct {
	section string
	key     string
	desc    string
	panel   core.Panel // panel that must be focused, or anyPanel
	helpKey string     // how help shows it; set only for keys the palette skips
}

var bindings = []binding{
	{"Navigation", "", "command palette", anyPanel, ":"},
	{"Navigation", "", "cycle panels", anyPanel, "tab/shift+tab"},
	{"Navigation", "", "jump to panel", anyPanel, "1 2 3 4"},
	{"Navigation", "", "move / top / bottom", anyPanel, "j k g G"},
	{"Navigation", "", "clear filter, then limit", anyPanel, "esc"},
	{"Navigation", "", "focus, select, scroll", anyPanel, "mouse"},

	{"Inventory", "enter", "set / clear run limit", core.PanelInventory, ""},
	{"Inventory", " ", "fold / add host to limit", core.PanelInventory, ""},
	{"Inventory", "/", "filter hosts and groups", core.PanelInventory, ""},
	{"Inventory", "v", "effective variables", core.PanelInventory, ""},
	{"Inventory", "E", "edit vars in $EDITOR", core.PanelInventory, ""},

	{"Playbooks", "r", "run playbook (or enter)", core.PanelPlaybooks, ""},
	{"Playbooks", "/", "filter playbooks", core.PanelPlaybooks, ""},
	{"Playbooks", " ", "view YAML source", core.PanelPlaybooks, ""},
	{"Playbooks", "E", "edit in $EDITOR", core.PanelPlaybooks, ""},
	{"Playbooks", "c", "toggle --check", core.PanelPlaybooks, ""},
	{"Playbooks", "d", "toggle --diff", core.PanelPlaybooks, ""},
	{"Playbooks", "t", "tags", core.PanelPlaybooks, ""},
	{"Playbooks", "e", "--extra-vars", core.PanelPlaybooks, ""},

	{"Status", "enter", "show only this host's logs", core.PanelStatus, ""},

	{"Logs", "/", "search", core.PanelLogs, ""},
	{"Logs", "", "older / newer match", core.PanelLogs, "n / N"},
	{"Logs", "", "half-page scroll", core.PanelLogs, "ctrl+d/u"},
	{"Logs", "f", "cycle level filter", core.PanelLogs, ""},
	{"Logs", "w", "wrap long lines", core.PanelLogs, ""},
	{"Logs", "T", "timestamps", core.PanelLogs, ""},
	{"Logs", "Z", "fullscreen", anyPanel, ""},
	{"Logs", "ctrl+l", "clear", anyPanel, ""},
	{"Logs", "X", "export run to Markdown", anyPanel, ""},

	{"Run", "S", "stop the current run", anyPanel, ""},
	{"Run", "R", "retry failed hosts", anyPanel, ""},
	{"Run", "!", "ad-hoc command", anyPanel, ""},
	{"Run", "L", "ansible-lint playbook", anyPanel, ""},
	{"Run", "H", "run history", anyPanel, ""},
	{"Run", "F", "run profiles", anyPanel, ""},
	{"Run", "V", "vault password", anyPanel, ""},

	{"Tools", "N", "switch inventory", anyPanel, ""},
	{"Tools", "I", "reload files", anyPanel, ""},
	{"Tools", "O", "role browser", anyPanel, ""},
	{"Tools", "P", "SSH profiles", anyPanel, ""},
	{"Tools", "A", "Ansible Galaxy", anyPanel, ""},
	{"Tools", "?", "help", anyPanel, ""},
	{"Tools", "q", "quit", anyPanel, ""},
}

func (b binding) label() string {
	switch {
	case b.helpKey != "":
		return b.helpKey
	case b.key == " ":
		return "space"
	default:
		return b.key
	}
}

// keyMsg builds the key press that triggers the binding.
func (b binding) keyMsg() tea.KeyMsg {
	switch b.key {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "ctrl+l":
		return tea.KeyMsg{Type: tea.KeyCtrlL}
	case " ":
		return tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
	default:
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(b.key)}
	}
}

// ─── Command palette ──────────────────────────────────────────────────────────

// PaletteRunMsg is sent when the user picks a command.
type PaletteRunMsg struct{ Binding binding }

// PaletteOverlay is the ":" command list: type to filter, enter to run.
type PaletteOverlay struct {
	input  textinput.Model
	cursor int
	width  int
	height int
}

func newPaletteOverlay() *PaletteOverlay {
	ti := textinput.New()
	ti.Prompt = ": "
	ti.Placeholder = "type a command…"
	ti.Focus()
	return &PaletteOverlay{input: ti}
}

func (o *PaletteOverlay) Reset() {
	o.input.SetValue("")
	o.cursor = 0
}

// matches returns the runnable bindings containing every typed word.
func (o *PaletteOverlay) matches() []binding {
	words := strings.Fields(strings.ToLower(o.input.Value()))
	var out []binding
next:
	for _, b := range bindings {
		if b.key == "" {
			continue
		}
		text := strings.ToLower(b.section + " " + b.desc)
		for _, w := range words {
			if !strings.Contains(text, w) {
				continue next
			}
		}
		out = append(out, b)
	}
	return out
}

func (o *PaletteOverlay) Update(msg tea.Msg) tea.Cmd {
	if key, ok := msg.(tea.KeyMsg); ok {
		vis := o.matches()
		switch key.String() {
		case "down", "ctrl+n":
			o.cursor = max(0, min(o.cursor+1, len(vis)-1))
			return nil
		case "up", "ctrl+p":
			o.cursor = max(0, o.cursor-1)
			return nil
		case "enter":
			if o.cursor < len(vis) {
				b := vis[o.cursor]
				return func() tea.Msg { return PaletteRunMsg{Binding: b} }
			}
			return nil
		}
		o.cursor = 0
	}
	var cmd tea.Cmd
	o.input, cmd = o.input.Update(msg)
	return cmd
}

func (o *PaletteOverlay) View() string {
	boxW := min(o.width-4, 64)
	boxH := min(o.height-4, 22)
	rows := []string{overlayTitleStyle.Render("Commands"), o.input.View(), ""}
	vis := o.matches()
	listH := max(1, boxH-7)
	start := max(0, o.cursor-listH+1)
	for i := start; i < min(start+listH, len(vis)); i++ {
		b := vis[i]
		line := fmt.Sprintf("%-10s %-32s %7s", b.section, truncateStr(b.desc, 32), b.label())
		style := overlayItemStyle
		if i == o.cursor {
			style = overlaySelectedStyle
		}
		rows = append(rows, style.Render(truncateStr(line, boxW-4)))
	}
	if len(vis) == 0 {
		rows = append(rows, overlayMutedStyle.Render("No matching command."))
	}
	rows = append(rows, "", overlayHintStyle.Render(truncateStr("[↑/↓] select  [enter] run  [esc] close", boxW-4)))
	return overlayBoxStyle.Width(boxW).Height(boxH).Render(strings.Join(rows, "\n"))
}

// ─── Help ─────────────────────────────────────────────────────────────────────

// helpLines renders the bindings table in as many columns as fit the width.
func helpLines(width int) []string {
	sectionStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#A78BFA")).Bold(true)
	const colW = 44
	cols := max(1, min(3, width/colW))

	var blocks [][]string
	section := ""
	for _, b := range bindings {
		if b.section != section {
			section = b.section
			blocks = append(blocks, []string{sectionStyle.Render(section)})
		}
		last := len(blocks) - 1
		blocks[last] = append(blocks[last],
			overlayActiveInputStyle.Render(fmt.Sprintf(" %-14s", b.label()))+overlayLabelStyle.Render(b.desc))
	}

	// Put each section into the shortest column.
	columns := make([][]string, cols)
	for _, block := range blocks {
		shortest := 0
		for i := range columns {
			if len(columns[i]) < len(columns[shortest]) {
				shortest = i
			}
		}
		columns[shortest] = append(append(columns[shortest], block...), "")
	}
	rendered := make([]string, cols)
	for i, c := range columns {
		rendered[i] = lipgloss.NewStyle().Width(colW).Render(strings.Join(c, "\n"))
	}
	return strings.Split(lipgloss.JoinHorizontal(lipgloss.Top, rendered...), "\n")
}

func (a *App) helpContent() string {
	boxW := min(a.width-2, 140)
	lines := helpLines(boxW - 4)
	visible := max(1, a.height-8)
	a.helpOffset = max(0, min(a.helpOffset, len(lines)-visible))
	end := min(a.helpOffset+visible, len(lines))

	hint := "esc closes"
	if len(lines) > visible {
		hint = fmt.Sprintf("j/k scroll %d-%d of %d, esc closes", a.helpOffset+1, end, len(lines))
	}
	title := overlayTitleStyle.Render("lazyansible "+Version()) + overlayHintStyle.Render("  "+hint)
	return overlayBoxStyle.Width(boxW).Render(title + "\n\n" + strings.Join(lines[a.helpOffset:end], "\n"))
}
