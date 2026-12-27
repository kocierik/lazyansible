// Package runner executes Ansible playbooks and streams output.
package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/kocierik/lazyansible/internal/core"
)

// LogMsg is sent over the Bubble Tea message bus for each log line.
type LogMsg struct {
	Line core.LogLine
}

// RunFinishedMsg is sent when the ansible-playbook process exits.
type RunFinishedMsg struct {
	ExitCode int
	Err      error
	Duration time.Duration
	Canceled bool // the user stopped the run
}

// HostStatusMsg is sent when a host status change is detected in output.
type HostStatusMsg struct {
	Host   string
	Status core.TaskStatus
	Task   string
}

// TaskMsg is sent when ansible starts a task.
type TaskMsg struct{ Name string }

// HostRecapMsg carries the authoritative per-host totals from PLAY RECAP.
type HostRecapMsg struct {
	Host   string
	Counts core.HostCounts
}

// killGrace is how long a stopped run may clean up before it is killed.
const killGrace = 5 * time.Second

// StreamCmd returns a Bubble Tea command that spawns ansible-playbook and streams
// output messages back through the tea.Program's Send channel.
func StreamCmd(ctx context.Context, opts core.RunOptions, sendFn func(tea.Msg)) tea.Cmd {
	return func() tea.Msg {
		args := buildPlaybookArgs(opts)
		return stream(ctx, "ansible-playbook", args, opts.Env, sendFn)
	}
}

// BuildPlaybookCommand returns the full command string that would be executed
// for the given RunOptions, suitable for display in the UI.
func BuildPlaybookCommand(opts core.RunOptions) string {
	return shellJoin("ansible-playbook", buildPlaybookArgs(opts))
}

// BuildAdHocCommand returns the full ansible ad-hoc command string for display.
func BuildAdHocCommand(opts core.AdHocOptions) string {
	return shellJoin("ansible", buildAdHocArgs(opts))
}

var shellSafe = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

// shellJoin quotes args so the displayed command can be pasted into a shell.
func shellJoin(binary string, args []string) string {
	parts := []string{binary}
	for _, a := range args {
		if !shellSafe.MatchString(a) {
			a = "'" + strings.ReplaceAll(a, "'", `'"'"'`) + "'"
		}
		parts = append(parts, a)
	}
	return strings.Join(parts, " ")
}

// AdHocStreamCmd runs an ansible ad-hoc command and streams output.
func AdHocStreamCmd(ctx context.Context, opts core.AdHocOptions, sendFn func(tea.Msg)) tea.Cmd {
	return func() tea.Msg {
		args := buildAdHocArgs(opts)
		return stream(ctx, "ansible", args, nil, sendFn)
	}
}

// CheckBinary returns an error if ansible-playbook is not found in PATH.
func CheckBinary() error {
	_, err := exec.LookPath("ansible-playbook")
	if err != nil {
		return fmt.Errorf("ansible-playbook not found in PATH: %w", err)
	}
	return nil
}

// CheckAdHocBinary returns an error if ansible is not found in PATH.
func CheckAdHocBinary() error {
	_, err := exec.LookPath("ansible")
	if err != nil {
		return fmt.Errorf("ansible not found in PATH: %w", err)
	}
	return nil
}

// CheckLintBinary returns an error if ansible-lint is not found in PATH.
func CheckLintBinary() error {
	_, err := exec.LookPath("ansible-lint")
	if err != nil {
		return fmt.Errorf("ansible-lint not found in PATH: %w", err)
	}
	return nil
}

// LintCmd runs ansible-lint on the given playbook path and streams output.
func LintCmd(ctx context.Context, playbookPath string, sendFn func(tea.Msg)) tea.Cmd {
	return func() tea.Msg {
		return stream(ctx, "ansible-lint", []string{"--nocolor", playbookPath}, nil, sendFn)
	}
}

// ─── Internal helpers ─────────────────────────────────────────────────────────

