// Package panels contains the individual TUI panel models.
package panels

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/kocierik/lazyansible/internal/core"
)

// InventoryNode is a flattened row in the inventory tree.
type InventoryNode struct {
	Kind   string // "group" | "host"
	Name   string
	Indent int
}

// InventoryPanel renders the inventory tree.
type InventoryPanel struct {
	inventory *core.Inventory
	nodes     []InventoryNode
	cursor    int
	top       int // index of the first visible node
	collapsed map[string]bool
	limited   map[string]bool // hosts and groups in the current run limit
	filter    lineFilter
	width     int
	height    int
	focused   bool
}

func NewInventoryPanel(inv *core.Inventory, width, height int) *InventoryPanel {
	p := &InventoryPanel{
		inventory: inv,
		collapsed: make(map[string]bool),
		width:     width,
		height:    height,
	}
	p.buildNodes()
	return p
}

func (p *InventoryPanel) SetSize(w, h int) {
	p.width = w
	p.height = h
}

func (p *InventoryPanel) SetFocused(f bool) { p.focused = f }

func (p *InventoryPanel) SetInventory(inv *core.Inventory) {
	p.inventory = inv
	p.buildNodes()
}

// SetLimit marks the hosts and groups named in a --limit value.
func (p *InventoryPanel) SetLimit(limit string) {
	p.limited = make(map[string]bool)
	for _, name := range strings.Split(limit, ",") {
		p.limited[name] = true
	}
}

// FilterActive reports whether the filter input has the keyboard.
func (p *InventoryPanel) FilterActive() bool { return p.filter.active }

// ClearFilter removes the filter and reports whether there was one.
func (p *InventoryPanel) ClearFilter() bool {
	had := p.filter.query != ""
	p.filter = lineFilter{}
	p.buildNodes()
	return had
}

func (p *InventoryPanel) SelectedHost() string { return p.selected("host") }

func (p *InventoryPanel) SelectedGroup() string { return p.selected("group") }

func (p *InventoryPanel) selected(kind string) string {
	if p.cursor < len(p.nodes) && p.nodes[p.cursor].Kind == kind {
		return p.nodes[p.cursor].Name
	}
	return ""
}

// ClickRow moves the cursor to the node on the given content row.
func (p *InventoryPanel) ClickRow(row int) {
	if p.filter.shown() {
		row--
	}
	if i := p.top + row; row >= 0 && i < len(p.nodes) {
		p.cursor = i
	}
}

// buildNodes flattens the inventory tree into a list of renderable nodes.
// "all" is the root; groups without a parent hang below it.
func (p *InventoryPanel) buildNodes() {
	p.nodes = nil
	defer func() { p.cursor = max(0, min(p.cursor, len(p.nodes)-1)) }()
	if p.inventory == nil {
		return
	}
	hasParent := map[string]bool{"all": true}
	for _, g := range p.inventory.Groups {
		for _, c := range g.Children {
			hasParent[c] = true
		}
	}

	onPath := map[string]bool{} // guards against cyclic groups
	var visit func(name string, indent int, parentMatches bool)
	visit = func(name string, indent int, parentMatches bool) {
		g := p.inventory.Groups[name]
		if g == nil || onPath[name] {
			return
		}
		onPath[name] = true
		defer delete(onPath, name)

		children, hosts := g.Children, g.Hosts
		if name == "all" {
			children, hosts = nil, nil
			for _, n := range p.inventory.OrderedGroups {
				if !hasParent[n] {
					children = append(children, n)
				}
			}
			for _, h := range g.Hosts {
				if gs := p.inventory.Hosts[h].Groups; len(gs) == 0 || len(gs) == 1 && gs[0] == "all" {
					hosts = append(hosts, h)
				}
			}
		}

		filtering := p.filter.query != ""
		matches := parentMatches || filtering && p.filter.matches(name)
		at := len(p.nodes)
		p.nodes = append(p.nodes, InventoryNode{Kind: "group", Name: name, Indent: indent})
		if p.collapsed[name] && !filtering {
			return
		}
		for _, c := range children {
			visit(c, indent+1, matches)
		}
		for _, h := range hosts {
			if !filtering || matches || p.filter.matches(h) {
				p.nodes = append(p.nodes, InventoryNode{Kind: "host", Name: h, Indent: indent + 1})
			}
		}
		if filtering && !matches && len(p.nodes) == at+1 {
			p.nodes = p.nodes[:at] // nothing below matched
		}
	}
	visit("all", 0, false)
}

// Update handles keyboard input for the inventory panel.
func (p *InventoryPanel) Update(msg tea.Msg) tea.Cmd {
	key, ok := msg.(tea.KeyMsg)
	if !ok || !p.focused {
		return nil
	}
	if p.filter.active {
		p.filter.update(key)
		p.cursor = 0
		p.buildNodes()
		return nil
	}
	switch key.String() {
	case "/":
		p.filter.active = true
	case "j", "down":
		if p.cursor < len(p.nodes)-1 {
			p.cursor++
		}
	case "k", "up":
		if p.cursor > 0 {
			p.cursor--
		}
	case " ":
		if name := p.SelectedGroup(); name != "" {
			p.collapsed[name] = !p.collapsed[name]
			p.buildNodes()
		}
	case "g", "home":
		p.cursor = 0
	case "G", "end":
		p.cursor = max(0, len(p.nodes)-1)
	}
	return nil
}

// View renders the inventory panel.
func (p *InventoryPanel) View() string {
	if p.inventory == nil || len(p.inventory.Hosts) == 0 {
		return mutedText("No hosts. Use -i <file>\nor press N to pick one.")
	}

	var sb strings.Builder
	contentH := p.height
	if p.filter.shown() {
		sb.WriteString(p.filter.view(p.width) + "\n")
		contentH--
	}
	start, end := window(p.cursor, len(p.nodes), contentH)
	p.top = start

	for i := start; i < end; i++ {
		node := p.nodes[i]
		icon, suffix, style := "•", "", hostStyle
		if node.Kind == "group" {
			icon, style = "▼", groupStyle
			if p.collapsed[node.Name] && p.filter.query == "" {
				icon = "▶"
			}
			suffix = fmt.Sprintf(" (%d)", len(p.inventory.GroupHosts(node.Name)))
		}
		if p.limited[node.Name] {
			icon, style = "✓", limitedStyle
		}
		if i == p.cursor && p.focused {
			style = style.Background(lipgloss.Color("#374151")).Bold(true)
		}
		name := strings.Repeat("  ", node.Indent) + icon + " " + node.Name
		sb.WriteString(style.Render(truncate(name, p.width-len(suffix))+suffix) + "\n")
	}
	return sb.String()
}

var (
	groupStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#7C3AED")).
			Bold(true)

	hostStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#D1D5DB"))

	limitedStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#22C55E"))
)

func mutedText(s string) string {
	return lipgloss.NewStyle().
		Foreground(lipgloss.Color("#4B5563")).
		Italic(true).
		Render(s)
}
