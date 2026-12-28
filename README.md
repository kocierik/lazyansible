# lazyansible

<p align="center">
  <img src="https://img.shields.io/badge/version-1.1.0-7C3AED?style=flat-square" alt="version">
  <img src="https://img.shields.io/badge/Go-1.24%2B-00ADD8?style=flat-square&logo=go" alt="go version">
  <img src="https://img.shields.io/badge/license-MIT-22C55E?style=flat-square" alt="license">
  <img src="https://img.shields.io/badge/platform-Linux%20%7C%20macOS-06B6D4?style=flat-square" alt="platform">
</p>

<p align="center">
  <strong>A terminal UI for Ansible — manage inventories, run playbooks, stream logs.</strong><br>
  Inspired by <a href="https://github.com/jesseduffield/lazydocker">lazydocker</a>.
</p>

---

<img width="1331" height="707" alt="lazyansible TUI" src="https://github.com/user-attachments/assets/fb7a46d6-4417-47d7-97c2-7fd8f28c4c2f" />

---

## Why lazyansible?

Running Ansible from the CLI is powerful but low-visibility: you get a wall of text, no easy host status overview, and no way to navigate your inventory interactively.

**lazyansible** wraps Ansible in a panel-based TUI that shows inventory, playbooks, per-host status, and streaming logs — all in one terminal window, all keyboard-driven.

---

## Features

- **Inventory Explorer** — browse INI, YAML, and JSON inventories as a collapsible tree; set host/group limits with a single keypress
- **Command Palette** — press `:` and type to find any command, no need to remember the keys
- **Variable Browser** — see the effective variables of a host or group and where each value comes from
- **Safe Run Control** — stop a run cleanly; quitting mid-run, retries and role runs ask first
- **Playbook Runner** — discover and run playbooks with `--check`, `--diff`, tags, extra-vars and limit; see the exact command echoed in the log panel
- **Live Log Streaming** — colorised output with TASK/PLAY section headers, wrapping, search, level filter and per-host filter
- **Per-host Status** — real-time counters for every host, reconciled with the PLAY RECAP
- **Ansible Vault** — auto-detects encrypted files; set the password once and it's used for every run
- **Ad-hoc Commands** — run any Ansible module against any host or group, with optional `--become`
- **Run History** — every run is persisted; browse and re-run any past execution
- **Role Browser** — inspect tasks, defaults, handlers, and dependencies; run a role directly
- **Ansible Galaxy** — browse installed roles and collections, install new ones with live output
- **SSH Profiles** — save named connection configurations and apply them as extra-vars
- **Run Profiles** — save the full run configuration (playbook + limit + tags + extra-vars + flags) as a named profile
- **Multi-environment** — hot-swap inventory files at runtime without restarting
- **Inline Editor** — open any playbook or `group_vars`/`host_vars` file in `$EDITOR` without leaving the TUI
- **Desktop Notifications** — get notified when a long run completes (Linux: `notify-send`, macOS: `osascript`)
- **Config File** — persistent defaults via `~/.lazyansible/config.yml`

---

## Installation

### Homebrew (macOS / Linux)

```bash
brew install kocierik/lazyansible/lazyansible
```

### AUR (Arch Linux)

```bash
yay -S lazyansible-bin
```

Or with any other AUR helper:

```bash
paru -S lazyansible-bin
```

### Scoop (Windows)

```powershell
scoop bucket add lazyansible https://github.com/kocierik/scoop-lazyansible
scoop install lazyansible
```

### go install

```bash
go install github.com/kocierik/lazyansible/cmd/lazyansible@latest
```

### From source

```bash
git clone https://github.com/kocierik/lazyansible
cd lazyansible
go build -o lazyansible ./cmd/lazyansible
sudo mv lazyansible /usr/local/bin/
```

### Requirements

- `ansible-playbook` in `$PATH`
- `ansible` (for ad-hoc commands)
- `ansible-lint` *(optional — for lint integration)*
- `ansible-galaxy` *(optional — for Galaxy browser)*
- `notify-send` on Linux or `terminal-notifier` on macOS *(optional — for desktop notifications)*
- Go 1.24+ *(only required for building from source)*

---

## Quick Start

```bash
# Auto-discover inventory and playbooks in the current directory
lazyansible

# Specify an inventory file
lazyansible -i inventories/production.yml

# Specify a playbook directory
lazyansible -d playbooks/

# Both
lazyansible -i inventories/staging.yaml -d playbooks/

# Disable mouse capture (allows native terminal text selection)
lazyansible --no-mouse

# Create an annotated config file at ~/.lazyansible/config.yml
lazyansible --init-config
```

### Auto-discovery

When no flags are given, lazyansible searches for inventory and playbook files in the current directory and its parent, checking the following names in order:

| Type | Candidates |
|---|---|
| Inventory | **First match wins**, in order: `inventory`, `hosts`, `inventory.ini`, then `inventory.yml` / `.yaml`, `inventory.json`, `hosts.json`, `hosts.yml` / `.yaml`; also `inventories/*` in `.` and `..` |
| Playbooks | all `.yml` / `.yaml` files in `playbooks/`, `.`, and `..` |

### Config file