func stream(ctx context.Context, binary string, args []string, extraEnv []string, sendFn func(tea.Msg)) tea.Msg {
	start := time.Now()
	cmd := exec.CommandContext(ctx, binary, args...)
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...)
	}
	isolate(cmd)
	cmd.WaitDelay = killGrace

	// One writer for both streams: os/exec then serialises them, so lines keep
	// their order and may be of any length.
	p := &parser{send: sendFn}
	cmd.Stdout = p
	cmd.Stderr = p

	err := cmd.Run()
	p.flush()

	res := RunFinishedMsg{Duration: time.Since(start), Canceled: ctx.Err() != nil}
	if res.Canceled && cmd.Process != nil {
		killGroup(cmd)
	}
	var exitErr *exec.ExitError
	switch {
	case errors.As(err, &exitErr):
		res.ExitCode = exitErr.ExitCode()
	case err != nil:
		res.ExitCode = -1
		if !res.Canceled {
			res.Err = fmt.Errorf("%s: %w", binary, err)
		}
	}
	return res
}

// parser is an io.Writer that turns raw ansible output into UI messages.
type parser struct {
	send func(tea.Msg)
	buf  []byte
	task string // current TASK header
	host string // host that owns the current block of output
}

func (p *parser) Write(b []byte) (int, error) {
	p.buf = append(p.buf, b...)
	for {
		i := bytes.IndexByte(p.buf, '\n')
		if i < 0 {
			return len(b), nil
		}
		p.line(string(p.buf[:i]))
		p.buf = p.buf[i+1:]
	}
}

func (p *parser) flush() {
	if len(p.buf) > 0 {
		p.line(string(p.buf))
		p.buf = nil
	}
}

var (
	ansiSeq  = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)
	taskLine = regexp.MustCompile(`^(?:TASK|RUNNING HANDLER) \[(.*)\] \**$`)
	// "ok: [web1]", "fatal: [web1 -> localhost]: UNREACHABLE! => …"
	hostLine = regexp.MustCompile(`^(ok|changed|failed|fatal|skipping): \[([^\]]+)\](: UNREACHABLE!)?`)
	// "web1 | CHANGED | rc=0 >>", "web1 | UNREACHABLE! => {"
	adhocLine = regexp.MustCompile(`^(\S+) \| (SUCCESS|CHANGED|FAILED|UNREACHABLE)\b`)
	recapLine = regexp.MustCompile(`^(\S+)\s+: ok=(\d+)\s+changed=(\d+)\s+unreachable=(\d+)\s+failed=(\d+)(?:\s+skipped=(\d+))?`)
)

func (p *parser) line(text string) {
	text = strings.TrimRight(ansiSeq.ReplaceAllString(text, ""), "\r")

	if m := taskLine.FindStringSubmatch(text); m != nil {
		p.task = m[1]
		p.send(TaskMsg{Name: p.task})
	}
	status, host, isHost := parseHostStatus(text)
	recap := recapLine.FindStringSubmatch(text)
	switch {
	case isHost:
		p.host = host
	case recap != nil:
		p.host = recap[1]
	case text == "", strings.HasPrefix(text, "["), strings.HasPrefix(text, "TASK ["), strings.HasPrefix(text, "PLAY "):
		p.host = "" // a new block starts; its owner is not known
	}

	line := classifyLine(text)
	line.Host = p.host
	p.send(LogMsg{Line: line})

	if isHost {
		p.send(HostStatusMsg{Host: host, Status: status, Task: p.task})
	}
	if recap != nil {
		n := func(i int) int { v, _ := strconv.Atoi(recap[i]); return v }
		p.send(HostRecapMsg{Host: recap[1], Counts: core.HostCounts{
			OK: n(2), Changed: n(3), Unreachable: n(4), Failed: n(5), Skipped: n(6),
		}})
	}
}

func buildPlaybookArgs(opts core.RunOptions) []string {
	args := []string{opts.Playbook}
	if opts.Inventory != "" {
		args = append(args, "-i", opts.Inventory)
	}
	if opts.Limit != "" {
		args = append(args, "--limit", opts.Limit)
	}
	if opts.Tags != "" {
		args = append(args, "--tags", opts.Tags)
	}
	if opts.CheckMode {
		args = append(args, "--check")
	}
	if opts.DiffMode {
		args = append(args, "--diff")
	}
	return append(args, varsArgs(opts.ExtraVars, opts.VaultPasswordFile)...)
}

