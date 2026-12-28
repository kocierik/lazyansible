# Changelog

All notable changes to lazyansible are documented here.
Format follows [Keep a Changelog](https://keepachangelog.com/en/1.0.0/).

---

## [1.1.0] — 2026-12-28

### Added
- **Command palette** (`:`) — search and run any command
- **Stop** (`S`) — interrupts ansible and all its child processes, then kills what is left after 5 seconds
- **Variable browser** (`v`) — effective variables of a host or group, with their source
- **Filters** (`/`) in the Inventory and Playbooks panels
- **Per-host logs** — `enter` on a host in the Status panel; per-host task counters and the current task
- **Multi-host limit** — `space` adds hosts to the run limit; `esc` or a second `enter` clears it
- Long log lines wrap (`w` toggles); mouse click selects, wheel scrolls
- Inventory shown as a real group tree; inventory **directories**, host ranges (`web[01:20]`), `host:port`, quoted values and comments are supported

### Changed
- `R` runs the last run again on the failed hosts (after asking) instead of only setting the limit
- Quitting during a run and running a role ask for confirmation
- `/` starts filtering in the tags browser; letters no longer filter directly
- Shortcuts in the README now match the app (`V` vault, `e` extra-vars)

### Fixed
- Crash at startup on terminals narrower than about 100 columns
- App stuck on "running" forever, with lost output, when a run finished while an overlay was open
- Run hanging forever on an output line longer than 64 KB
- Quitting could leave ansible processes behind
- Spaces could not be typed in ad-hoc arguments and in the log search
- Unreachable hosts were counted as failed; ad-hoc runs showed no host status
- Ad-hoc and role runs could not be repeated from the history; re-runs and ad-hoc commands ignored the vault password and SSH profile
- Loading a run profile did not switch the inventory and kept the previous limit
- `default_check_mode` and `default_diff_mode` were ignored
- Exports lacked the run metadata; notifications named the selected playbook instead of the one that ran
- Groups were listed in random order for YAML / JSON inventories, and parent groups showed 0 hosts
- `$EDITOR` with arguments (`code --wait`); inventory and playbooks are reloaded after editing
- History and SSH profile files are now readable only by their owner (extra-vars may hold secrets)
- `--version` and the header report the real version
- The Galaxy install form closed, losing the typed text, when the list finished loading

---

## [1.0.4] — 2026-04-05

### Fixed
- Auto-discovered inventory path is now stored and passed to Ansible as **`-i`** (runs from the TUI no longer omit the inventory file)
- Discovery order prefers **`inventory`** and **`hosts`** (no extension) before `*.yml` / `*.yaml`, matching common project layouts

---

## [1.0.3] — 2026-04-05

### Added
- **JSON static inventory** — same logical structure as YAML (`all` / `hosts` / `children` / `vars`, or flat top-level groups); files `.json` parsed via `encoding/json`
- **Flat YAML inventory** — top-level group keys without an `all:` wrapper (Ansible-compatible layout)
- Auto-discovery extended with **`inventory.json`** and **`hosts.json`**
- **Unit tests** for YAML (standard `all`, flat single group, multiple flat groups) and JSON inventories (`internal/inventory/parser_test.go`)
- **GitHub Actions** — CI workflow: `go build` on Linux / macOS / Windows, cross-compile matrix, `go vet`, `gofmt`, `golangci-lint`
- **Release automation** — GoReleaser on `v*` tags: multi-platform archives, checksums, GitHub Release
- **Package distribution** — Homebrew tap (`homebrew-lazyansible`) and Scoop bucket (`scoop-lazyansible`) via GoReleaser (`GORELEASER_TOKEN` secret + `directory: Formula` for brew)
- **AUR reference** — `packages/aur/PKGBUILD` for `lazyansible-bin` (maintainer updates checksums after each GitHub release)

### Fixed
- **golangci-lint** — removed unused types/vars/funcs; `gosimple` (`fmt.Sprintf` without verbs); `ineffassign`; `staticcheck` SA4006
- **Go version** — `go 1.22` in `go.mod` and CI so `golangci-lint` matches the targeted toolchain
- **GoReleaser** — Homebrew block uses `directory` (v2 schema; `folder` was invalid)

---

## [1.0.0] — 2026-03-21

First stable release.

### Added
- Four-panel TUI layout: Inventory, Playbooks, Status, Logs
- INI and YAML inventory parser with `group_vars` / `host_vars` directory support
- Playbook auto-discovery (checks current dir, parent dir, and `inventories/` subdirectory)
- Live log streaming with TASK/PLAY section headers and colour coding
- Per-host status tracking (ok / changed / failed / unreachable counters)
- `--check` and `--diff` mode toggles with badges
- Host and group limit selection from the inventory tree
- Tags browser with multi-select and live filter
- `--extra-vars` text input prompt
- Ad-hoc command runner with `--become` toggle
- Ansible Vault password overlay — auto-detects encrypted files, stores password in a temp file
- Run history — every run persisted to `~/.lazyansible/history/`; re-run with `H`
- Retry failed hosts in one keystroke (`R`)
- Role browser — two-pane overlay with tasks, defaults, handlers, dependencies; run directly
- Multi-environment switcher — hot-swap inventory at runtime (`N`)
- SSH profile manager — save and apply named connection profiles (`P`)
- Diff visualisation — `+`/`-` lines colour-coded in logs
- `ansible-lint` integration — lint selected playbook before running (`L`)
- Export run summary as Markdown (`X`)
- Mouse support — click to focus any panel; `--no-mouse` to disable
- Log search — `/` to open inline search bar, `n`/`N` to navigate matches
- Run profiles — save and load named run configurations (`F`)
- Ansible Galaxy browser — list installed roles/collections, install new ones (`A`)
- Inventory live reload without restarting (`I`)
- Playbook YAML viewer with syntax highlighting (`space`)
- Log level filter — cycle all / failed / changed / ok / warning (`f`)
- Desktop notifications on run completion (Linux: `notify-send`, macOS: `osascript`)
- Config file `~/.lazyansible/config.yml` with `--init-config` flag
- Inline editor — open playbooks and `group_vars`/`host_vars` files in `$EDITOR` (`E`)
- Executed command echoed as the first log line on every run
- Word-wrapped command display in the logs panel
- Fullscreen log toggle (`Z`)

### Fixed
- Keyboard input lag in text-input overlays (blink-cursor command no longer evaluated synchronously)
- Mouse motion events no longer trigger full UI rerenders
- Log panel bottom border no longer disappears during playbook execution
- `group_vars` / `host_vars` files created in the correct directory (parent of `inventories/`) when editing

---
