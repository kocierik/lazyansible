// Package ui contains the top-level Bubble Tea application model.
package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/kocierik/lazyansible/internal/core"
	"github.com/kocierik/lazyansible/internal/editor"
	"github.com/kocierik/lazyansible/internal/galaxy"
	"github.com/kocierik/lazyansible/internal/history"
	"github.com/kocierik/lazyansible/internal/inventory"
	"github.com/kocierik/lazyansible/internal/notify"
	"github.com/kocierik/lazyansible/internal/runner"
	"github.com/kocierik/lazyansible/internal/runprofiles"
	"github.com/kocierik/lazyansible/internal/ui/panels"
	"github.com/kocierik/lazyansible/internal/vault"
)

// version is set at build time via -ldflags "-X github.com/kocierik/lazyansible/internal/ui.version=x.y.z"
var version = ""

// Version returns the release version, or the module version for go install.
func Version() string {
	if version != "" {
		return "v" + strings.TrimPrefix(version, "v")
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}

// AppMode tracks which overlay (if any) is currently shown.
type AppMode int

const (
	AppModeNormal AppMode = iota
	AppModeAdHoc
	AppModeExtraVars
	AppModeTagsBrowser
	AppModeVault
	AppModeHistory
	AppModeRoles
	AppModeEnvSwitch
	AppModeSSHProfile
	AppModeHelp
	AppModeGalaxy
	AppModeRunProfiles
	AppModePlaybookViewer
	AppModeConfirm
	AppModePalette
	AppModeVars
)

// Config holds the launch-time configuration.
type Config struct {
	InventoryPath string
	PlaybookDir   string
	WorkDir       string
}

// App is the root Bubble Tea model.
type App struct {
	config    Config
	program   *tea.Program
	ctx       context.Context
	cancelRun context.CancelFunc

	width  int
	height int

	// Panel models.
	invPanel    *panels.InventoryPanel
	pbPanel     *panels.PlaybooksPanel
	statusPanel *panels.StatusPanel
	logsPanel   *panels.LogsPanel

	focused core.Panel
	mode    AppMode

	// v0.2 overlays.
	adhocOverlay     *AdHocOverlay
	extraVarsOverlay *ExtraVarsOverlay
	tagsOverlay      *TagsOverlay

	// v0.3 overlays.
	vaultOverlay   *VaultOverlay
	historyOverlay *HistoryOverlay

	// v0.4 overlays.
	rolesOverlay      *RolesOverlay
	envSwitchOverlay  *EnvSwitchOverlay
	sshProfileOverlay *SSHProfileOverlay

	// v0.6 overlays.
	galaxyOverlay      *GalaxyOverlay
	runProfilesOverlay *RunProfilesOverlay

	// v0.7 overlays.
	pbViewerOverlay *PlaybookViewerOverlay

	paletteOverlay *PaletteOverlay
	varsOverlay    *VarsOverlay
	helpOffset     int

	// Pending yes/no question (AppModeConfirm).
	confirmText string
	confirmYes  func() tea.Cmd

	// Run state.
	inventory    *core.Inventory
	playbooks    []*core.Playbook
	running      bool
	statusMsg    string
	extraVarsRaw string

	// v0.3 state.
	vaultPassword     string          // current vault password (cleared after run)
	vaultPasswordFile string          // temp file path (cleaned up after run)
	retryHosts        []string        // failed hosts from last run, for retry
	runRecord         *history.Record // in-progress record, saved on finish
	lastRecord        *history.Record // last started run, for retry and export
	runDone           chan struct{}   // closed when the ansible process is gone
	quitting          bool            // quit as soon as the run has stopped
	vaultFiles        bool            // the project contains vault-encrypted files

	// v0.4 state.
	sshExtraVars   string // applied SSH profile extra-vars
	tempPlaybook   string // temp role-runner playbook (cleaned up after run)
	logsFullscreen bool   // Z toggles logs to full height

	// v0.5 state.
	linting bool // ansible-lint run in progress

	// v0.7 state.
	notifyOnFinish bool // send desktop notification when run completes
}

// New creates a new App with the given configuration.
func New(cfg Config) *App {
	a := &App{
		config:  cfg,
		focused: core.PanelInventory,
		mode:    AppModeNormal,
		ctx:     context.Background(),
	}

	a.invPanel = panels.NewInventoryPanel(nil, 0, 0)
	a.pbPanel = panels.NewPlaybooksPanel(nil, 0, 0)
	a.statusPanel = panels.NewStatusPanel(0, 0)
	a.logsPanel = panels.NewLogsPanel(0, 0)

	a.adhocOverlay = newAdHocOverlay(0, 0)
	a.extraVarsOverlay = newExtraVarsOverlay(0, 0)
	a.tagsOverlay = newTagsOverlay(0, 0)
	a.vaultOverlay = newVaultOverlay(0, 0)
	a.historyOverlay = newHistoryOverlay(0, 0)
	a.rolesOverlay = newRolesOverlay(0, 0)
	a.envSwitchOverlay = newEnvSwitchOverlay(0, 0)
	a.sshProfileOverlay = newSSHProfileOverlay(0, 0)
	a.galaxyOverlay = newGalaxyOverlay(0, 0)
	a.runProfilesOverlay = newRunProfilesOverlay(0, 0)
	a.pbViewerOverlay = newPlaybookViewerOverlay(0, 0)
	a.paletteOverlay = newPaletteOverlay()
	a.varsOverlay = &VarsOverlay{}

	a.updateFocus()
	return a
}

func (a *App) SetProgram(p *tea.Program) { a.program = p }

// SetNotifyOnFinish enables desktop notifications at run completion.
func (a *App) SetNotifyOnFinish(v bool) { a.notifyOnFinish = v }

// SetDefaults pre-enables --check and --diff.
func (a *App) SetDefaults(check, diff bool) {
	a.pbPanel.SetCheckMode(check)
	a.pbPanel.SetDiffMode(diff)
}

// Shutdown stops a run that is still going and removes temp files. Call it after
// the Bubble Tea program has ended, however it ended.
func (a *App) Shutdown() {
	if a.cancelRun != nil {
		a.cancelRun()
	}
	if a.runDone != nil {
		select {
		case <-a.runDone:
		case <-time.After(10 * time.Second): // longer than the runner's own grace period
		}
	}
	a.cleanupVaultFile()
	a.cleanupTempPlaybook()
}

func (a *App) Init() tea.Cmd {
	return tea.Batch(
		loadInventoryCmd(a.config),
		loadPlaybooksCmd(a.config),
		a.scanVaultCmd(),
	)
}

// ─── Messages ────────────────────────────────────────────────────────────────

type inventoryLoadedMsg struct {
	inv  *core.Inventory
	path string // absolute path passed to ansible -i (set after auto-discovery)
	err  error  // the inventory could not be read; inv is empty
}
type playbooksLoadedMsg struct{ pbs []*core.Playbook }
type vaultScanDoneMsg struct{ files []string }
type tickMsg struct{}
type lintFinishedMsg struct{ exitCode int }
type exportDoneMsg struct {
	path string
	err  error
}
type errMsg struct{ err error }

// ─── Update ──────────────────────────────────────────────────────────────────

func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if sz, ok := msg.(tea.WindowSizeMsg); ok {
		a.width = sz.Width
		a.height = sz.Height
		a.resizePanels()
		return a, nil
	}

	if mouse, ok := msg.(tea.MouseMsg); ok {
		return a, a.handleMouse(mouse)
	}

	// Editor done: reload content and show status.
	if ed, ok := msg.(editor.DoneMsg); ok {
		if ed.Err != nil {
			a.statusMsg = "Editor error: " + ed.Err.Error()
		} else {
			// Reload the viewer if it's open and still shows the same file.
			a.pbViewerOverlay.Reload()
			a.statusMsg = fmt.Sprintf("Edited: %s", ed.Path)
		}
		return a, tea.Batch(loadInventoryCmd(a.config), loadPlaybooksCmd(a.config))
	}

	// Two-step open: resolved path → launch editor.
	if ep, ok := msg.(editorOpenPathMsg); ok {
		return a, editor.Open(ep.path)
	}

	if key, ok := msg.(tea.KeyMsg); ok {
		if a.mode != AppModeNormal {
			return a.updateOverlay(msg)
		}
		return a.updateNormalKeys(key)
	}

	// Results of background work must be handled whatever overlay is open.
	switch msg := msg.(type) {

	case inventoryLoadedMsg:
		a.inventory = msg.inv
		a.invPanel.SetInventory(msg.inv)
		if msg.path != "" {
			a.config.InventoryPath = msg.path
		}
		a.statusMsg = fmt.Sprintf("Inventory: %d hosts, %d groups", len(msg.inv.Hosts), len(msg.inv.Groups))
		if msg.err != nil {
			a.statusMsg = "Inventory error: " + msg.err.Error()
		}

	case playbooksLoadedMsg:
		a.playbooks = msg.pbs
		a.pbPanel.SetPlaybooks(msg.pbs)

	case vaultScanDoneMsg:
		a.vaultFiles = len(msg.files) > 0
		a.vaultOverlay.encryptedFiles = msg.files

	case tickMsg:
		if a.running {
			return a, tick() // redraws the elapsed time
		}

	case runner.LogMsg:
		a.logsPanel.AddLine(msg.Line)

	case runner.TaskMsg:
		a.statusPanel.SetTask(msg.Name)

	case runner.HostStatusMsg:
		a.statusPanel.UpdateHost(msg.Host, msg.Status, msg.Task)

	case runner.HostRecapMsg:
		a.statusPanel.SetRecap(msg.Host, msg.Counts)

	case runner.RunFinishedMsg:
		return a, a.handleRunFinished(msg)

	case lintFinishedMsg:
		a.linting = false
		a.cancelRun()
		if msg.exitCode == 0 {
			a.statusMsg = "ansible-lint: no issues found ✓"
		} else {
			a.statusMsg = fmt.Sprintf("ansible-lint: issues found (exit %d) — see logs", msg.exitCode)
		}
		if a.quitting {
			return a, tea.Quit
		}

	case exportDoneMsg:
		if msg.err != nil {
			a.statusMsg = "Export failed: " + msg.err.Error()
		} else {
			a.statusMsg = "Exported → " + msg.path
		}

	case panels.RunRequestMsg:
		return a, a.startRun(msg)

	case panels.HostSelectedMsg:
		a.logsPanel.SetHost(msg.Host)
		a.focused = core.PanelLogs
		a.updateFocus()
		a.statusMsg = "Showing " + msg.Host + " only — esc shows all"

	case galaxyLoadedMsg, galaxyInstallDoneMsg:
		return a, a.galaxyOverlay.Update(msg)

	case errMsg:
		a.statusMsg = "Error: " + msg.err.Error()

	default:
		if a.mode != AppModeNormal {
			return a.updateOverlay(msg) // e.g. cursor blink
		}
	}
	return a, nil
}

