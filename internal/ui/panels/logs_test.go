package panels

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/kocierik/lazyansible/internal/core"
)

func fill(p *LogsPanel, n int) {
	for i := 0; i < n; i++ {
		p.AddLine(core.LogLine{Text: fmt.Sprintf("line %03d", i), Host: fmt.Sprintf("h%d", i%2)})
	}
}

func key(p *LogsPanel, keys ...string) {
	for _, k := range keys {
		p.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
	}
}

func TestScrolledViewStaysPutWhileStreaming(t *testing.T) {
	p := NewLogsPanel(40, 11)
	p.SetFocused(true)
	fill(p, 50)
	key(p, "k", "k", "k")
	before := stripAnsiLogs(strings.SplitN(p.View(), "\n", 2)[1])
	fill(p, 7)
	if after := stripAnsiLogs(strings.SplitN(p.View(), "\n", 2)[1]); after != before {
		t.Errorf("view moved from\n%s\nto\n%s", before, after)
	}
	key(p, "G")
	fill(p, 1)
	if !strings.Contains(p.View(), "line 000") {
		t.Error("G must resume following")
	}
}

func TestLongLastLineIsFullyVisible(t *testing.T) {
	p := NewLogsPanel(30, 8)
	fill(p, 20)
	p.AddLine(core.LogLine{Text: strings.Repeat("word ", 20) + "END"})
	if v := p.View(); !strings.Contains(v, "END") || strings.Count(v, "\n") != 7 {
		t.Errorf("view:\n%s", v)
	}
}

func TestSearchFollowsFilterAndNewLines(t *testing.T) {
	p := NewLogsPanel(60, 10)
	p.SetFocused(true)
	fill(p, 20)
	key(p, "/", "l", "i", "n", "e", " ", "0")
	if p.searchQuery != "line 0" || len(p.searchMatches) != 20 {
		t.Fatalf("query %q, %d matches", p.searchQuery, len(p.searchMatches))
	}
	p.SetHost("h1")
	fill(p, 2)
	if len(p.searchMatches) != 11 {
		t.Errorf("matches after host filter = %d, want 11", len(p.searchMatches))
	}
	fill(p, maxLogLines) // the oldest lines are dropped
	_ = p.View()
	key(p, "G")
}