```yaml
# ~/.lazyansible/config.yml

# Default inventory (same as -i flag)
# inventory: ./inventories/hosts.yml

# Default playbook directory (same as -d flag)
# playbook_dir: ./playbooks

# Disable mouse so you can select terminal text normally
# no_mouse: false

# Send a desktop notification when a run completes
notify_on_finish: true

# Start with --check / --diff pre-enabled
# default_check_mode: false
# default_diff_mode: false
```

CLI flags always override config file values.

---

## Keyboard Reference

Press `?` in the app for this list, or `:` to search and run any command.

### Navigation

| Key | Action |
|---|---|
| `:` | Command palette |
| `tab` / `shift+tab` | Cycle focus between panels |
| `1` `2` `3` `4` | Jump directly to Inventory / Playbooks / Status / Logs |
| `j` / `k`, `g` / `G` | Move down / up, jump to top / bottom |
| `esc` | Clear the panel's filter, then the run limit |
| mouse | Click to focus and select, wheel to scroll |
| `?` | Help |
| `q` / `ctrl+c` | Quit (asks first during a run) |

### Inventory panel

| Key | Action |
|---|---|
| `enter` | Set host or group as run limit; again to clear it |
| `space` | On a group: fold / unfold. On a host: add to / remove from the run limit |
| `/` | Filter hosts and groups |
| `v` | Effective variables and their source |
| `E` | Open `host_vars` / `group_vars` file in `$EDITOR` (creates if missing) |

### Playbooks panel

| Key | Action |
|---|---|
| `r` / `enter` | Run selected playbook |
| `/` | Filter playbooks |
| `c` / `d` | Toggle `--check` / `--diff` |
| `t` | Tags browser (multi-select, `/` to filter) |
| `e` | Set `--extra-vars` |
| `space` | View playbook YAML source with syntax highlighting |
| `E` | Open selected playbook in `$EDITOR` |

### Status panel

| Key | Action |
|---|---|
| `enter` | Show only this host's lines in the logs (`esc` in the logs shows all) |

### Logs panel

| Key | Action |
|---|---|
| `j` / `k`, `ctrl+d` / `ctrl+u` | Scroll by line / half page |
| `G` | Jump to bottom and follow the output |
| `/`, then `n` / `N` | Search, then jump to older / newer match |
| `f` | Cycle level filter: all → failed → changed → ok → warning |
| `w` | Toggle wrapping of long lines |
| `T` | Toggle timestamps |

### Anywhere

| Key | Action |
|---|---|
| `S` | Stop the current run |
| `R` | Run again on the hosts that failed |
| `!` | Ad-hoc command (on the selected host / group) |
| `L` | Run `ansible-lint` on the selected playbook |
| `H` | Run history (browse and re-run) |
| `F` | Run profiles — save or load named run configurations |
| `V` | Ansible Vault password |
| `N` | Switch inventory file or directory |
| `I` | Reload inventory and playbooks |
| `O` | Role browser (inspect and run roles) |
| `P` | SSH profiles (applying the active one again turns it off) |
| `A` | Ansible Galaxy browser |
| `Z` | Fullscreen logs |
| `X` | Export the last run as Markdown |
| `ctrl+l` | Clear logs |

---

## Project Layout

```
cmd/lazyansible/          Entry point, CLI flag parsing
internal/
  core/                   Domain types — Inventory, Host, Group, Playbook, LogLine
  inventory/
    parser.go             INI + YAML + JSON inventory parser; loads group_vars / host_vars
    playbooks.go          Playbook discovery and tag extraction
  runner/
    runner.go             ansible-playbook / ansible execution with live streaming
  history/                Run records persisted in ~/.lazyansible/history/
  vault/                  Vault-file detection and temp password-file helper
  roles/                  Role scanner (tasks, defaults, handlers, meta)
  ssh/                    SSH profile persistence (~/.lazyansible/ssh-profiles.json)
  galaxy/                 ansible-galaxy CLI wrapper
  runprofiles/            Named run config persistence
  notify/                 Desktop notification helper (notify-send / osascript)
  config/                 User config loader (~/.lazyansible/config.yml)
  editor/                 $EDITOR launcher via tea.ExecProcess
  ui/
    app.go                Root Bubble Tea model — layout, keybindings, state machine
    styles.go             Lip Gloss colour palette and shared overlay styles
    adhoc_overlay.go      Ad-hoc command form
    extravars_overlay.go  --extra-vars text input
    tags_overlay.go       Tags multi-select browser
    vault_overlay.go      Vault password input
    history_overlay.go    Run history browser
    roles_overlay.go      Two-pane role browser
    envswitch_overlay.go  Runtime inventory switcher
    sshprofile_overlay.go SSH profile manager
    galaxy_overlay.go     Ansible Galaxy browser
    runprofiles_overlay.go Run profile save/load
    playbookviewer_overlay.go YAML source viewer
    vars_overlay.go       Effective variables of a host or group
    keys.go               Shortcut table, command palette and help screen
    export.go             Markdown run-report exporter
    panels/
      inventory.go        Inventory tree panel
      playbooks.go        Playbook list panel
      status.go           Per-host status panel
      logs.go             Streaming log panel with search and filter
```

---

## Contributing

Contributions are welcome. Please read [CONTRIBUTING.md](CONTRIBUTING.md) before opening a pull request.

---

## License

[MIT](LICENSE)