func tick() tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return tickMsg{} })
}

// ask opens a yes/no question; yes runs only when the user confirms.
func (a *App) ask(text string, yes func() tea.Cmd) {
	a.confirmText = text
	a.confirmYes = yes
	a.mode = AppModeConfirm
}

// quit leaves the program, asking first when that would stop a run.
func (a *App) quit() tea.Cmd {
	if !a.running && !a.linting {
		return tea.Quit
	}
	a.ask("A run is in progress. Stop it and quit?", func() tea.Cmd {
		a.quitting = true
		a.stopRun()
		return nil // handleRunFinished quits once ansible is gone
	})
	return nil
}

func (a *App) stopRun() {
	if (a.running || a.linting) && a.cancelRun != nil {
		a.cancelRun()
		a.statusMsg = "Stopping…"
	}
}

func (a *App) setLimit(limit string) {
	a.pbPanel.SetLimit(limit)
	a.invPanel.SetLimit(limit)
	if limit == "" {
		a.statusMsg = "Limit cleared"
	} else {
		a.statusMsg = "Limit → " + limit
	}
}

// inputActive reports whether the focused panel is taking text input.
func (a *App) inputActive() bool {
	switch a.focused {
	case core.PanelInventory:
		return a.invPanel.FilterActive()
	case core.PanelPlaybooks:
		return a.pbPanel.FilterActive()
	case core.PanelLogs:
		return a.logsPanel.SearchActive()
	}
	return false
}

