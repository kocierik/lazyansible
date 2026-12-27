package panels

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/kocierik/lazyansible/internal/core"
)

const maxLogLines = 10000

// LogFilter restricts which log levels are visible.
type LogFilter int

const (
	LogFilterAll     LogFilter = iota // show everything
	LogFilterFailed                   // only failed/fatal
	LogFilterChanged                  // only changed
	LogFilterOK                       // only ok
	LogFilterWarning                  // only warnings
	logFilterCount
)

func (f LogFilter) Label() string {
	switch f {
	case LogFilterFailed:
		return "failed"
	case LogFilterChanged:
		return "changed"
	case LogFilterOK:
		return "ok"
	case LogFilterWarning:
		return "warning"
	default:
		return "all"
	}
}

func (f LogFilter) Matches(level core.LogLevel) bool {
	switch f {
	case LogFilterFailed:
		return level == core.LogLevelFailed
	case LogFilterChanged:
		return level == core.LogLevelChanged
	case LogFilterOK:
		return level == core.LogLevelOK
	case LogFilterWarning:
		return level == core.LogLevelWarning
	default:
		return true
	}
}

// LogsPanel displays streamed ansible-playbook output.
type LogsPanel struct {
	lines      []core.LogLine
	offset     int // lines from the bottom (0 = at bottom)
	focused    bool
	width      int
	height     int
	autoScroll bool
	showTime   bool      // toggle with T
	filter     LogFilter // f cycles through filters
	host       string    // show only this host's lines
	wrap       bool      // w toggles wrapping of long lines

	// Search state (/ to open, Esc to close)
	searchActive  bool
	searchQuery   string
	searchMatches []int // indices into lines that match
	matchCursor   int   // current match index within searchMatches
}

func NewLogsPanel(width, height int) *LogsPanel {
	return &LogsPanel{width: width, height: height, autoScroll: true, wrap: true}
}

func (p *LogsPanel) SetSize(w, h int)  { p.width = w; p.height = h }
func (p *LogsPanel) SetFocused(f bool) { p.focused = f }

func (p *LogsPanel) AddLine(line core.LogLine) {
	line.Text = strings.ReplaceAll(line.Text, "\t", "    ")
	p.lines = append(p.lines, line)
	trimmed := len(p.lines) > maxLogLines
	if trimmed {
		p.lines = p.lines[len(p.lines)-maxLogLines:]
	}
	shown := p.shows(line)
	if p.autoScroll {
		p.offset = 0
	} else if shown {
		p.offset = min(p.offset+1, p.maxOffset()) // keep the text being read in place
	}
	// Match positions are line indices, so they follow the buffer.
	switch {
	case p.searchQuery == "":
	case trimmed:
		p.rebuildMatches()
	case shown && p.matchesQuery(line):
		p.searchMatches = append(p.searchMatches, len(p.filteredLines())-1)
	}
}

// Clear empties the log and resets everything that hides lines.
func (p *LogsPanel) Clear() {
	p.lines = nil
	p.offset = 0
	p.autoScroll = true
	p.host = ""
	p.filter = LogFilterAll
	p.clearSearch()
}

func (p *LogsPanel) clearSearch() {
	p.searchMatches = nil
	p.matchCursor = 0
	p.searchQuery = ""
	p.searchActive = false
}

// SetHost restricts the log to one host; "" shows every host.
func (p *LogsPanel) SetHost(host string) {
	p.host = host
	p.filterChanged()
}

// Host returns the host the log is restricted to.
func (p *LogsPanel) Host() string { return p.host }

// filterChanged re-anchors scroll and search after the visible set changed.
func (p *LogsPanel) filterChanged() {
	p.offset = 0
	p.autoScroll = true
	p.rebuildMatches()
}

func (p *LogsPanel) shows(l core.LogLine) bool {
	return p.filter.Matches(l.Level) && (p.host == "" || l.Host == p.host)
}

func (p *LogsPanel) matchesQuery(l core.LogLine) bool {
	return strings.Contains(strings.ToLower(l.Text), strings.ToLower(p.searchQuery))
}

