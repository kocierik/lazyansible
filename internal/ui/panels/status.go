package panels

import (
	"fmt"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/kocierik/lazyansible/internal/core"
)

// StatusPanel shows per-host execution status.
type StatusPanel struct {
	results  map[string]*core.HostResult
	order    []string // insertion order
	focused  bool
	width    int
	height   int
	cursor   int
	top      int    // index of the first visible host
	task     string // task currently running
	running  bool
	runStart time.Time
	elapsed  time.Duration // of the finished run
}

// HostSelectedMsg asks to show only the log lines of one host.
type HostSelectedMsg struct{ Host string }

func NewStatusPanel(width, height int) *StatusPanel {
	return &StatusPanel{
		results: make(map[string]*core.HostResult),
		width:   width,
		height:  height,
	}
}

func (p *StatusPanel) SetSize(w, h int)  { p.width = w; p.height = h }
func (p *StatusPanel) SetFocused(f bool) { p.focused = f }

func (p *StatusPanel) SetRunning(running bool) {
	if running {
		p.runStart = time.Now()
	} else if p.running {
		p.elapsed = time.Since(p.runStart)
	}
	p.running = running
}

func (p *StatusPanel) result(host string) *core.HostResult {
	r, ok := p.results[host]
	if !ok {
		p.order = append(p.order, host)
		r = &core.HostResult{Host: host}
		p.results[host] = r
	}
	r.ChangedAt = time.Now()
	return r
}

// UpdateHost counts one task result.
func (p *StatusPanel) UpdateHost(host string, status core.TaskStatus, task string) {
	r := p.result(host)
	switch status {
	case core.TaskStatusOK:
		r.Counts.OK++
	case core.TaskStatusChanged:
		r.Counts.OK++
		r.Counts.Changed++
	case core.TaskStatusFailed:
		r.Counts.Failed++
	case core.TaskStatusUnreachable:
		r.Counts.Unreachable++
	case core.TaskStatusSkipped:
		r.Counts.Skipped++
	}
	r.Status = r.Counts.Status()
	r.TaskName = task
}

// SetTask shows which task ansible is working on.
func (p *StatusPanel) SetTask(name string) { p.task = name }

// SetRecap replaces the live counts with ansible's own totals, which also know
// about ignored and rescued failures.
func (p *StatusPanel) SetRecap(host string, c core.HostCounts) {
	r := p.result(host)
	r.Counts = c
	r.Status = c.Status()
}

func (p *StatusPanel) Reset() {
	p.results = make(map[string]*core.HostResult)
	p.order = nil
	p.cursor = 0
	p.task = ""
	p.running = false
}

// FailedHosts returns the names of hosts with failed or unreachable status.
func (p *StatusPanel) FailedHosts() []string {
	var failed []string
	for _, host := range p.order {
		r := p.results[host]
		if r.Status == core.TaskStatusFailed || r.Status == core.TaskStatusUnreachable {
			failed = append(failed, host)
		}
	}
	return failed
}

// HostStatsMap returns a map of host → status string for history storage.
func (p *StatusPanel) HostStatsMap() map[string]string {
	m := make(map[string]string, len(p.results))
	for host, r := range p.results {
		m[host] = r.Status.String()
	}
	return m
}

// sortedHosts lists the hosts, most severe status first.
func (p *StatusPanel) sortedHosts() []string {
	hosts := append([]string(nil), p.order...)
	sort.SliceStable(hosts, func(i, j int) bool {
		return statusPriority(p.results[hosts[i]].Status) < statusPriority(p.results[hosts[j]].Status)
	})
	return hosts
}

// ClickRow moves the cursor to the host on the given content row.
func (p *StatusPanel) ClickRow(row int) {
	if i := p.top + row - statusHeaderRows; row >= statusHeaderRows && i < len(p.order) {
		p.cursor = i
	}
}