func (a *App) updateNormalKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// While a filter or search is being typed, forward ALL keys to the panel so
	// that global shortcuts (q, V, etc.) don't fire.
	if a.inputActive() {
		return a, a.delegateToPanel(msg)
	}

	switch msg.String() {
	case "ctrl+c", "q":
		return a, a.quit()

	case "?":
		a.mode = AppModeHelp
		a.helpOffset = 0
		return a, nil

	case ":":
		a.paletteOverlay.Reset()
		a.mode = AppModePalette
		return a, nil

	case "esc":
		// Peel off one layer at a time: filter first, then the limit.
		switch {
		case a.focused == core.PanelLogs:
			return a, a.delegateToPanel(msg)
		case a.focused == core.PanelInventory && a.invPanel.ClearFilter():
		case a.focused == core.PanelPlaybooks && a.pbPanel.ClearFilter():
		case a.pbPanel.CurrentLimit() != "":
			a.setLimit("")
		}
		return a, nil

	case "S":
		if !a.running && !a.linting {
			a.statusMsg = "Nothing is running"
			return a, nil
		}
		a.ask("Stop the current run?", func() tea.Cmd { a.stopRun(); return nil })
		return a, nil

	case "v":
		if a.focused == core.PanelInventory && a.inventory != nil {
			if h := a.invPanel.SelectedHost(); h != "" {
				a.varsOverlay.Load(h, a.inventory.EffectiveVars(h, true))
				a.mode = AppModeVars
			} else if g := a.invPanel.SelectedGroup(); g != "" {
				a.varsOverlay.Load(g+" (group)", a.inventory.EffectiveVars(g, false))
				a.mode = AppModeVars
			}
		}
		return a, nil

	case "tab":
		a.cycleFocus(1)
		return a, nil
	case "shift+tab":
		a.cycleFocus(-1)
		return a, nil

	case "1":
		a.focused = core.PanelInventory
		a.updateFocus()
	case "2":
		a.focused = core.PanelPlaybooks
		a.updateFocus()
	case "3":
		a.focused = core.PanelStatus
		a.updateFocus()
	case "4":
		a.focused = core.PanelLogs
		a.updateFocus()

	case "ctrl+l":
		a.logsPanel.Clear()

	case "Z":
		a.logsFullscreen = !a.logsFullscreen
		a.resizePanels()

	case "!":
		target := ""
		if a.focused == core.PanelInventory {
			if h := a.invPanel.SelectedHost(); h != "" {
				target = h
			} else if g := a.invPanel.SelectedGroup(); g != "" {
				target = g
			}
		}
		if target == "" {
			target = a.pbPanel.CurrentLimit()
		}
		a.adhocOverlay.SetTarget(target, a.config.InventoryPath)
		a.mode = AppModeAdHoc
		return a, nil

	case "e":
		if a.focused == core.PanelPlaybooks {
			a.extraVarsOverlay.SetCurrent(a.extraVarsRaw)
			a.mode = AppModeExtraVars
			return a, nil
		}

	case "t":
		if a.focused == core.PanelPlaybooks {
			if pb := a.pbPanel.SelectedPlaybook(); pb != nil {
				a.tagsOverlay.SetTags(pb.Tags, a.pbPanel.SelectedTags())
				a.mode = AppModeTagsBrowser
				return a, nil
			}
		}

	// ── v0.3 overlays ─────────────────────────────────────────────────────

	case "V":
		a.vaultOverlay.Reset()
		a.mode = AppModeVault
		return a, nil

	case "H":
		a.historyOverlay.Reload()
		a.mode = AppModeHistory
		return a, nil

	case "R":
		switch {
		case a.running:
			a.statusMsg = "Cannot retry while a run is in progress"
		case len(a.retryHosts) == 0 || a.lastRecord == nil:
			a.statusMsg = "No failed hosts to retry"
		default:
			rec := *a.lastRecord
			rec.Limit = strings.Join(a.retryHosts, ",")
			a.ask(fmt.Sprintf("Run %s again on %s?", rec.PlaybookName, rec.Limit),
				func() tea.Cmd { return a.launch(rec) })
		}
		return a, nil

	// ── v0.4 overlays ─────────────────────────────────────────────────────

	case "O":
		// Role browser.
		rolesDir := filepath.Join(a.config.WorkDir, "roles")
		limit := a.pbPanel.CurrentLimit()
		a.rolesOverlay.Load(rolesDir, a.config.InventoryPath, limit)
		a.mode = AppModeRoles
		return a, nil

	case "N":
		// Environment / inventory switcher.
		a.envSwitchOverlay.Scan(a.config.WorkDir, a.config.InventoryPath)
		a.mode = AppModeEnvSwitch
		return a, nil

	case "P":
		// SSH profile manager.
		a.sshProfileOverlay.loadProfiles()
		a.mode = AppModeSSHProfile
		return a, nil

	case "L":
		// Ansible-lint on the selected playbook.
		if a.running || a.linting {
			a.statusMsg = "Cannot lint while a run is in progress"
			return a, nil
		}
		if pb := a.pbPanel.SelectedPlaybook(); pb != nil {
			if err := runner.CheckLintBinary(); err != nil {
				a.statusMsg = err.Error()
				return a, nil
			}
			a.linting = true
			a.logsPanel.Clear()
			a.statusMsg = fmt.Sprintf("Linting %s…", pb.Name)
			ctx, cancel := context.WithCancel(a.ctx)
			a.cancelRun = cancel
			done := make(chan struct{})
			a.runDone = done
			return a, func() tea.Msg {
				defer close(done)
				msg := runner.LintCmd(ctx, pb.Path, a.send)()
				if rf, ok := msg.(runner.RunFinishedMsg); ok {
					return lintFinishedMsg{exitCode: rf.ExitCode}
				}
				return lintFinishedMsg{exitCode: -1}
			}
		}
		a.statusMsg = "No playbook selected"

	case "X":
		// Export run summary as Markdown.
		lines := a.logsPanel.Lines()
		if len(lines) == 0 {
			a.statusMsg = "Nothing to export yet"
			return a, nil
		}
		rec := a.lastRecord
		workDir := a.config.WorkDir
		return a, func() tea.Msg {
			path, err := exportRunMarkdown(workDir, rec, lines)
			return exportDoneMsg{path: path, err: err}
		}

	// ── v0.7 features ─────────────────────────────────────────────────────

	case "I":
		// Live reload inventory + playbooks without restarting.
		a.statusMsg = "Reloading inventory and playbooks…"
		return a, tea.Batch(loadInventoryCmd(a.config), loadPlaybooksCmd(a.config))

	case " ":
		// Add the host to the run limit, or remove it.
		if host := a.invPanel.SelectedHost(); a.focused == core.PanelInventory && host != "" {
			var names []string
			found := false
			for _, n := range strings.Split(a.pbPanel.CurrentLimit(), ",") {
				if n == host {
					found = true
				} else if n != "" {
					names = append(names, n)
				}
			}
			if !found {
				names = append(names, host)
			}
			a.setLimit(strings.Join(names, ","))
			return a, nil
		}
		// Playbook viewer: show YAML source of selected playbook.
		if a.focused == core.PanelPlaybooks {
			if pb := a.pbPanel.SelectedPlaybook(); pb != nil {
				a.pbViewerOverlay.Load(pb.Name, pb.Path)
				a.mode = AppModePlaybookViewer
				return a, nil
			}
		}

	case "E":
		// Open selected playbook directly in $EDITOR (skip viewer overlay).
		if a.focused == core.PanelPlaybooks {
			if pb := a.pbPanel.SelectedPlaybook(); pb != nil {
				return a, editor.Open(pb.Path)
			}
		}
		// Also allow editing from inventory: open host_vars / group_vars file.
		if a.focused == core.PanelInventory {
			if host := a.invPanel.SelectedHost(); host != "" {
				return a, editorOpenVarsFile(inventoryBaseDir(a.config), "host_vars", host)
			} else if group := a.invPanel.SelectedGroup(); group != "" {
				return a, editorOpenVarsFile(inventoryBaseDir(a.config), "group_vars", group)
			}
		}

	// ── v0.6 overlays ─────────────────────────────────────────────────────

	case "A":
		// Ansible Galaxy browser.
		if err := checkGalaxyBinary(); err != nil {
			a.statusMsg = err.Error()
			return a, nil
		}
		a.mode = AppModeGalaxy
		return a, a.galaxyOverlay.Load()

	case "F":
		// Run profiles.
		a.runProfilesOverlay.reload()
		// Snapshot current state for save.
		pb := a.pbPanel.SelectedPlaybook()
		pbName := ""
		if pb != nil {
			pbName = pb.Name
		}
		a.runProfilesOverlay.SetSnapshot(
			pbName,
			a.pbPanel.CurrentLimit(),
			a.pbPanel.SelectedTags(),
			a.extraVarsRaw,
			a.pbPanel.CheckMode(),
			a.pbPanel.DiffMode(),
			a.config.InventoryPath,
		)
		a.mode = AppModeRunProfiles
		return a, nil

	case "enter":
		if a.focused == core.PanelInventory {
			name := a.invPanel.SelectedHost() + a.invPanel.SelectedGroup() // one of them is empty
			if name == a.pbPanel.CurrentLimit() {
				name = ""
			}
			a.setLimit(name)
			return a, nil
		}
	}

	return a, a.delegateToPanel(msg)
}

