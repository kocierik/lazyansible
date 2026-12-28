package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/kocierik/lazyansible/internal/core"
	"github.com/kocierik/lazyansible/internal/history"
	"github.com/kocierik/lazyansible/internal/inventory"
	"github.com/kocierik/lazyansible/internal/runner"
	"github.com/kocierik/lazyansible/internal/runprofiles"
)

// Runs, profiles and history are stored in $HOME: never touch the real one.
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "lazyansible-test")
	if err != nil {
		panic(err)
	}
	os.Setenv("HOME", home)
	os.Setenv("USERPROFILE", home)
	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}

func press(a *App, keys ...string) tea.Cmd {
	var cmd tea.Cmd
	for _, k := range keys {
		msg := binding{key: k}.keyMsg()
		switch k {
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		case "tab":
			msg = tea.KeyMsg{Type: tea.KeyTab}
		case "ctrl+c":
			msg = tea.KeyMsg{Type: tea.KeyCtrlC}
		}
		_, cmd = a.Update(msg)
	}
	return cmd
}

func typeText(a *App, text string) {
	for _, r := range text {
		press(a, string(r))
	}
}

func testApp(t *testing.T) *App {
	t.Helper()
	dir := t.TempDir()
	hosts := filepath.Join(dir, "hosts")
	if err := os.WriteFile(hosts, []byte("[web]\nweb[1:9]\n[db]\ndb1 secret=x\n[prod:children]\nweb\ndb\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	inv, err := inventory.Parse(hosts)
	if err != nil {
		t.Fatal(err)
	}
	a := New(Config{WorkDir: dir, InventoryPath: hosts})
	a.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	a.Update(inventoryLoadedMsg{inv: inv, path: hosts})
	a.Update(playbooksLoadedMsg{pbs: []*core.Playbook{
		{Name: "site", Path: "/x/site.yml", Hosts: []string{"all"}, Tags: []string{"apt", "jinja"}},
		{Name: "a-very-long-playbook-name-that-does-not-fit", Path: "/a/very/long/path/that/does/not/fit/x.yml"},
	}})
	return a
}

// Every screen must fit every supported terminal exactly, without panicking.
func TestViewFitsTerminal(t *testing.T) {
	a := testApp(t)
	a.setLimit("web1,web2,web3,web4")
	a.extraVarsRaw = "a=b"
	a.pbPanel.SetExtraVars("a=b")
	a.SetDefaults(true, true)
	a.vaultPassword, a.sshExtraVars, a.retryHosts = "x", "y", []string{"db1"}
	a.statusMsg = strings.Repeat("long message ", 30)
	for i := 0; i < 60; i++ {
		a.logsPanel.AddLine(core.LogLine{Text: strings.Repeat("word ", i), Host: "web1"})
		a.statusPanel.UpdateHost(fmt.Sprintf("a-rather-long-host-name-%d", i), core.TaskStatus(i%6), "some task name that is long")
	}
	a.varsOverlay.Load("db1", a.inventory.EffectiveVars("db1", true))
	for _, w := range []int{1, minWidth - 1, minWidth, 60, 80, 99, 133, 200} {
		for _, h := range []int{1, minHeight - 1, minHeight, 24, 40, 70} {
			a.Update(tea.WindowSizeMsg{Width: w, Height: h})
			for mode := AppModeNormal; mode <= AppModeVars; mode++ {
				a.mode = mode
				for panel := core.PanelInventory; panel <= core.PanelLogs; panel++ {
					a.focused = panel
					a.updateFocus()
					view := a.View()
					if gw, gh := lipgloss.Width(view), lipgloss.Height(view); gw > w || gh > h {
						t.Fatalf("mode %d panel %d at %dx%d renders %dx%d", mode, panel, w, h, gw, gh)
					}
				}
			}
		}
	}
}

func TestRunFinishesWhileOverlayIsOpen(t *testing.T) {
	for mode := AppModeNormal; mode <= AppModeVars; mode++ {
		a := testApp(t)
		a.running = true
		a.mode = mode
		a.Update(runner.LogMsg{Line: core.LogLine{Text: "hello"}})
		a.Update(runner.RunFinishedMsg{})
		if a.running || len(a.logsPanel.Lines()) != 1 {
			t.Errorf("mode %d: running=%v lines=%d", mode, a.running, len(a.logsPanel.Lines()))
		}
	}
}

func TestLimitSelection(t *testing.T) {
	a := testApp(t)
	press(a, "/")
	typeText(a, "web2")
	press(a, "enter", "G", " ") // add web2
	press(a, "esc", "G", " ")   // drop the filter, add the last host
	if got := a.pbPanel.CurrentLimit(); got != "web2,db1" {
		t.Fatalf("limit = %q", got)
	}
	press(a, " ")
	if got := a.pbPanel.CurrentLimit(); got != "web2" {
		t.Fatalf("after removing db1: %q", got)
	}
	press(a, "esc")
	if got := a.pbPanel.CurrentLimit(); got != "" {
		t.Fatalf("esc must clear the limit, got %q", got)
	}
	press(a, "enter", "enter")
	if got := a.pbPanel.CurrentLimit(); got != "" {
		t.Fatalf("enter twice must toggle, got %q", got)
	}
}

func TestInputsAcceptAllCharacters(t *testing.T) {
	a := testApp(t)
	press(a, "!", "tab")
	typeText(a, "msg='a b' q")
	if got := a.adhocOverlay.argsInput.Value(); got != "msg='a b' q" {
		t.Errorf("ad-hoc args = %q", got)
	}
	press(a, "esc", "2", "t", "/")
	typeText(a, "jinja")
	press(a, "enter", " ")
	if got := a.tagsOverlay.SelectedTagsString(); got != "jinja" {
		t.Errorf("tags = %q", got)
	}
	press(a, "enter", "4", "/")
	typeText(a, "q V")
	if a.mode != AppModeNormal || !a.logsPanel.SearchActive() {
		t.Error("search input must swallow shortcuts")
	}
}

func TestPaletteRunsCommand(t *testing.T) {
	a := testApp(t)
	press(a, ":")
	typeText(a, "toggle --check")
	press(a, "enter")
	if !a.pbPanel.CheckMode() || a.mode != AppModeNormal || a.focused != core.PanelPlaybooks {
		t.Errorf("check=%v mode=%d focus=%d", a.pbPanel.CheckMode(), a.mode, a.focused)
	}
}

func TestQuitAsksDuringRun(t *testing.T) {
	a := testApp(t)
	if cmd := press(a, "q"); cmd == nil {
		t.Fatal("q must quit when idle")
	}
	canceled := false
	a.running, a.cancelRun = true, func() { canceled = true }
	press(a, "q", "n")
	if canceled || a.quitting {
		t.Fatal("n must keep the run going")
	}
	press(a, "ctrl+c", "y")
	if !canceled {
		t.Fatal("y must stop the run")
	}
	_, cmd := a.Update(runner.RunFinishedMsg{Canceled: true})
	if cmd == nil {
		t.Fatal("must quit after the run has stopped")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("expected QuitMsg")
	}
}

func TestProfileReplacesAllOptions(t *testing.T) {
	a := testApp(t)
	a.setLimit("db1")
	cmd := a.applyRunProfile(runprofiles.Profile{Name: "p", Playbook: "site", Inventory: "/missing"})
	if a.pbPanel.CurrentLimit() != "" {
		t.Error("the previous limit must not leak into the profile")
	}
	if cmd == nil {
		t.Fatal("a different inventory must be loaded")
	}
	a.Update(cmd())
	if len(a.inventory.Hosts) != 0 || !strings.Contains(a.statusMsg, "Inventory error") {
		t.Errorf("hosts=%d status=%q", len(a.inventory.Hosts), a.statusMsg)
	}
}

// fakeAnsible puts scripts on PATH that print their arguments.
func fakeAnsible(t *testing.T) {
	t.Helper()
	if os.PathSeparator != '/' {
		t.Skip("needs a POSIX shell")
	}
	bin := t.TempDir()
	script := "#!/bin/sh\necho \"args: $0 $*\"\necho 'fatal: [db1]: FAILED! => {}'\n" +
		"echo 'db1 : ok=1 changed=0 unreachable=0 failed=1 skipped=0'\nexit 2\n"
	for _, name := range []string{"ansible", "ansible-playbook"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
}

// recorder is a program model that forwards everything to the app and starts a
// run as its first command.
type recorder struct {
	*App
	start func() tea.Cmd
}

func (r recorder) Init() tea.Cmd { return r.start() }

// run drives a real tea.Program until the launched run has finished.
func run(t *testing.T, a *App, start func() tea.Cmd) string {
	t.Helper()
	p := tea.NewProgram(recorder{a, start}, tea.WithInput(nil), tea.WithoutRenderer())
	a.SetProgram(p)
	a.quitting = true // quit when the run is done
	timer := time.AfterFunc(20*time.Second, p.Kill)
	defer timer.Stop()
	if _, err := p.Run(); err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	for _, l := range a.logsPanel.Lines() {
		sb.WriteString(l.Text + "\n")
	}
	return sb.String()
}

func TestLaunchHistoryAndRetry(t *testing.T) {
	fakeAnsible(t)
	a := testApp(t)
	a.sshExtraVars, a.extraVarsRaw, a.vaultPassword = "ansible_user=ops", "x=1", "pw"
	a.pbPanel.SetExtraVars("x=1")

	out := run(t, a, func() tea.Cmd {
		return a.startAdHoc(core.AdHocOptions{Hosts: "db1", Module: "shell", Args: "uptime", Become: true})
	})
	for _, want := range []string{"/ansible db1 -m shell -a uptime --become", "-e ansible_user=ops", "--vault-password-file"} {
		if !strings.Contains(out, want) {
			t.Errorf("ad-hoc output lacks %q:\n%s", want, out)
		}
	}
	if a.vaultPasswordFile != "" {
		t.Error("vault password file not cleaned up")
	}

	recs, err := history.Load()
	if err != nil || len(recs) == 0 {
		t.Fatalf("history: %d records, %v", len(recs), err)
	}
	if out := run(t, a, func() tea.Cmd { return a.launch(*recs[0]) }); !strings.Contains(out, "/ansible db1 -m shell -a uptime --become") {
		t.Errorf("ad-hoc re-run from history:\n%s", out)
	}
	if got := strings.Join(a.retryHosts, ","); got != "db1" {
		t.Errorf("retry hosts = %q", got)
	}

	press(a, "R")
	if a.mode != AppModeConfirm || !strings.Contains(a.confirmText, "on db1?") {
		t.Errorf("retry: mode %d, %q", a.mode, a.confirmText)
	}
	press(a, "n")

	role := filepath.Join(a.config.WorkDir, "roles", "base")
	if err := os.MkdirAll(role, 0o755); err != nil {
		t.Fatal(err)
	}
	out = run(t, a, func() tea.Cmd {
		return a.launch(history.Record{Kind: "role", PlaybookName: "role:base", PlaybookPath: role, Limit: "web"})
	})
	if !strings.Contains(out, "--limit web") || a.tempPlaybook != "" {
		t.Errorf("role run (temp %q):\n%s", a.tempPlaybook, out)
	}
	if a.lastRecord.PlaybookPath != role {
		t.Errorf("role record must keep the role path, got %s", a.lastRecord.PlaybookPath)
	}
}

func TestGalaxyLoadKeepsInstallFormOpen(t *testing.T) {
	g := newGalaxyOverlay(100, 30)
	g.Load()
	g.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("i")})
	g.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("geer")})
	g.Update(galaxyLoadedMsg{})
	g.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("ling")})
	if g.mode != galaxyModeInstall || g.input.Value() != "geerling" {
		t.Fatalf("mode %v, input %q", g.mode, g.input.Value())
	}
}