func (p *StatusPanel) Update(msg tea.Msg) tea.Cmd {
	key, ok := msg.(tea.KeyMsg)
	if !ok || !p.focused {
		return nil
	}
	switch key.String() {
	case "j", "down":
		if p.cursor < len(p.order)-1 {
			p.cursor++
		}
	case "k", "up":
		if p.cursor > 0 {
			p.cursor--
		}
	case "g", "home":
		p.cursor = 0
	case "G", "end":
		p.cursor = max(0, len(p.order)-1)
	case "enter":
		if hosts := p.sortedHosts(); p.cursor < len(hosts) {
			host := hosts[p.cursor]
			return func() tea.Msg { return HostSelectedMsg{Host: host} }
		}
	}
	return nil
}

// statusHeaderRows is the number of rows above the host list.
const statusHeaderRows = 2

func (p *StatusPanel) View() string {
	if !p.running && len(p.results) == 0 {
		return mutedText("No run data yet.")
	}

	// Row 1: what is happening. Row 2: totals.
	head := "Finished in " + p.elapsed.Round(time.Second).String()
	if p.running {
		head = "▶ " + time.Since(p.runStart).Round(time.Second).String()
		if p.task != "" {
			head += "  " + p.task
		}
	}
	counts := map[core.TaskStatus]int{}
	for _, r := range p.results {
		counts[r.Status]++
	}
	var summary []string
	for _, st := range []core.TaskStatus{core.TaskStatusUnreachable, core.TaskStatusFailed,
		core.TaskStatusChanged, core.TaskStatusOK, core.TaskStatusSkipped} {
		if n := counts[st]; n > 0 {
			summary = append(summary, statusStyle(st).Render(fmt.Sprintf("%d %s", n, st)))
		}
	}
	clip := lipgloss.NewStyle().MaxWidth(p.width)
	lines := []string{
		runningStyle.Render(truncate(head, p.width)),
		clip.Render(strings.Join(summary, "  ")),
	}

	hosts := p.sortedHosts()
	start, end := window(p.cursor, len(hosts), p.height-statusHeaderRows)
	p.top = start
	const badgeW = 11 // "UNREACHABLE"
	nameW := min(28, max(8, p.width-badgeW-22))
	for i := start; i < end; i++ {
		r := p.results[hosts[i]]
		name := lipgloss.NewStyle().Width(nameW).Render(truncate(hosts[i], nameW))
		if i == p.cursor && p.focused {
			name = lipgloss.NewStyle().Width(nameW).Bold(true).
				Background(lipgloss.Color("#374151")).Render(truncate(hosts[i], nameW))
		}
		c := r.Counts
		totals := ""
		if n := c.Failed + c.Unreachable; n > 0 {
			totals += fmt.Sprintf(" fail=%d", n)
		}
		if c.Changed > 0 {
			totals += fmt.Sprintf(" ch=%d", c.Changed)
		}
		totals += fmt.Sprintf(" ok=%d", c.OK)
		badge := statusStyle(r.Status).Width(badgeW).Render(strings.ToUpper(r.Status.String()))
		lines = append(lines, clip.Render(name+" "+badge+hostStyle.Render(totals)))
	}
	return strings.Join(lines, "\n")
}

func statusStyle(s core.TaskStatus) lipgloss.Style {
	switch s {
	case core.TaskStatusOK:
		return okStatusStyle
	case core.TaskStatusChanged:
		return changedStatusStyle
	case core.TaskStatusFailed:
		return failedStatusStyle
	case core.TaskStatusUnreachable:
		return unreachableStatusStyle
	default:
		return skippedStatusStyle
	}
}

func statusPriority(s core.TaskStatus) int {
	switch s {
	case core.TaskStatusFailed:
		return 0
	case core.TaskStatusUnreachable:
		return 1
	case core.TaskStatusChanged:
		return 2
	case core.TaskStatusOK:
		return 3
	case core.TaskStatusSkipped:
		return 4
	default:
		return 5
	}
}

var (
	okStatusStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#22C55E")).
			Bold(true)

	changedStatusStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("#F59E0B")).
				Bold(true)

	failedStatusStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("#EF4444")).
				Bold(true)

	skippedStatusStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("#6B7280"))

	unreachableStatusStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("#F97316")).
				Bold(true)

	runningStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#06B6D4")).
			Bold(true)
)