func (a *App) updateOverlay(msg tea.Msg) (tea.Model, tea.Cmd) {
	if key, ok := msg.(tea.KeyMsg); ok {
		switch {
		case a.mode == AppModeConfirm:
			a.mode = AppModeNormal
			if k := key.String(); k == "y" || k == "Y" || k == "enter" {
				return a, a.confirmYes()
			}
			return a, nil
		case key.String() == "ctrl+c":
			a.mode = AppModeNormal
			return a, a.quit()
		case key.String() == "esc" && !a.overlayTakesEsc():
			a.mode = AppModeNormal
			return a, nil
		}
	}

	if a.mode == AppModeHelp {
		if key, ok := msg.(tea.KeyMsg); ok {
			switch key.String() {
			case "j", "down":
				a.helpOffset++
			case "k", "up":
				a.helpOffset--
			default:
				a.mode = AppModeNormal
			}
		}
		return a, nil
	}

	// isEnter is true when the message is the Enter key — the only key that
	// overlays use to emit confirmation commands. evalCmd is called ONLY in
	// this case so that the blink-cursor command returned by textinput on
	// every regular keypress is never executed synchronously (it would block
	// ~530 ms and make typing feel laggy).
	isEnter := isEnterKey(msg)

	var cmd tea.Cmd
	switch a.mode {

	case AppModePalette:
		cmd = a.paletteOverlay.Update(msg)
		if isEnter && cmd != nil {
			if pr, ok := evalCmd(cmd).(PaletteRunMsg); ok {
				a.mode = AppModeNormal
				if pr.Binding.panel != anyPanel {
					a.focused = pr.Binding.panel
					a.updateFocus()
				}
				return a.updateNormalKeys(pr.Binding.keyMsg())
			}
		}

	case AppModeVars:
		cmd = a.varsOverlay.Update(msg)

	case AppModeAdHoc:
		cmd = a.adhocOverlay.Update(msg)
		if isEnter && cmd != nil {
			if result, ok := evalCmd(cmd).(AdHocRunMsg); ok {
				a.mode = AppModeNormal
				return a, a.startAdHoc(result.Opts)
			}
		}

	case AppModeExtraVars:
		cmd = a.extraVarsOverlay.Update(msg)
		if isEnter && cmd != nil {
			if ev, ok := evalCmd(cmd).(ExtraVarsConfirmedMsg); ok {
				a.extraVarsRaw = ev.Raw
				a.pbPanel.SetExtraVars(ev.Raw)
				if ev.Raw != "" {
					a.statusMsg = "Extra vars: " + ev.Raw
				} else {
					a.statusMsg = "Extra vars cleared"
				}
				a.mode = AppModeNormal
				return a, nil
			}
		}

	case AppModeTagsBrowser:
		cmd = a.tagsOverlay.Update(msg)
		if isEnter && cmd != nil {
			if tc, ok := evalCmd(cmd).(TagsConfirmedMsg); ok {
				a.pbPanel.SetActiveTags(tc.Tags)
				if tc.Tags != "" {
					a.statusMsg = "Tags → " + tc.Tags
				} else {
					a.statusMsg = "Tags cleared"
				}
				a.mode = AppModeNormal
				return a, nil
			}
		}

	case AppModeVault:
		cmd = a.vaultOverlay.Update(msg)
		if isEnter && cmd != nil {
			if vp, ok := evalCmd(cmd).(VaultPasswordMsg); ok {
				a.vaultPassword = vp.Password
				if vp.Password != "" {
					a.statusMsg = "Vault password set (will be used on next run)"
				} else {
					a.statusMsg = "Vault password cleared"
				}
				a.mode = AppModeNormal
				return a, nil
			}
		}

	case AppModeHistory:
		// History is a pure list — no textinput, evalCmd is safe on all keys.
		cmd = a.historyOverlay.Update(msg)
		if cmd != nil {
			if hr, ok := evalCmd(cmd).(HistoryRunMsg); ok {
				a.mode = AppModeNormal
				return a, a.launch(*hr.Record)
			}
		}

	case AppModeRoles:
		cmd = a.rolesOverlay.Update(msg)
		if cmd != nil {
			if rr, ok := evalCmd(cmd).(RoleRunMsg); ok {
				target := rr.Limit
				if target == "" {
					target = "ALL hosts"
				}
				a.ask(fmt.Sprintf("Run role %s on %s?", rr.RoleName, target), func() tea.Cmd {
					return a.launch(history.Record{
						Kind: "role", PlaybookName: "role:" + rr.RoleName, PlaybookPath: rr.RolePath,
						Inventory: rr.Inventory, Limit: rr.Limit,
					})
				})
				return a, nil
			}
		}

	case AppModeEnvSwitch:
		cmd = a.envSwitchOverlay.Update(msg)
		if cmd != nil {
			if es, ok := evalCmd(cmd).(EnvSwitchMsg); ok {
				a.mode = AppModeNormal
				return a, a.switchInventory(es.Path)
			}
		}

	case AppModeSSHProfile:
		cmd = a.sshProfileOverlay.Update(msg)
		// SSHProfile has a form with textinputs; only eval on Enter.
		if isEnter && cmd != nil {
			if sp, ok := evalCmd(cmd).(SSHProfileAppliedMsg); ok {
				if sp.ExtraVars == a.sshExtraVars {
					sp.ExtraVars = "" // applying the active profile again turns it off
				}
				a.sshExtraVars = sp.ExtraVars
				if sp.ExtraVars != "" {
					a.statusMsg = "SSH profile applied"
				} else {
					a.statusMsg = "SSH profile cleared"
				}
				a.mode = AppModeNormal
				return a, nil
			}
		}

	case AppModeGalaxy:
		// Galaxy overlay emits async commands (load/install) — returned as-is.
		cmd = a.galaxyOverlay.Update(msg)

	case AppModeRunProfiles:
		cmd = a.runProfilesOverlay.Update(msg)
		if isEnter && cmd != nil {
			if rp, ok := evalCmd(cmd).(RunProfileLoadMsg); ok {
				a.mode = AppModeNormal
				return a, a.applyRunProfile(rp.Profile)
			}
		}

	case AppModePlaybookViewer:
		// Viewer has no textinput; evalCmd is safe on all keys.
		cmd = a.pbViewerOverlay.Update(msg)
		if cmd != nil {
			if _, ok := evalCmd(cmd).(pbViewerCloseMsg); ok {
				a.mode = AppModeNormal
				return a, nil
			}
		}
	}

	return a, cmd
}

// overlayTakesEsc reports whether esc should close a form or filter inside the
// overlay rather than the overlay itself.
func (a *App) overlayTakesEsc() bool {
	switch a.mode {
	case AppModeSSHProfile:
		return a.sshProfileOverlay.mode == sshFormAdd
	case AppModeRunProfiles:
		return a.runProfilesOverlay.mode == rpModeSave
	case AppModeGalaxy:
		g := a.galaxyOverlay
		return g.mode != galaxyModeList || g.filterActive || g.filterQuery != ""
	case AppModeRoles:
		return a.rolesOverlay.filtering
	case AppModeTagsBrowser:
		return a.tagsOverlay.filtering
	}
	return false
}

// isEnterKey reports whether msg is a key-press of Enter.
func isEnterKey(msg tea.Msg) bool {
	k, ok := msg.(tea.KeyMsg)
	return ok && k.String() == "enter"
}

// evalCmd executes a Cmd synchronously and returns the Msg.
// Only call this when you are certain the command returns immediately
// (e.g. overlay confirmation commands triggered by Enter).
func evalCmd(cmd tea.Cmd) tea.Msg {
	if cmd == nil {
		return nil
	}
	return cmd()
}

func (a *App) delegateToPanel(msg tea.Msg) tea.Cmd {
	switch a.focused {
	case core.PanelInventory:
		return a.invPanel.Update(msg)
	case core.PanelPlaybooks:
		return a.pbPanel.Update(msg)
	case core.PanelStatus:
		return a.statusPanel.Update(msg)
	case core.PanelLogs:
		return a.logsPanel.Update(msg)
	}
	return nil
}

// ─── View ─────────────────────────────────────────────────────────────────────

func (a *App) View() string {
	if a.width == 0 {
		return "Initializing…"
	}

	if a.width < minWidth || a.height < minHeight {
		return truncateStr(fmt.Sprintf("Terminal too small: need %dx%d", minWidth, minHeight), a.width)
	}

	switch a.mode {
	case AppModeHelp:
		return a.renderOverlay(a.helpContent())
	case AppModeConfirm:
		return a.renderOverlay(overlayBoxStyle.Width(min(a.width-4, 60)).Render(
			a.confirmText + "\n\n" + overlayActiveInputStyle.Render("[y/enter] yes") +
				overlayHintStyle.Render("   [any other key] no")))
	case AppModePalette:
		return a.renderOverlay(a.paletteOverlay.View())
	case AppModeVars:
		return a.renderOverlay(a.varsOverlay.View())
	case AppModeAdHoc:
		return a.renderOverlay(a.adhocOverlay.View())
	case AppModeExtraVars:
		return a.renderOverlay(a.extraVarsOverlay.View())
	case AppModeTagsBrowser:
		return a.renderOverlay(a.tagsOverlay.View())
	case AppModeVault:
		return a.renderOverlay(a.vaultOverlay.View())
	case AppModeHistory:
		return a.renderOverlay(a.historyOverlay.View())
	case AppModeRoles:
		return a.renderOverlay(a.rolesOverlay.View())
	case AppModeEnvSwitch:
		return a.renderOverlay(a.envSwitchOverlay.View())
	case AppModeSSHProfile:
		return a.renderOverlay(a.sshProfileOverlay.View())
	case AppModeGalaxy:
		return a.renderOverlay(a.galaxyOverlay.View())
	case AppModeRunProfiles:
		return a.renderOverlay(a.runProfilesOverlay.View())
	case AppModePlaybookViewer:
		return a.renderOverlay(a.pbViewerOverlay.View())
	}

	return a.baseView()
}