func varsArgs(extraVars []string, vaultFile string) []string {
	var args []string
	for _, v := range extraVars {
		if v != "" {
			args = append(args, "-e", v)
		}
	}
	if vaultFile != "" {
		args = append(args, "--vault-password-file", vaultFile)
	}
	return args
}

func buildAdHocArgs(opts core.AdHocOptions) []string {
	hosts := opts.Hosts
	if hosts == "" {
		hosts = "all"
	}
	args := []string{hosts}
	if opts.Inventory != "" {
		args = append(args, "-i", opts.Inventory)
	}
	args = append(args, "-m", opts.Module)
	if opts.Args != "" {
		args = append(args, "-a", opts.Args)
	}
	if opts.Become {
		args = append(args, "--become")
	}
	return append(args, varsArgs(opts.ExtraVars, opts.VaultPasswordFile)...)
}

// classifyLine assigns a log level to a raw output line.
func classifyLine(text string) core.LogLine {
	lower := strings.ToLower(text)
	level := core.LogLevelInfo

	switch {
	case adhocLine.MatchString(text):
		status, _, _ := parseHostStatus(text)
		level = map[core.TaskStatus]core.LogLevel{
			core.TaskStatusOK:          core.LogLevelOK,
			core.TaskStatusChanged:     core.LogLevelChanged,
			core.TaskStatusFailed:      core.LogLevelFailed,
			core.TaskStatusUnreachable: core.LogLevelFailed,
		}[status]
	case strings.HasPrefix(lower, "ok:"):
		level = core.LogLevelOK
	case strings.HasPrefix(lower, "changed:"):
		level = core.LogLevelChanged
	case strings.HasPrefix(lower, "failed:"), strings.HasPrefix(lower, "fatal:"),
		strings.HasPrefix(lower, "[error]"), strings.HasPrefix(lower, "error!"):
		level = core.LogLevelFailed
	case strings.HasPrefix(lower, "warning:"), strings.Contains(lower, "[warning]"):
		level = core.LogLevelWarning
	case strings.Contains(lower, "task [") || strings.Contains(lower, "play ["):
		level = core.LogLevelInfo

	// ── Diff visualisation (--diff output) ────────────────────────────────
	case strings.HasPrefix(text, "--- ") || strings.HasPrefix(text, "+++ "):
		level = core.LogLevelDiffHeader
	case strings.HasPrefix(text, "@@"):
		level = core.LogLevelDiffHunk
	case len(text) > 0 && text[0] == '+':
		level = core.LogLevelDiffAdd
	case len(text) > 0 && text[0] == '-':
		level = core.LogLevelDiffRemove
	}

	return core.LogLine{
		Text:      text,
		Level:     level,
		Timestamp: time.Now(),
	}
}

// parseHostStatus extracts host/status from playbook lines such as
// "changed: [host]" and ad-hoc lines such as "host | CHANGED | rc=0 >>".
func parseHostStatus(text string) (status core.TaskStatus, host string, ok bool) {
	if m := hostLine.FindStringSubmatch(text); m != nil {
		host, _, _ = strings.Cut(m[2], " -> ") // drop the delegate
		if m[3] != "" {
			return core.TaskStatusUnreachable, host, true
		}
		return map[string]core.TaskStatus{
			"ok":       core.TaskStatusOK,
			"changed":  core.TaskStatusChanged,
			"failed":   core.TaskStatusFailed,
			"fatal":    core.TaskStatusFailed,
			"skipping": core.TaskStatusSkipped,
		}[m[1]], host, true
	}
	if m := adhocLine.FindStringSubmatch(text); m != nil {
		return map[string]core.TaskStatus{
			"SUCCESS":     core.TaskStatusOK,
			"CHANGED":     core.TaskStatusChanged,
			"FAILED":      core.TaskStatusFailed,
			"UNREACHABLE": core.TaskStatusUnreachable,
		}[m[2]], m[1], true
	}
	return 0, "", false
}