func (p *LogsPanel) maxOffset() int { return max(0, len(p.filteredLines())-p.visibleLines()) }

// Lines returns a copy of the raw log lines for export.
func (p *LogsPanel) Lines() []core.LogLine { return append([]core.LogLine(nil), p.lines...) }

// SearchActive reports whether the search bar is open.
func (p *LogsPanel) SearchActive() bool { return p.searchActive }

// filteredLines returns only the lines that pass the current level filter.
// Returns the slice directly (no copy) when filter is All.
func (p *LogsPanel) filteredLines() []core.LogLine {
	if p.filter == LogFilterAll && p.host == "" {
		return p.lines
	}
	out := make([]core.LogLine, 0, len(p.lines)/4)
	for _, l := range p.lines {
		if p.shows(l) {
			out = append(out, l)
		}
	}
	return out
}

// rebuildMatches recomputes searchMatches for the current query against filtered lines.
func (p *LogsPanel) rebuildMatches() {
	p.searchMatches = nil
	p.matchCursor = 0
	if p.searchQuery == "" {
		return
	}
	for i, l := range p.filteredLines() {
		if p.matchesQuery(l) {
			p.searchMatches = append(p.searchMatches, i)
		}
	}
}

// jumpToMatch scrolls so that searchMatches[matchCursor] is visible.
func (p *LogsPanel) jumpToMatch() {
	if len(p.searchMatches) == 0 {
		return
	}
	idx := p.searchMatches[p.matchCursor]
	// offset is "lines from bottom": aim the match at the middle of the panel.
	want := len(p.filteredLines()) - 1 - idx - p.visibleLines()/2
	p.offset = max(0, min(want, p.maxOffset()))
	p.autoScroll = false
}

func (p *LogsPanel) visibleLines() int {
	return max(1, p.height-1) // title row
}

func (p *LogsPanel) Update(msg tea.Msg) tea.Cmd {
	if !p.focused {
		return nil
	}
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return nil
	}

	// ── Search mode input ─────────────────────────────────────────────────
	if p.searchActive {
		switch key.String() {
		case "esc", "enter":
			// Close the input but keep the query and its matches.
			p.searchActive = false
		case "ctrl+c":
			p.clearSearch()
		default:
			if q := editQuery(p.searchQuery, key); q != p.searchQuery {
				p.searchQuery = q
				p.rebuildMatches()
				// Live scroll to the newest match while typing.
				p.matchCursor = max(0, len(p.searchMatches)-1)
				p.jumpToMatch()
			}
		}
		return nil
	}

	half := max(1, p.visibleLines()/2)
	switch key.String() {
	case "/":
		p.searchActive = true
	case "esc":
		if p.searchQuery != "" {
			p.clearSearch()
		} else if p.host != "" {
			p.SetHost("")
		}
	case "n":
		if n := len(p.searchMatches); n > 0 {
			p.matchCursor = (p.matchCursor - 1 + n) % n
			p.jumpToMatch()
		}
	case "N":
		if n := len(p.searchMatches); n > 0 {
			p.matchCursor = (p.matchCursor + 1) % n
			p.jumpToMatch()
		}
	case "j", "down":
		p.scroll(-1)
	case "k", "up":
		p.scroll(1)
	case "ctrl+d", "pgdown":
		p.scroll(-half)
	case "ctrl+u", "pgup":
		p.scroll(half)
	case "G", "end":
		p.scroll(-p.offset)
	case "g", "home":
		p.scroll(p.maxOffset())
	case "T":
		p.showTime = !p.showTime
	case "w":
		p.wrap = !p.wrap
	case "f":
		p.filter = (p.filter + 1) % logFilterCount
		p.filterChanged()
	}
	return nil
}

// scroll moves the view up (positive) or down. Reaching the bottom resumes
// following the output.
func (p *LogsPanel) scroll(by int) {
	p.offset = max(0, min(p.offset+by, p.maxOffset()))
	p.autoScroll = p.offset == 0
}