// Smallest terminal the layout supports.
const (
	minWidth  = 50
	minHeight = 16
)

// layout returns the height of the top row and the widths of its three panels.
func (a *App) layout() (topH, invW, pbW, statusW int) {
	topH = max(8, min((a.height-2)*2/5, 20))
	invW = a.width * 3 / 10
	pbW = a.width * 3 / 10
	return topH, invW, pbW, a.width - invW - pbW
}

func (a *App) baseView() string {
	// header(1) + topRow(topH) + logs(rest) + statusBar(1) = a.height
	available := a.height - 2
	header, statusBar := a.renderHeader(), a.renderStatusBar()

	if a.logsFullscreen {
		logs := a.wrapPanel(a.logsPanel.View(), a.width, available, true, "[4] Logs")
		return forceHeight(header+"\n"+logs+"\n"+statusBar, a.height)
	}

	topH, invW, pbW, statusW := a.layout()
	topRow := lipgloss.JoinHorizontal(lipgloss.Top,
		a.wrapPanel(a.invPanel.View(), invW, topH, a.focused == core.PanelInventory, "[1] Inventory"),
		a.wrapPanel(a.pbPanel.View(), pbW, topH, a.focused == core.PanelPlaybooks, "[2] Playbooks"),
		a.wrapPanel(a.statusPanel.View(), statusW, topH, a.focused == core.PanelStatus, "[3] Status"))
	logs := a.wrapPanel(a.logsPanel.View(), a.width, available-topH, a.focused == core.PanelLogs, "[4] Logs")

	// Guarantee exactly a.height rows so alt-screen never scrolls.
	return forceHeight(header+"\n"+topRow+"\n"+logs+"\n"+statusBar, a.height)
}

func (a *App) renderOverlay(content string) string {
	return lipgloss.NewStyle().MaxWidth(a.width).MaxHeight(a.height).Render(
		lipgloss.Place(a.width, a.height, lipgloss.Center, lipgloss.Center, content))
}

// wrapPanel wraps content in a bordered panel box of exactly w×h terminal cells.
// title is injected into the top border line (e.g. "╭─ Inventory ───╮").
func (a *App) wrapPanel(content string, w, h int, focused bool, title string) string {
	// lipgloss widths include the padding but not the border.
	style := panelStyle
	if focused {
		style = panelFocusedStyle
	}
	rendered := style.Width(w - 2).Height(h - 2).MaxHeight(h).Render(clipLines(content, h-2))

	// Inject the panel title into the top border line.
	if title != "" {
		rendered = injectBorderTitle(rendered, title, focused)
	}
	return rendered
}

// injectBorderTitle replaces the start of the top border dash-run with the title text.
// Input:  ╭──────────────────────────────╮
// Output: ╭─ Inventory ─────────────────╮
func injectBorderTitle(box, title string, focused bool) string {
	lines := strings.SplitN(box, "\n", 2)
	if len(lines) == 0 {
		return box
	}
	topLine := lines[0]

	// Strip ANSI codes to measure and find the dash run.
	plain := stripANSI(topLine)
	// The rounded top border starts with ╭ (3 bytes) followed by ─ runes.
	// We want to replace "╭─" with "╭─ Title ─".
	titleText := " " + title + " "

	// Find position of first ─ in the plain string.
	dashStart := strings.Index(plain, "─")
	if dashStart < 0 {
		return box // not a bordered box we recognise
	}

	// Build the replacement top line by working on the visual plain text,
	// then re-applying the border colour.
	var titleStyled string
	if focused {
		titleStyled = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#7C3AED")).Bold(true).Render(titleText)
	} else {
		titleStyled = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#4B5563")).Render(titleText)
	}

	// The corner ╭ in the plain string is 3 bytes wide (UTF-8).
	// Replace "╭─" with "╭─<titleStyled>".
	// We need the total visual width to stay the same, so we count how many
	// dashes the title consumes and remove them from the plain run.
	titleVisualW := lipgloss.Width(titleStyled)
	// Count how many ─ runes are in the original plain top border.
	totalDashes := strings.Count(plain, "─")
	// We emit: ╭ + ─ (1 explicit) + titleStyled + remainingDashes + ╮
	// To match original width (corners + totalDashes) we need:
	//   1 + 1 + titleVisualW + remainingDashes + 1 == 2 + totalDashes
	//   remainingDashes = totalDashes - titleVisualW - 1
	remainingDashes := totalDashes - titleVisualW - 1
	if remainingDashes < 1 {
		// Title too wide to fit; skip injection.
		return box
	}

	// Rebuild the border colour.
	borderColor := colorBorder
	if focused {
		borderColor = colorBorderFocus
	}
	cornerStyle := lipgloss.NewStyle().Foreground(borderColor)
	dashStyle := lipgloss.NewStyle().Foreground(borderColor)

	newTop := cornerStyle.Render("╭") +
		dashStyle.Render("─") +
		titleStyled +
		dashStyle.Render(strings.Repeat("─", remainingDashes)) +
		cornerStyle.Render("╮")

	if len(lines) == 1 {
		return newTop
	}
	return newTop + "\n" + lines[1]
}

// stripANSI removes ANSI escape sequences from s.
func stripANSI(s string) string {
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

// clipLines truncates s to at most maxLines newline-separated lines.
func clipLines(s string, maxLines int) string {
	if maxLines <= 0 {
		return ""
	}
	count := 0
	for i, ch := range s {
		if ch == '\n' {
			count++
			if count >= maxLines {
				return s[:i]
			}
		}
	}
	return s
}

// forceHeight ensures the view string is EXACTLY h terminal rows.
//
// It always preserves the first line (header) and the last line (status bar).
// Any surplus lines are trimmed from the end of the middle section (logs).
// Any shortage is padded with empty lines before the status bar.
// This is the only reliable guard against Bubble Tea alt-screen scroll-off.
func forceHeight(view string, h int) string {
	if h <= 0 {
		return view
	}
	lines := strings.Split(view, "\n")
	// Strip a single trailing empty element produced by a final "\n".
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}

	switch {
	case len(lines) == h:
		return strings.Join(lines, "\n")

	case len(lines) > h:
		// Too tall: remove excess lines from the bottom of the middle section
		// so that the header (lines[0]) and status bar (lines[last]) are kept.
		excess := len(lines) - h
		header := lines[0]
		statusBar := lines[len(lines)-1]
		middle := lines[1 : len(lines)-1]
		if excess >= len(middle) {
			middle = nil
		} else {
			middle = middle[:len(middle)-excess]
		}
		out := make([]string, 0, h)
		out = append(out, header)
		out = append(out, middle...)
		out = append(out, statusBar)
		return strings.Join(out, "\n")

	default:
		// Too short: pad with blank lines before the status bar.
		diff := h - len(lines)
		statusBar := lines[len(lines)-1]
		lines = lines[:len(lines)-1]
		for i := 0; i < diff; i++ {
			lines = append(lines, "")
		}
		lines = append(lines, statusBar)
		return strings.Join(lines, "\n")
	}
}

