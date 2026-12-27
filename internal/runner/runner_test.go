package runner

import (
	"context"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/kocierik/lazyansible/internal/core"
)

func requireSh(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh not available")
	}
}

func parse(output string) (msgs []tea.Msg) {
	p := &parser{send: func(m tea.Msg) { msgs = append(msgs, m) }}
	_, _ = p.Write([]byte(output))
	p.flush()
	return msgs
}

func TestStreamHandlesVeryLongLines(t *testing.T) {
	requireSh(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var lines []string
	res := stream(ctx, "sh", []string{"-c", "head -c 200000 /dev/zero | tr '\\0' x; echo; printf tail"}, nil,
		func(m tea.Msg) { lines = append(lines, m.(LogMsg).Line.Text) }).(RunFinishedMsg)
	if res.Canceled || res.ExitCode != 0 || len(lines) != 2 || len(lines[0]) != 200000 || lines[1] != "tail" {
		t.Fatalf("got %d lines, result %+v", len(lines), res)
	}
}

func TestStreamCancelStopsChildren(t *testing.T) {
	name, args := "sh", []string{"-c", "sleep 20; true"}
	if runtime.GOOS == "windows" {
		// Git's sh detaches its children from the Windows process tree.
		name, args = "cmd", []string{"/c", "ping -n 20 127.0.0.1"}
	} else {
		requireSh(t)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	res := stream(ctx, name, args, nil, func(tea.Msg) {}).(RunFinishedMsg)
	if !res.Canceled || time.Since(start) > 3*time.Second {
		t.Fatalf("took %v, result %+v", time.Since(start), res)
	}
}

func TestStreamExitCode(t *testing.T) {
	requireSh(t)
	res := stream(context.Background(), "sh", []string{"-c", "exit 4"}, nil, func(tea.Msg) {}).(RunFinishedMsg)
	if res.ExitCode != 4 || res.Err != nil || res.Canceled {
		t.Fatalf("got %+v", res)
	}
}

func TestParseHostStatus(t *testing.T) {
	for line, want := range map[string]struct {
		host   string
		status core.TaskStatus
	}{
		"ok: [web1]":                                {"web1", core.TaskStatusOK},
		"changed: [web1] => (item=a)":               {"web1", core.TaskStatusChanged},
		"ok: [web1 -> localhost]":                   {"web1", core.TaskStatusOK},
		`fatal: [web1]: FAILED! => {"msg": "x"}`:    {"web1", core.TaskStatusFailed},
		`fatal: [web1]: UNREACHABLE! => {"a": "b"}`: {"web1", core.TaskStatusUnreachable},
		"web1 | CHANGED | rc=0 >>":                  {"web1", core.TaskStatusChanged},
		"web1 | UNREACHABLE! => {":                  {"web1", core.TaskStatusUnreachable},
	} {
		status, host, ok := parseHostStatus(line)
		if !ok || host != want.host || status != want.status {
			t.Errorf("%q → %q %v %v", line, host, status, ok)
		}
	}
	if _, _, ok := parseHostStatus("some unreachable text [x]"); ok {
		t.Error("free text must not be read as a host status")
	}
}

func TestParserTagsLinesAndRecap(t *testing.T) {
	msgs := parse("TASK [Install nginx] ****\n\x1b[0;32mok: [web1] => {\x1b[0m\n    \"msg\": 1\n}\n\nfree text\n" +
		"web1   : ok=2    changed=1    unreachable=0    failed=1    skipped=3    rescued=0    ignored=0\n")
	var hosts []string
	var recap core.HostCounts
	for _, m := range msgs {
		switch m := m.(type) {
		case LogMsg:
			hosts = append(hosts, m.Line.Host)
			if strings.Contains(m.Line.Text, "\x1b") {
				t.Errorf("ANSI codes left in %q", m.Line.Text)
			}
		case HostStatusMsg:
			if m.Task != "Install nginx" {
				t.Errorf("task = %q", m.Task)
			}
		case HostRecapMsg:
			recap = m.Counts
		}
	}
	if got := strings.Join(hosts, ","); got != ",web1,web1,web1,,,web1" {
		t.Errorf("line owners = %q", got)
	}
	if recap != (core.HostCounts{OK: 2, Changed: 1, Failed: 1, Skipped: 3}) || recap.Status() != core.TaskStatusFailed {
		t.Errorf("recap = %+v", recap)
	}
}

func TestBuildCommandQuoting(t *testing.T) {
	got := BuildPlaybookCommand(core.RunOptions{Playbook: "site.yml", Limit: "web*", ExtraVars: []string{"a=$HOME", "@v.yml"}})
	if want := "ansible-playbook site.yml --limit 'web*' -e 'a=$HOME' -e @v.yml"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
