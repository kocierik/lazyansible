package panels

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// lineFilter is the "/" filter of a list panel.
type lineFilter struct {
	active bool // the input has the keyboard
	query  string
}

// update feeds a key to the open input. Enter keeps the query, esc drops it.
func (f *lineFilter) update(key tea.KeyMsg) {
	switch key.String() {
	case "enter":
		f.active = false
	case "esc", "ctrl+c":
		*f = lineFilter{}
	default:
		f.query = editQuery(f.query, key)
	}
}

func (f lineFilter) matches(s string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(f.query))
}

func (f lineFilter) shown() bool { return f.active || f.query != "" }

func (f lineFilter) view(width int) string {
	text := "/" + f.query
	if f.active {
		text += "█"
	}
	return filterStyle.Render(truncate(text, width))
}

// editQuery applies a typing key to a one-line query.
func editQuery(query string, key tea.KeyMsg) string {
	switch {
	case key.Type == tea.KeyRunes || key.Type == tea.KeySpace:
		return query + string(key.Runes)
	case key.String() == "ctrl+u":
		return ""
	case (key.String() == "backspace" || key.String() == "ctrl+h") && query != "":
		r := []rune(query)
		return string(r[:len(r)-1])
	}
	return query
}

// window returns the slice bounds that keep cursor visible in h rows.
func window(cursor, total, h int) (start, end int) {
	if h < 1 {
		h = 1
	}
	if cursor >= h {
		start = cursor - h + 1
	}
	return start, min(start+h, total)
}

// truncate shortens s to max runes. Any max is safe.
func truncate(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	if max < 1 {
		return ""
	}
	return string(r[:max-1]) + "…"
}

var filterStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#A78BFA")).Bold(true)