func (a *App) renderHeader() string {
	// ── Style atoms ───────────────────────────────────────────────────────
	logoStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color("#06B6D4")).Bold(true)
	verStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color("#334155"))
	badgeMuted := lipgloss.NewStyle().
		Foreground(lipgloss.Color("#94A3B8"))

	// ── Logo section ──────────────────────────────────────────────────────
	logo := logoStyle.Render("⚡ lazyansible") +
		verStyle.Render(" "+Version())

	// ── State badges ──────────────────────────────────────────────────────
	var badges []string
	if a.vaultPassword != "" {
		badges = append(badges, lipgloss.NewStyle().
			Foreground(lipgloss.Color("#F59E0B")).Bold(true).
			Background(lipgloss.Color("#1C1A0E")).
			Padding(0, 1).Render("🔐 vault"))
	} else if a.vaultFiles {
		badges = append(badges, lipgloss.NewStyle().
			Foreground(lipgloss.Color("#F59E0B")).Render("vault locked: V"))
	}
	if a.sshExtraVars != "" {
		badges = append(badges, lipgloss.NewStyle().
			Foreground(lipgloss.Color("#22C55E")).Bold(true).
			Background(lipgloss.Color("#0A1A0E")).
			Padding(0, 1).Render("🔑 ssh"))
	}
	if len(a.retryHosts) > 0 {
		badges = append(badges, lipgloss.NewStyle().
			Foreground(lipgloss.Color("#EF4444")).Bold(true).
			Background(lipgloss.Color("#1A0A0A")).
			Padding(0, 1).Render(fmt.Sprintf("↺ %d failed", len(a.retryHosts))))
	}
	if a.running {
		badges = append(badges, lipgloss.NewStyle().
			Foreground(lipgloss.Color("#111827")).Bold(true).
			Background(lipgloss.Color("#06B6D4")).
			Padding(0, 1).Render("▶ RUNNING"))
	} else if a.linting {
		badges = append(badges, lipgloss.NewStyle().
			Foreground(lipgloss.Color("#111827")).Bold(true).
			Background(lipgloss.Color("#F59E0B")).
			Padding(0, 1).Render("⚑ LINTING"))
	}
	badgeStr := ""
	if len(badges) > 0 {
		badgeStr = "  " + strings.Join(badges, " ")
	}

	left := logo + badgeStr

	// ── Run context (right-aligned) ───────────────────────────────────────
	var context []string
	if a.config.InventoryPath != "" {
		context = append(context, inventoryDisplayName(a.config.InventoryPath, a.config.WorkDir))
	}
	if limit := a.pbPanel.CurrentLimit(); limit != "" {
		context = append(context, "limit "+limit)
	}
	room := a.width - 4 - lipgloss.Width(left)
	right := badgeMuted.Render(truncateStr(strings.Join(context, " · "), room))
	gap := max(1, a.width-2-lipgloss.Width(left)-lipgloss.Width(right))

	return headerStyle.Width(a.width).Padding(0, 1).MaxHeight(1).
		Render(left + strings.Repeat(" ", gap) + right)
}

func (a *App) renderStatusBar() string {
	// ── Styles ────────────────────────────────────────────────────────────
	keyStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color("#111827")).
		Background(lipgloss.Color("#6B7280")).
		Bold(true).
		Padding(0, 1)
	descStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color("#9CA3AF"))
	sepStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color("#374151"))
	msgStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color("#D1D5DB"))

	pill := func(k, d string) string {
		return keyStyle.Render(k) + descStyle.Render(" "+d)
	}
	sep := sepStyle.Render("  │  ")

	// ── Context-specific groups ───────────────────────────────────────────
	var contextGroup []string
	switch a.focused {
	case core.PanelInventory:
		contextGroup = []string{
			pill("enter", "set limit"),
			pill("space", "add host"),
			pill("/", "filter"),
			pill("v", "vars"),
			pill("!", "ad-hoc"),
			pill("N", "env"),
		}
	case core.PanelPlaybooks:
		checkMark := ""
		if a.pbPanel.CheckMode() {
			checkMark = "✓"
		}
		diffMark := ""
		if a.pbPanel.DiffMode() {
			diffMark = "✓"
		}
		contextGroup = []string{
			pill("r", "run"),
			pill("c", "check"+checkMark),
			pill("d", "diff"+diffMark),
			pill("t", "tags"),
			pill("/", "filter"),
			pill("space", "view"),
			pill("E", "edit"),
			pill("F", "profiles"),
		}
	case core.PanelLogs:
		zoom := "fullscreen"
		if a.logsFullscreen {
			zoom = "normal"
		}
		contextGroup = []string{
			pill("/", "search"),
			pill("f", "filter"),
			pill("Z", zoom),
			pill("w", "wrap"),
			pill("T", "time"),
			pill("X", "export"),
		}
	case core.PanelStatus:
		contextGroup = []string{
			pill("enter", "host logs"),
		}
		if len(a.retryHosts) > 0 {
			contextGroup = append(contextGroup, pill("R", "retry"))
		}
	}

	if a.running || a.linting {
		contextGroup = append([]string{pill("S", "stop")}, contextGroup...)
	}
	globalGroup := []string{pill(":", "commands"), pill("?", "help"), pill("q", "quit")}

	// Keep the global keys and the message (up to half the width); drop the
	// context keys that do not fit.
	hints := strings.Join(globalGroup, "  ")
	used := lipgloss.Width(hints) + lipgloss.Width(sep) + min(lipgloss.Width(a.statusMsg)+1, a.width/2)
	fit := 0
	for ; fit < len(contextGroup); fit++ {
		used += lipgloss.Width(contextGroup[fit]) + 2
		if used > a.width {
			break
		}
	}
	if fit > 0 {
		hints = strings.Join(contextGroup[:fit], "  ") + sep + hints
	}

	msg := msgStyle.Render(truncateStr(a.statusMsg, a.width-lipgloss.Width(hints)-2))
	gap := max(1, a.width-lipgloss.Width(msg)-lipgloss.Width(hints))
	return lipgloss.NewStyle().
		Background(lipgloss.Color("#111827")).
		MaxWidth(a.width).MaxHeight(1).
		Render(msg + strings.Repeat(" ", gap) + hints)
}

// ─── Helpers ─────────────────────────────────────────────────────────────────

// inventoryBaseDir returns the directory containing the inventory file,
// or the working directory if no inventory is configured.
func inventoryBaseDir(cfg Config) string {
	if cfg.InventoryPath != "" {
		return filepath.Dir(cfg.InventoryPath)
	}
	return cfg.WorkDir
}

// editorOpenVarsFile finds or creates a vars file then opens it in $EDITOR.
func editorOpenVarsFile(baseDir, subdir, entityName string) tea.Cmd {
	return func() tea.Msg {
		path, err := editor.FindOrCreate(baseDir, subdir, entityName)
		if err != nil {
			return editor.DoneMsg{Err: err}
		}
		// We must run tea.ExecProcess synchronously via a Cmd.
		// Return an openEditorCmd so app can dispatch it as a tea.Cmd.
		return editorOpenPathMsg{path: path}
	}
}

// editorOpenPathMsg carries a path that should be opened in the editor.
type editorOpenPathMsg struct{ path string }

