package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/kocierik/lazyansible/internal/core"
)

// VarsOverlay lists the variables a host or group ends up with, and where each
// value comes from.
type VarsOverlay struct {
	title  string
	vars   []core.Var
	offset int
	width  int
	height int
}

func (o *VarsOverlay) Load(title string, vars []core.Var) {
	o.title, o.vars, o.offset = title, vars, 0
}

func (o *VarsOverlay) rows() int { return max(1, min(o.height-4, 34)-8) }

func (o *VarsOverlay) Update(msg tea.Msg) tea.Cmd {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return nil
	}
	last := max(0, len(o.vars)-o.rows())
	switch key.String() {
	case "j", "down":
		o.offset++
	case "k", "up":
		o.offset--
	case "ctrl+d", "pgdown":
		o.offset += o.rows() / 2
	case "ctrl+u", "pgup":
		o.offset -= o.rows() / 2
	case "g", "home":
		o.offset = 0
	case "G", "end":
		o.offset = last
	}
	o.offset = max(0, min(o.offset, last))
	return nil
}

func (o *VarsOverlay) View() string {
	boxW := min(o.width-4, 100)
	inner := boxW - 4
	keyW, srcW := min(32, inner/3), min(16, inner/5)
	valW := inner - keyW - srcW - 2

	lines := []string{overlayTitleStyle.Render(truncateStr("Variables: "+o.title, inner)), ""}
	row := func(k, v, src string) string {
		return fmt.Sprintf("%-*s %-*s %-*s", keyW, truncateStr(k, keyW), valW, truncateStr(v, valW), srcW, truncateStr(src, srcW))
	}
	if len(o.vars) == 0 {
		lines = append(lines, overlayMutedStyle.Render("No variables defined."))
	} else {
		lines = append(lines, overlayLabelStyle.Render(row("Name", "Value", "From")))
	}
	for _, v := range o.vars[o.offset:min(o.offset+o.rows(), len(o.vars))] {
		value := strings.ReplaceAll(v.Value, "\n", " ⏎ ")
		if strings.HasPrefix(value, "$ANSIBLE_VAULT") {
			value = "(vault encrypted)"
		}
		lines = append(lines, overlayItemStyle.Render(row(v.Key, value, v.Source)))
	}
	hint := fmt.Sprintf("%d variables  [j/k] scroll  [esc] close", len(o.vars))
	lines = append(lines, "", overlayHintStyle.Render(truncateStr(hint, inner)))
	return overlayBoxStyle.Width(boxW).Render(strings.Join(lines, "\n"))
}