func (p *LogsPanel) View() string {
	contentH := p.visibleLines()
	visible := p.filteredLines()
	total := len(visible)
	allTotal := len(p.lines)

	// ── Title bar — doubles as the search input when active ───────────────
	title := p.renderTitle(total, allTotal)

	if allTotal == 0 {
		empty := mutedText(truncate("No output yet. Press r on a playbook to run it, ! for ad-hoc, : for all commands.", p.width))
		return title + "\n" + empty
	}
	if total == 0 {
		empty := mutedText(truncate("No lines match. Press f to change the level filter, esc to show all hosts.", p.width))
		return title + "\n" + empty
	}

	// ── Build match lookup for highlight rendering ────────────────────────
	matchSet := make(map[int]bool, len(p.searchMatches))
	for _, idx := range p.searchMatches {
		matchSet[idx] = true
	}
	currentMatchIdx := -1
	if len(p.searchMatches) > 0 {
		currentMatchIdx = p.searchMatches[p.matchCursor]
	}

	// ── Fill the window from the bottom up: a line may take several rows ──
	end := max(min(total-p.offset, total), min(contentH, total))
	var rows []string
	for i := end - 1; i >= 0 && len(rows) < contentH; i-- {
		sub := strings.Split(renderLogLine(visible[i], p.width, p.showTime, p.wrap), "\n")
		if p.searchQuery != "" && matchSet[i] {
			hl := lipgloss.NewStyle().Background(lipgloss.Color("#1E1B4B"))
			if i == currentMatchIdx {
				hl = lipgloss.NewStyle().Bold(true).
					Background(lipgloss.Color("#7C3AED")).Foreground(lipgloss.Color("#FFFFFF"))
			}
			for j := range sub {
				sub[j] = hl.Render(stripAnsiLogs(sub[j]))
			}
		}
		rows = append(sub, rows...)
	}
	if extra := len(rows) - contentH; extra > 0 {
		rows = rows[extra:]
	}
	return title + "\n" + strings.Join(rows, "\n")
}

func (p *LogsPanel) renderTitle(filteredTotal, allTotal int) string {
	total := filteredTotal
	// ── Right side: scroll position + flags ──────────────────────────────
	var right string
	if allTotal > 0 {
		pos := total - p.offset
		if pos < 0 {
			pos = 0
		}
		pct := 0
		if total > 0 {
			pct = pos * 100 / total
		}
		scrollIcon := "↓"
		if !p.autoScroll {
			scrollIcon = "↑"
		}
		right = lipgloss.NewStyle().Foreground(lipgloss.Color("#4B5563")).
			Render(fmt.Sprintf("%s %d/%d (%d%%)", scrollIcon, pos, total, pct))
		if p.showTime {
			right += lipgloss.NewStyle().Foreground(lipgloss.Color("#7C3AED")).Render(" [T]")
		}
		if p.host != "" {
			right += okLogStyle.Render(" [host:" + p.host + "]")
		}
		// Filter badge.
		if p.filter != LogFilterAll {
			filterColors := map[LogFilter]lipgloss.Color{
				LogFilterFailed:  "#EF4444",
				LogFilterChanged: "#F59E0B",
				LogFilterOK:      "#22C55E",
				LogFilterWarning: "#F97316",
			}
			col := filterColors[p.filter]
			right += lipgloss.NewStyle().Foreground(col).Bold(true).
				Render(fmt.Sprintf(" [f:%s %d/%d]", p.filter.Label(), filteredTotal, allTotal))
		}
	}

	// ── Left side: either the label or the live search input ─────────────
	var left string
	if p.searchActive {
		// Show the search input inline in the title bar.
		prompt := lipgloss.NewStyle().Foreground(lipgloss.Color("#7C3AED")).Bold(true).Render("/")
		cursor := lipgloss.NewStyle().
			Foreground(lipgloss.Color("#7C3AED")).Bold(true).Render("█")
		queryText := lipgloss.NewStyle().Foreground(lipgloss.Color("#E5E7EB")).Bold(true).Render(p.searchQuery)

		// Match count badge shown live while typing.
		matchBadge := ""
		if p.searchQuery != "" {
			if len(p.searchMatches) > 0 {
				cur := len(p.searchMatches) - p.matchCursor
				matchBadge = lipgloss.NewStyle().Foreground(lipgloss.Color("#22C55E")).
					Render(fmt.Sprintf(" [%d/%d]", cur, len(p.searchMatches)))
			} else {
				matchBadge = lipgloss.NewStyle().Foreground(lipgloss.Color("#EF4444")).Render(" [0]")
			}
		}
		hint := lipgloss.NewStyle().Foreground(lipgloss.Color("#4B5563")).Render("  enter·esc")
		left = prompt + queryText + cursor + matchBadge + hint
	} else if p.searchQuery != "" {
		// Search bar is closed but a query is active — keep it visible in the title.
		prompt := lipgloss.NewStyle().Foreground(lipgloss.Color("#7C3AED")).Bold(true).Render("/")
		queryText := lipgloss.NewStyle().Foreground(lipgloss.Color("#A78BFA")).Render(p.searchQuery)
		matchCount := len(p.searchMatches)
		var badge string
		if matchCount > 0 {
			cur := len(p.searchMatches) - p.matchCursor
			badge = lipgloss.NewStyle().Foreground(lipgloss.Color("#22C55E")).
				Render(fmt.Sprintf(" [%d/%d] n/N", cur, matchCount))
		} else {
			badge = lipgloss.NewStyle().Foreground(lipgloss.Color("#EF4444")).Render(" [0]")
		}
		hint := lipgloss.NewStyle().Foreground(lipgloss.Color("#4B5563")).Render("  esc:clear")
		left = prompt + queryText + badge + hint
	} else {
		// Normal state — title is already shown in the panel border; no label needed here.
		left = ""
	}

	// ── Separator fills the gap between left and right ────────────────────
	sepLen := max(0, p.width-lipgloss.Width(left)-lipgloss.Width(right))
	sep := lipgloss.NewStyle().Foreground(lipgloss.Color("#1F2937")).Render(strings.Repeat("─", sepLen))
	return lipgloss.NewStyle().MaxWidth(p.width).Render(left + sep + right)
}