// handleMouse focuses and selects on click and scrolls on wheel. All other mouse
// events are dropped so that moving the mouse never causes work.
func (a *App) handleMouse(m tea.MouseMsg) tea.Cmd {
	if m.Action != tea.MouseActionPress {
		return nil
	}
	var wheel tea.KeyMsg
	switch m.Button {
	case tea.MouseButtonLeft:
	case tea.MouseButtonWheelUp:
		wheel = tea.KeyMsg{Type: tea.KeyUp}
	case tea.MouseButtonWheelDown:
		wheel = tea.KeyMsg{Type: tea.KeyDown}
	default:
		return nil
	}
	scroll := m.Button != tea.MouseButtonLeft

	if a.mode != AppModeNormal {
		if scroll && a.mode != AppModeConfirm {
			_, cmd := a.updateOverlay(wheel)
			return cmd
		}
		return nil
	}
	if m.Y < 1 || m.Y >= a.height-1 || a.inputActive() {
		return nil // header, status bar, or typing
	}

	topH, invW, pbW, _ := a.layout()
	row := m.Y - 2 // header and top border
	switch {
	case a.logsFullscreen || m.Y > topH:
		a.focused = core.PanelLogs
	case m.X < invW:
		a.focused = core.PanelInventory
		if !scroll {
			a.invPanel.ClickRow(row)
		}
	case m.X < invW+pbW:
		a.focused = core.PanelPlaybooks
		if !scroll {
			a.pbPanel.ClickRow(row)
		}
	default:
		a.focused = core.PanelStatus
		if !scroll {
			a.statusPanel.ClickRow(row)
		}
	}
	a.updateFocus()
	if !scroll {
		return nil
	}
	if a.focused == core.PanelLogs {
		a.logsPanel.Update(wheel)
		a.logsPanel.Update(wheel)
	}
	return a.delegateToPanel(wheel)
}

func (a *App) cycleFocus(dir int) {
	order := []core.Panel{
		core.PanelInventory,
		core.PanelPlaybooks,
		core.PanelStatus,
		core.PanelLogs,
	}
	idx := 0
	for i, p := range order {
		if p == a.focused {
			idx = i
			break
		}
	}
	a.focused = order[(idx+dir+len(order))%len(order)]
	a.updateFocus()
}

func (a *App) updateFocus() {
	a.invPanel.SetFocused(a.focused == core.PanelInventory)
	a.pbPanel.SetFocused(a.focused == core.PanelPlaybooks)
	a.statusPanel.SetFocused(a.focused == core.PanelStatus)
	a.logsPanel.SetFocused(a.focused == core.PanelLogs)
}

func (a *App) resizePanels() {
	topH, invW, pbW, statusW := a.layout()
	logsH := a.height - 2 - topH
	if a.logsFullscreen {
		logsH = a.height - 2
	}
	a.invPanel.SetSize(invW-4, topH-2)
	a.pbPanel.SetSize(pbW-4, topH-2)
	a.statusPanel.SetSize(statusW-4, topH-2)
	a.logsPanel.SetSize(a.width-4, logsH-2)

	a.paletteOverlay.width, a.paletteOverlay.height = a.width, a.height
	a.varsOverlay.width, a.varsOverlay.height = a.width, a.height
	a.adhocOverlay.width = a.width
	a.adhocOverlay.height = a.height
	a.extraVarsOverlay.width = a.width
	a.extraVarsOverlay.height = a.height
	a.tagsOverlay.width = a.width
	a.tagsOverlay.height = a.height
	a.vaultOverlay.width = a.width
	a.vaultOverlay.height = a.height
	a.historyOverlay.width = a.width
	a.historyOverlay.height = a.height
	a.rolesOverlay.width = a.width
	a.rolesOverlay.height = a.height
	a.envSwitchOverlay.width = a.width
	a.envSwitchOverlay.height = a.height
	a.sshProfileOverlay.width = a.width
	a.sshProfileOverlay.height = a.height
	a.galaxyOverlay.width = a.width
	a.galaxyOverlay.height = a.height
	a.runProfilesOverlay.width = a.width
	a.runProfilesOverlay.height = a.height
	a.pbViewerOverlay.width = a.width
	a.pbViewerOverlay.height = a.height
}

// ─── Run lifecycle ────────────────────────────────────────────────────────────

func (a *App) send(m tea.Msg) {
	if a.program != nil {
		a.program.Send(m)
	}
}

func (a *App) startRun(req panels.RunRequestMsg) tea.Cmd {
	return a.launch(history.Record{
		Kind:         "playbook",
		PlaybookName: req.Playbook.Name,
		PlaybookPath: req.Playbook.Path,
		Inventory:    a.config.InventoryPath,
		Limit:        req.Limit,
		Tags:         req.Tags,
		ExtraVars:    a.extraVarsRaw,
		CheckMode:    req.Check,
		DiffMode:     req.Diff,
	})
}

func (a *App) startAdHoc(opts core.AdHocOptions) tea.Cmd {
	return a.launch(history.Record{
		Kind:         "adhoc",
		PlaybookName: opts.Module,
		Inventory:    opts.Inventory,
		Limit:        opts.Hosts,
		Module:       opts.Module,
		Args:         opts.Args,
		Become:       opts.Become,
	})
}

// launch starts the run a record describes. New runs, history re-runs and
// retries all go through here, so they all get the vault password and SSH
// profile that are active now.
func (a *App) launch(rec history.Record) tea.Cmd {
	if a.running || a.linting {
		a.statusMsg = "A run is already in progress"
		return nil
	}
	check := runner.CheckBinary
	if rec.Kind == "adhoc" {
		check = runner.CheckAdHocBinary
	}
	if err := check(); err != nil {
		a.statusMsg = err.Error()
		return nil
	}

	playbook := rec.PlaybookPath
	var env []string
	if rec.Kind == "role" {
		if st, err := os.Stat(rec.PlaybookPath); err != nil || !st.IsDir() {
			a.statusMsg = "Role not found: " + rec.PlaybookPath
			return nil
		}
		roleName := strings.TrimPrefix(rec.PlaybookName, "role:")
		tmp, err := GenerateTempPlaybook(roleName, rec.Limit)
		if err != nil {
			a.statusMsg = "Failed to create temp playbook: " + err.Error()
			return nil
		}
		a.tempPlaybook, playbook = tmp, tmp
		env = []string{"ANSIBLE_ROLES_PATH=" + rolesPath(filepath.Dir(rec.PlaybookPath))}
	}
	if a.vaultPassword != "" {
		f, err := vault.WriteTempPassword(a.vaultPassword)
		a.vaultPasswordFile = f
		if err != nil {
			a.cleanupVaultFile()
			a.cleanupTempPlaybook()
			a.statusMsg = "Could not store the vault password: " + err.Error()
			return nil
		}
	}

	rec.ID = fmt.Sprintf("%d", time.Now().UnixNano())
	rec.StartTime, rec.EndTime = time.Now(), time.Time{}
	rec.ExitCode, rec.Canceled, rec.HostStats = 0, false, nil
	a.runRecord, a.lastRecord = &rec, &rec

	a.running = true
	a.retryHosts = nil
	a.statusPanel.Reset()
	a.statusPanel.SetRunning(true)
	a.logsPanel.Clear()
	a.statusMsg = fmt.Sprintf("Running %s…", rec.PlaybookName)

	ctx, cancel := context.WithCancel(a.ctx)
	a.cancelRun = cancel

	// Explicit extra-vars come last so that they win over the SSH profile.
	extraVars := []string{a.sshExtraVars, rec.ExtraVars}
	var run tea.Cmd
	var command string
	if rec.Kind == "adhoc" {
		opts := core.AdHocOptions{
			Hosts: rec.Limit, Inventory: rec.Inventory, Module: rec.Module, Args: rec.Args,
			Become: rec.Become, ExtraVars: extraVars, VaultPasswordFile: a.vaultPasswordFile,
		}
		command, run = runner.BuildAdHocCommand(opts), runner.AdHocStreamCmd(ctx, opts, a.send)
	} else {
		opts := core.RunOptions{
			Playbook: playbook, Inventory: rec.Inventory, Limit: rec.Limit, Tags: rec.Tags,
			CheckMode: rec.CheckMode, DiffMode: rec.DiffMode, ExtraVars: extraVars,
			VaultPasswordFile: a.vaultPasswordFile, Env: env,
		}
		command, run = runner.BuildPlaybookCommand(opts), runner.StreamCmd(ctx, opts, a.send)
	}

	// Echo the full command so the user always knows exactly what is executed.
	a.logsPanel.AddLine(core.LogLine{Text: "$ " + command, Level: core.LogLevelCommand, Timestamp: time.Now()})

	done := make(chan struct{})
	a.runDone = done
	return tea.Batch(tick(), func() tea.Msg {
		defer close(done)
		return run()
	})
}

