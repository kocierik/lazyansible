package core

import (
	"sort"
	"time"
)

// Panel identifies which TUI panel is focused.
type Panel int

const (
	PanelInventory Panel = iota
	PanelPlaybooks
	PanelStatus
	PanelLogs
)

// Host represents a single Ansible inventory host.
type Host struct {
	Name   string
	Groups []string
	Vars   map[string]string
}

// Group represents an Ansible inventory group.
type Group struct {
	Name     string
	Hosts    []string
	Children []string
	Vars     map[string]string
}

// Inventory holds the parsed Ansible inventory.
type Inventory struct {
	Hosts  map[string]*Host
	Groups map[string]*Group
	// OrderedGroups preserves display order.
	OrderedGroups []string
}

// GroupHosts returns the hosts of a group and all its descendants.
func (inv *Inventory) GroupHosts(name string) []string {
	var out []string
	seenGroups, seenHosts := map[string]bool{}, map[string]bool{}
	var visit func(string)
	visit = func(n string) {
		g := inv.Groups[n]
		if g == nil || seenGroups[n] {
			return
		}
		seenGroups[n] = true
		for _, h := range g.Hosts {
			if !seenHosts[h] {
				seenHosts[h] = true
				out = append(out, h)
			}
		}
		for _, c := range g.Children {
			visit(c)
		}
	}
	visit(name)
	return out
}

// Var is a variable together with the place its effective value comes from.
type Var struct {
	Key, Value, Source string
}

// EffectiveVars returns the variables a host (or group) ends up with, sorted by
// key: "all" first, then parent groups, child groups and finally the host.
func (inv *Inventory) EffectiveVars(name string, isHost bool) []Var {
	depth := map[string]int{} // group → distance above the target
	var climb func(string, int)
	climb = func(group string, d int) {
		if old, ok := depth[group]; (ok && old >= d) || d > len(inv.Groups) {
			return // already seen further away, or a cycle
		}
		depth[group] = d
		for n, g := range inv.Groups {
			for _, c := range g.Children {
				if c == group {
					climb(n, d+1)
				}
			}
		}
	}
	if isHost {
		for n, g := range inv.Groups {
			for _, h := range g.Hosts {
				if h == name {
					climb(n, 1)
				}
			}
		}
	} else {
		climb(name, 0)
	}
	depth["all"] = len(inv.Groups) + 1

	groups := make([]string, 0, len(depth))
	for g := range depth {
		groups = append(groups, g)
	}
	sort.Slice(groups, func(i, j int) bool {
		if depth[groups[i]] != depth[groups[j]] {
			return depth[groups[i]] > depth[groups[j]]
		}
		return groups[i] < groups[j]
	})

	merged := map[string]Var{}
	add := func(vars map[string]string, source string) {
		for k, v := range vars {
			merged[k] = Var{Key: k, Value: v, Source: source}
		}
	}
	for _, g := range groups {
		if grp := inv.Groups[g]; grp != nil {
			add(grp.Vars, g)
		}
	}
	if h := inv.Hosts[name]; isHost && h != nil {
		add(h.Vars, "host")
	}

	out := make([]Var, 0, len(merged))
	for _, v := range merged {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// Playbook represents a discovered Ansible playbook file.
type Playbook struct {
	Name string
	Path string
	// Hosts extracted from the playbook header, if parseable.
	Hosts []string
	// Tags collected from all plays and tasks.
	Tags []string
}

// RunOptions holds the parameters for a playbook run.
type RunOptions struct {
	Playbook  string
	Inventory string
	Limit     string
	Tags      string
	CheckMode bool
	DiffMode  bool
	// ExtraVars entries are each passed verbatim as their own -e argument.
	ExtraVars []string
	// VaultPasswordFile is passed as --vault-password-file if non-empty.
	VaultPasswordFile string
	// Env holds extra KEY=VALUE pairs appended to the process environment.
	Env []string
}

// AdHocOptions holds the parameters for an ansible ad-hoc command.
type AdHocOptions struct {
	Hosts     string
	Inventory string
	Module    string
	Args      string
	Become    bool
	// ExtraVars entries are each passed verbatim as their own -e argument.
	ExtraVars         []string
	VaultPasswordFile string
}

// TaskStatus is the result state of an Ansible task on a host.
type TaskStatus int

const (
	TaskStatusUnknown TaskStatus = iota
	TaskStatusOK
	TaskStatusChanged
	TaskStatusFailed
	TaskStatusSkipped
	TaskStatusUnreachable
)

func (s TaskStatus) String() string {
	switch s {
	case TaskStatusOK:
		return "ok"
	case TaskStatusChanged:
		return "changed"
	case TaskStatusFailed:
		return "failed"
	case TaskStatusSkipped:
		return "skipped"
	case TaskStatusUnreachable:
		return "unreachable"
	default:
		return "unknown"
	}
}

// HostCounts holds the task totals of one host, as in PLAY RECAP.
// As in ansible, OK includes the changed tasks.
type HostCounts struct {
	OK, Changed, Unreachable, Failed, Skipped int
}

// Status returns the most severe status the counts contain.
func (c HostCounts) Status() TaskStatus {
	switch {
	case c.Unreachable > 0:
		return TaskStatusUnreachable
	case c.Failed > 0:
		return TaskStatusFailed
	case c.Changed > 0:
		return TaskStatusChanged
	case c.OK > 0:
		return TaskStatusOK
	case c.Skipped > 0:
		return TaskStatusSkipped
	default:
		return TaskStatusUnknown
	}
}

// HostResult tracks per-host execution status.
type HostResult struct {
	Host      string
	Counts    HostCounts
	Status    TaskStatus
	TaskName  string
	ChangedAt time.Time
}

// LogLevel categorises a log line for colouring.
type LogLevel int

const (
	LogLevelInfo LogLevel = iota
	LogLevelOK
	LogLevelChanged
	LogLevelFailed
	LogLevelWarning
	LogLevelDebug
	// Diff visualisation levels (--diff output).
	LogLevelDiffAdd    // lines starting with +
	LogLevelDiffRemove // lines starting with -
	LogLevelDiffHunk   // lines starting with @@
	LogLevelDiffHeader // --- / +++ file headers
	// Command line echoed at the start of each run.
	LogLevelCommand
)

// LogLine is a single line of streamed ansible output.
type LogLine struct {
	Text      string
	Level     LogLevel
	Host      string // host the line belongs to, if known
	Timestamp time.Time
}