// ─── Line rendering ───────────────────────────────────────────────────────────

// renderLogLine styles one log line. The result spans several rows when the
// line is wrapped; continuation rows are indented.
func renderLogLine(line core.LogLine, maxW int, showTime, wrap bool) string {
	if trimmed := strings.TrimSpace(line.Text); isAnsibleHeader(trimmed) {
		return renderHeaderLine(trimmed, maxW)
	}

	prefix := ""
	if showTime {
		prefix = line.Timestamp.Format("15:04:05") + " "
	}
	avail := max(8, maxW-len(prefix))
	if !wrap && line.Level != core.LogLevelCommand {
		return dimSepStyle.Render(prefix) + applyLogStyle(truncate(line.Text, avail), line.Level)
	}

	const indent = "  "
	var rows []string
	rest := []rune(line.Text)
	for len(rest) > avail {
		cut := avail
		for i := avail; i > avail/2; i-- { // prefer a word boundary
			if rest[i] == ' ' {
				cut = i
				break
			}
		}
		rows = append(rows, string(rest[:cut]))
		rest = append([]rune(indent), []rune(strings.TrimLeft(string(rest[cut:]), " "))...)
	}
	rows = append(rows, string(rest))
	for i, r := range rows {
		lead := dimSepStyle.Render(prefix)
		if i > 0 {
			lead = strings.Repeat(" ", len(prefix))
		}
		rows[i] = lead + applyLogStyle(r, line.Level)
	}
	return strings.Join(rows, "\n")
}

func stripAnsiLogs(s string) string {
	var out strings.Builder
	inEsc := false
	for _, r := range s {
		if inEsc {
			if r == 'm' {
				inEsc = false
			}
			continue
		}
		if r == '\x1b' {
			inEsc = true
			continue
		}
		out.WriteRune(r)
	}
	return out.String()
}