func (a *App) handleRunFinished(msg runner.RunFinishedMsg) tea.Cmd {
	a.running = false
	a.statusPanel.SetRunning(false)
	if a.cancelRun != nil {
		a.cancelRun()
	}
	a.cleanupVaultFile()
	a.cleanupTempPlaybook()

	// Collect failed hosts for retry.
	a.retryHosts = a.statusPanel.FailedHosts()

	// Persist history.
	name := "playbook"
	var saveErr error
	if a.runRecord != nil {
		name = a.runRecord.PlaybookName
		a.runRecord.EndTime = time.Now()
		a.runRecord.ExitCode = msg.ExitCode
		a.runRecord.HostStats = a.statusPanel.HostStatsMap()
		a.runRecord.Canceled = msg.Canceled
		saveErr = history.Save(a.runRecord)
		a.runRecord = nil
	}

	if a.quitting {
		return tea.Quit
	}
	if msg.Canceled {
		a.statusMsg = "Run stopped"
	} else if msg.Err != nil {
		a.statusMsg = "Run error: " + msg.Err.Error()
	} else if msg.ExitCode == 0 {
		a.statusMsg = "Completed successfully ✓"
	} else {
		failStr := ""
		if len(a.retryHosts) > 0 {
			failStr = fmt.Sprintf("  [R] retry %d failed host(s)", len(a.retryHosts))
		}
		a.statusMsg = fmt.Sprintf("Exit code %d%s", msg.ExitCode, failStr)
	}

	if saveErr != nil {
		a.statusMsg += "  (history not saved: " + saveErr.Error() + ")"
	}

	// Desktop notification.
	if a.notifyOnFinish && !msg.Canceled {
		dur := ""
		if msg.Duration > 0 {
			dur = msg.Duration.Round(time.Second).String()
		}
		exitCode := msg.ExitCode
		go notify.Send(notify.RunResult{
			PlaybookName: name,
			ExitCode:     exitCode,
			Duration:     dur,
		})
	}

	return nil
}

// rolesPath puts dir in front of the user's roles path, so that dependencies
// installed elsewhere are still found.
func rolesPath(dir string) string {
	rest := os.Getenv("ANSIBLE_ROLES_PATH")
	if rest == "" {
		rest = "~/.ansible/roles:/usr/share/ansible/roles:/etc/ansible/roles"
	}
	return dir + ":" + rest
}

// switchInventory reloads the inventory from a new path.
func (a *App) switchInventory(path string) tea.Cmd {
	a.config.InventoryPath = path
	a.statusMsg = "Switching to " + filepath.Base(path) + "…"
	return loadInventoryCmd(a.config)
}

func (a *App) cleanupVaultFile() {
	if a.vaultPasswordFile != "" {
		_ = os.Remove(a.vaultPasswordFile)
		a.vaultPasswordFile = ""
	}
}

func (a *App) cleanupTempPlaybook() {
	if a.tempPlaybook != "" {
		_ = os.Remove(a.tempPlaybook)
		a.tempPlaybook = ""
	}
}

func (a *App) scanVaultCmd() tea.Cmd {
	workDir := a.config.WorkDir
	return func() tea.Msg {
		return vaultScanDoneMsg{files: vault.FindEncryptedFiles(workDir)}
	}
}

func truncateStr(s string, max int) string {
	if max < 1 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max-1]) + "…"
}

// ─── Startup commands ─────────────────────────────────────────────────────────

func loadInventoryCmd(cfg Config) tea.Cmd {
	return func() tea.Msg {
		empty := &core.Inventory{Hosts: map[string]*core.Host{}, Groups: map[string]*core.Group{}}
		path := cfg.InventoryPath
		if path == "" {
			paths := inventory.Discover(cfg.WorkDir)
			if len(paths) == 0 {
				return inventoryLoadedMsg{inv: empty}
			}
			path = paths[0]
		}
		inv, err := inventory.Parse(path)
		if err != nil {
			// Show no hosts rather than those of the previous inventory.
			return inventoryLoadedMsg{inv: empty, path: path, err: fmt.Errorf("%s: %w", filepath.Base(path), err)}
		}
		return inventoryLoadedMsg{inv: inv, path: path}
	}
}

// playbookStdNames are the well-known root-level playbook file names.
var playbookStdNames = []string{
	"playbook.yml", "playbook.yaml",
	"site.yml", "site.yaml",
}

func loadPlaybooksCmd(cfg Config) tea.Cmd {
	return func() tea.Msg {
		dir := cfg.PlaybookDir
		if dir == "" {
			dir = cfg.WorkDir
		}
		pbs, err := inventory.DiscoverPlaybooks(dir)
		if err != nil {
			return errMsg{err: fmt.Errorf("discover playbooks: %w", err)}
		}

		// If nothing found, also search the parent directory for standard names.
		if len(pbs) == 0 {
			parent := filepath.Dir(dir)
			if parent != dir {
				pbsParent, _ := inventory.DiscoverPlaybooks(parent)
				pbs = append(pbs, pbsParent...)
			}
		}

		// Additionally surface any standard-named playbooks in . and .. that
		// the walker might have skipped (e.g. site.yml at repo root above dir).
		seen := map[string]bool{}
		for _, p := range pbs {
			seen[p.Path] = true
		}
		for _, searchDir := range []string{dir, filepath.Dir(dir)} {
			for _, name := range playbookStdNames {
				p := filepath.Join(searchDir, name)
				abs, _ := filepath.Abs(p)
				if seen[abs] {
					continue
				}
				if extra, ok := inventory.ParseSinglePlaybook(p); ok {
					seen[abs] = true
					pbs = append(pbs, extra)
				}
			}
		}

		return playbooksLoadedMsg{pbs: pbs}
	}
}

// ─── v0.6 helpers ─────────────────────────────────────────────────────────────

// checkGalaxyBinary returns an error if ansible-galaxy is not available.
func checkGalaxyBinary() error {
	return galaxy.CheckBinary()
}

// applyRunProfile loads a saved profile into the active run state.
func (a *App) applyRunProfile(p runprofiles.Profile) tea.Cmd {
	var cmd tea.Cmd
	if p.Inventory != "" && p.Inventory != a.config.InventoryPath {
		cmd = a.switchInventory(p.Inventory)
	}
	// The profile replaces every option: a leftover limit or tag would silently
	// change what it runs.
	a.setLimit(p.Limit)
	a.pbPanel.SetActiveTags(strings.Join(p.Tags, ","))
	a.extraVarsRaw = p.ExtraVars
	a.pbPanel.SetExtraVars(p.ExtraVars)
	a.pbPanel.SetCheckMode(p.CheckMode)
	a.pbPanel.SetDiffMode(p.DiffMode)

	a.statusMsg = "Profile loaded: " + p.Name
	if p.Playbook != "" && !a.pbPanel.SelectByName(p.Playbook) {
		a.statusMsg = fmt.Sprintf("Profile %s: playbook %q not found, selection unchanged", p.Name, p.Playbook)
	}
	return cmd
}