// isAnsibleHeader detects "TASK [...]  ****" / "PLAY [...]  ****" / "PLAY RECAP" lines.
func isAnsibleHeader(s string) bool {
	if (strings.HasPrefix(s, "TASK [") ||
		strings.HasPrefix(s, "PLAY [") ||
		strings.HasPrefix(s, "PLAY RECAP") ||
		strings.HasPrefix(s, "RUNNING HANDLER [") ||
		strings.HasPrefix(s, "TASKS RECAP")) &&
		strings.HasSuffix(strings.TrimSpace(s), "*") {
		return true
	}
	// Pure star lines (e.g. after errors)
	stripped := strings.TrimLeft(s, "*")
	return stripped == "" && len(s) > 4
}

// renderHeaderLine turns "TASK [foo] ***..." into a styled ── TASK [foo] ──── line.
func renderHeaderLine(s string, maxW int) string {
	// Strip trailing asterisks and whitespace.
	label := strings.TrimRight(s, "* ")
	label = strings.TrimSpace(label)

	if label == "" {
		// Pure star divider.
		return dimSepStyle.Render(strings.Repeat("─", maxW))
	}

	prefix := "── "
	prefixW := len([]rune(prefix))
	const minFill = 3
	// Maximum characters available for the label.
	maxLabelW := maxW - prefixW - minFill - 1
	if maxLabelW < 4 {
		maxLabelW = 4
	}
	labelRunes := []rune(label)
	if len(labelRunes) > maxLabelW {
		label = string(labelRunes[:maxLabelW-1]) + "…"
	}

	fillLen := maxW - prefixW - len([]rune(label)) - 1
	if fillLen < minFill {
		fillLen = minFill
	}
	fill := " " + strings.Repeat("─", fillLen)

	switch {
	case strings.HasPrefix(label, "PLAY RECAP"), strings.HasPrefix(label, "TASKS RECAP"):
		return recapHeaderStyle.Render(prefix + label + fill)
	case strings.HasPrefix(label, "PLAY"):
		return playHeaderStyle.Render(prefix + label + fill)
	case strings.HasPrefix(label, "TASK"), strings.HasPrefix(label, "RUNNING HANDLER"):
		return taskHeaderStyle.Render(prefix + label + fill)
	default:
		return dimSepStyle.Render(prefix + label + fill)
	}
}

func applyLogStyle(text string, level core.LogLevel) string {
	switch level {
	case core.LogLevelOK:
		return okLogStyle.Render(text)
	case core.LogLevelChanged:
		return changedLogStyle.Render(text)
	case core.LogLevelFailed:
		return failedLogStyle.Render(text)
	case core.LogLevelWarning:
		return warnLogStyle.Render(text)
	case core.LogLevelDebug:
		return debugLogStyle.Render(text)
	case core.LogLevelDiffAdd:
		return diffAddStyle.Render(text)
	case core.LogLevelDiffRemove:
		return diffRemoveStyle.Render(text)
	case core.LogLevelDiffHunk:
		return diffHunkStyle.Render(text)
	case core.LogLevelDiffHeader:
		return diffHeaderStyle.Render(text)
	case core.LogLevelCommand:
		return commandStyle.Render(text)
	default:
		return infoLogStyle.Render(text)
	}
}

// ─── Log-specific styles ──────────────────────────────────────────────────────

var (
	taskHeaderStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#A78BFA")).
			Bold(true)

	playHeaderStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#7C3AED")).
			Bold(true)

	recapHeaderStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("#06B6D4")).
				Bold(true)

	dimSepStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#374151"))

	okLogStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#22C55E"))

	changedLogStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#F59E0B"))

	failedLogStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#EF4444")).
			Bold(true)

	warnLogStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#F97316"))

	debugLogStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#6B7280"))

	infoLogStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#D1D5DB"))

	diffAddStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#4ADE80")) // bright green

	diffRemoveStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#F87171")) // bright red

	diffHunkStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#22D3EE")).
			Bold(true) // cyan

	diffHeaderStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#E5E7EB")).
			Bold(true) // bold white

	commandStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#7C3AED")).
			Bold(true) // purple — command echo at run start
)
