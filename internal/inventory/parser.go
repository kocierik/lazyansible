// Package inventory provides parsers for Ansible inventory files.
package inventory

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/kocierik/lazyansible/internal/core"
	"gopkg.in/yaml.v3"
)

// inventoryCandidates is the ordered list of file names checked during auto-discovery.
// Order matters: first match wins. Classic Ansible names without extension first.
var inventoryCandidates = []string{
	"inventory", "hosts",
	"inventory.ini",
	"inventory.yml", "inventory.yaml",
	"inventory.json", "hosts.json",
	"hosts.yml", "hosts.yaml",
}

// Discover finds inventory files by searching dir and its parent directory.
// It checks inventoryCandidates in both locations and also scans any inventories/
// sub-directory found in either place.
func Discover(dir string) []string {
	seen := map[string]bool{}
	var found []string

	add := func(p string) {
		abs, err := filepath.Abs(p)
		if err != nil || seen[abs] {
			return
		}
		if _, err := os.Stat(abs); err == nil {
			seen[abs] = true
			found = append(found, abs)
		}
	}

	searchDirs := []string{dir}
	if parent := filepath.Dir(dir); parent != dir {
		searchDirs = append(searchDirs, parent)
	}

	for _, searchDir := range searchDirs {
		for _, name := range inventoryCandidates {
			add(filepath.Join(searchDir, name))
		}
		// Also scan any inventories/ sub-directory.
		subdir := filepath.Join(searchDir, "inventories")
		if entries, err := os.ReadDir(subdir); err == nil {
			for _, e := range entries {
				if !ignoredInDir(e.Name()) {
					add(filepath.Join(subdir, e.Name()))
				}
			}
		}
	}
	return found
}

// ignoredInDir reports whether an entry of an inventory directory is not an
// inventory source itself.
func ignoredInDir(name string) bool {
	switch filepath.Ext(name) {
	case ".cfg", ".retry", ".pyc", ".orig", ".bak", ".md":
		return true
	}
	return name == "group_vars" || name == "host_vars" ||
		strings.HasPrefix(name, ".") || strings.HasSuffix(name, "~")
}

// Parse auto-detects and parses an inventory file, or every inventory file of a
// directory. It also merges any group_vars/ and host_vars/ directories found
// next to the inventory or in its parent directory (matching standard Ansible
// lookup order).
func Parse(path string) (*core.Inventory, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	inventoryDir := filepath.Dir(path)
	var inv *core.Inventory
	if st.IsDir() {
		inventoryDir = path
		inv, err = parseDir(path)
	} else {
		inv, err = parseFile(path)
	}
	if err != nil {
		return nil, err
	}

	// Load group_vars/ and host_vars/ from standard Ansible locations.
	searchDirs := []string{inventoryDir}
	if parent := filepath.Dir(inventoryDir); parent != inventoryDir {
		searchDirs = append(searchDirs, parent)
	}
	for _, dir := range searchDirs {
		loadGroupVars(inv, filepath.Join(dir, "group_vars"))
		loadHostVars(inv, filepath.Join(dir, "host_vars"))
	}

	return inv, nil
}

func newInventory() *core.Inventory {
	return &core.Inventory{
		Hosts:         make(map[string]*core.Host),
		Groups:        map[string]*core.Group{"all": {Name: "all", Vars: make(map[string]string)}},
		OrderedGroups: []string{"all"},
	}
}

func parseFile(path string) (*core.Inventory, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".yaml", ".yml":
		return parseYAML(path)
	case ".json":
		return parseJSON(path)
	default:
		return parseINI(path)
	}
}

func parseDir(dir string) (*core.Inventory, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	inv := newInventory()
	for _, e := range entries {
		if e.IsDir() || ignoredInDir(e.Name()) {
			continue
		}
		part, err := parseFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name(), err)
		}
		merge(inv, part)
	}
	return inv, nil
}

func merge(dst, src *core.Inventory) {
	for name, h := range src.Hosts {
		d := findOrCreateHost(dst, name)
		for _, g := range h.Groups {
			d.Groups = appendUnique(d.Groups, g)
		}
		for k, v := range h.Vars {
			d.Vars[k] = v
		}
	}
	for _, name := range src.OrderedGroups {
		g, d := src.Groups[name], findOrCreateGroup(dst, name)
		for _, h := range g.Hosts {
			d.Hosts = appendUnique(d.Hosts, h)
		}
		for _, c := range g.Children {
			d.Children = appendUnique(d.Children, c)
		}
		for k, v := range g.Vars {
			d.Vars[k] = v
		}
	}
}

// loadGroupVars merges YAML files from a group_vars directory into inv.Groups.
// Supports both flat files (group_vars/webservers.yml) and directory form
// (group_vars/webservers/main.yml or group_vars/webservers/*.yml).
func loadGroupVars(inv *core.Inventory, dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return // directory doesn't exist — silently skip
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() {
			// Directory form: group_vars/<groupname>/ — load all YAML files inside.
			groupName := name
			g := inv.Groups[groupName]
			if g == nil {
				continue // ansible ignores vars of groups that do not exist
			}
			subEntries, _ := os.ReadDir(filepath.Join(dir, name))
			for _, se := range subEntries {
				if !se.IsDir() && isVarsFile(se.Name()) {
					mergeYAMLFile(filepath.Join(dir, name, se.Name()), g.Vars)
				}
			}
		} else if isVarsFile(name) {
			// Flat file: group_vars/webservers.yml → group name is stem.
			groupName := yamlStem(name)
			if g := inv.Groups[groupName]; g != nil {
				mergeYAMLFile(filepath.Join(dir, name), g.Vars)
			}
		}
	}
}

// loadHostVars merges YAML files from a host_vars directory into inv.Hosts.
func loadHostVars(inv *core.Inventory, dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() {
			hostName := name
			h := inv.Hosts[hostName]
			if h == nil {
				continue
			}
			subEntries, _ := os.ReadDir(filepath.Join(dir, name))
			for _, se := range subEntries {
				if !se.IsDir() && isVarsFile(se.Name()) {
					mergeYAMLFile(filepath.Join(dir, name, se.Name()), h.Vars)
				}
			}
		} else if isVarsFile(name) {
			hostName := yamlStem(name)
			if h := inv.Hosts[hostName]; h != nil {
				mergeYAMLFile(filepath.Join(dir, name), h.Vars)
			}
		}
	}
}

func findOrCreateGroup(inv *core.Inventory, name string) *core.Group {
	if g, ok := inv.Groups[name]; ok {
		return g
	}
	g := &core.Group{Name: name, Vars: make(map[string]string)}
	inv.Groups[name] = g
	inv.OrderedGroups = append(inv.OrderedGroups, name)
	return g
}

func findOrCreateHost(inv *core.Inventory, name string) *core.Host {
	if h, ok := inv.Hosts[name]; ok {
		return h
	}
	h := &core.Host{Name: name, Vars: make(map[string]string)}
	inv.Hosts[name] = h
	return h
}

// mergeYAMLFile reads a YAML file and merges its top-level key/value pairs
// into dest. Non-scalar values are serialised to their YAML string form.
func mergeYAMLFile(path string, dest map[string]string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var raw map[string]interface{}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return
	}
	for k, v := range raw {
		dest[k] = yamlValueString(v)
	}
}

// yamlValueString converts an arbitrary YAML value to a human-readable string.
func yamlValueString(v interface{}) string {
	if v == nil {
		return ""
	}
	switch val := v.(type) {
	case string:
		return val
	case bool:
		if val {
			return "true"
		}
		return "false"
	case int, int64, float64, json.Number:
		return fmt.Sprintf("%v", val)
	default:
		// For maps/slices, re-marshal to compact YAML.
		out, err := yaml.Marshal(v)
		if err != nil {
			return fmt.Sprintf("%v", v)
		}
		return strings.TrimSpace(string(out))
	}
}

// isVarsFile accepts what ansible accepts: .yml, .yaml, .json or no extension.
// A dotted name without a known extension is a host name (host_vars/web1.lan).
func isVarsFile(name string) bool {
	return !strings.HasPrefix(name, ".") && !strings.HasSuffix(name, "~") && !strings.HasSuffix(name, ".md")
}

func yamlStem(name string) string {
	for _, ext := range []string{".yml", ".yaml", ".json"} {
		if stem, ok := strings.CutSuffix(name, ext); ok {
			return stem
		}
	}
	return name
}

// ─── INI parser ──────────────────────────────────────────────────────────────

func parseINI(path string) (*core.Inventory, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open inventory: %w", err)
	}
	defer f.Close()

	inv := newInventory()

	currentGroup := "ungrouped"
	inVars := false
	inChildren := false

	ensureGroup := func(name string) *core.Group { return findOrCreateGroup(inv, name) }

	first := true
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if first && strings.HasPrefix(line, "#!") {
			return nil, errors.New("inventory scripts cannot be browsed (runs still use them)")
		}
		first = false

		// Skip blank lines and comments.
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}

		// Section header: [groupname], [groupname:vars], [groupname:children]
		if m := sectionLine.FindStringSubmatch(line); m != nil {
			section := m[1]
			inVars = false
			inChildren = false

			if strings.HasSuffix(section, ":vars") {
				currentGroup = strings.TrimSuffix(section, ":vars")
				inVars = true
				ensureGroup(currentGroup)
			} else if strings.HasSuffix(section, ":children") {
				currentGroup = strings.TrimSuffix(section, ":children")
				inChildren = true
				ensureGroup(currentGroup)
			} else {
				currentGroup = section
				ensureGroup(currentGroup)
			}
			continue
		}

		if inVars {
			key, val := splitKeyVal(line)
			if key != "" {
				inv.Groups[currentGroup].Vars[key] = unquote(val)
			}
			continue
		}

		if inChildren {
			child := strings.Fields(line)[0]
			g := ensureGroup(currentGroup)
			g.Children = append(g.Children, child)
			ensureGroup(child)
			continue
		}

		// Host line: hostname [key=val ...]
		fields := splitFields(line)
		if len(fields) == 0 {
			continue
		}
		names, port := expandHosts(fields[0])
		g := ensureGroup(currentGroup)
		for _, hostName := range names {
			host := findOrCreateHost(inv, hostName)
			host.Groups = appendUnique(host.Groups, currentGroup)
			if port != "" {
				host.Vars["ansible_port"] = port
			}
			for _, kv := range fields[1:] {
				if k, v := splitKeyVal(kv); k != "" {
					host.Vars[k] = v
				}
			}
			g.Hosts = appendUnique(g.Hosts, hostName)

			// Every host belongs to "all".
			inv.Groups["all"].Hosts = appendUnique(inv.Groups["all"].Hosts, hostName)
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("scan inventory: %w", err)
	}
	return inv, nil
}

var (
	sectionLine = regexp.MustCompile(`^\[([^\]]+)\]\s*(?:[#;].*)?$`)
	hostRange   = regexp.MustCompile(`\[(\w+):(\w+)(?::(\d+))?\]`)
	hostPort    = regexp.MustCompile(`^([^:]+):(\d+)$`)
)

// splitFields splits a host line on blanks, honouring quotes and # comments.
func splitFields(line string) []string {
	var fields []string
	var cur strings.Builder
	var quote rune
	inField := false
	end := func() {
		if inField {
			fields = append(fields, cur.String())
			cur.Reset()
			inField = false
		}
	}
	for _, r := range line {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			cur.WriteRune(r)
		case r == '"' || r == '\'':
			quote, inField = r, true
		case r == ' ' || r == '\t':
			end()
		case r == '#' && !inField:
			return fields
		default:
			cur.WriteRune(r)
			inField = true
		}
	}
	end()
	return fields
}

func unquote(s string) string {
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		return s[1 : len(s)-1]
	}
	return s
}

// maxRange bounds one host range so that a typo cannot exhaust memory.
const maxRange = 65536

// expandHosts expands "web[01:03].lan" style ranges and splits off a ":port".
func expandHosts(pattern string) (names []string, port string) {
	loc := hostRange.FindStringSubmatchIndex(pattern)
	if loc == nil {
		if m := hostPort.FindStringSubmatch(pattern); m != nil {
			return []string{m[1]}, m[2]
		}
		return []string{pattern}, ""
	}
	from, to, step := pattern[loc[2]:loc[3]], pattern[loc[4]:loc[5]], 1
	if loc[6] >= 0 {
		step, _ = strconv.Atoi(pattern[loc[6]:loc[7]])
	}
	var items []string
	lo, err1 := strconv.Atoi(from)
	hi, err2 := strconv.Atoi(to)
	switch {
	case step < 1:
	case err1 == nil && err2 == nil && hi-lo < maxRange:
		width := 0
		if from[0] == '0' {
			width = len(from)
		}
		for i := lo; i <= hi; i += step {
			items = append(items, fmt.Sprintf("%0*d", width, i))
		}
	case len(from) == 1 && len(to) == 1:
		for c := int(from[0]); c <= int(to[0]); c += step {
			items = append(items, string(rune(c)))
		}
	}
	if items == nil {
		return []string{pattern}, "" // not a valid range: show it as written
	}
	for _, it := range items {
		sub, p := expandHosts(pattern[:loc[0]] + it + pattern[loc[1]:])
		names, port = append(names, sub...), p
	}
	return names, port
}

func splitKeyVal(s string) (string, string) {
	parts := strings.SplitN(s, "=", 2)
	if len(parts) != 2 {
		return strings.TrimSpace(s), ""
	}
	return strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
}

func appendUnique(slice []string, s string) []string {
	for _, v := range slice {
		if v == s {
			return slice
		}
	}
	return append(slice, s)
}

// ─── YAML parser ─────────────────────────────────────────────────────────────

// docGroup is one group of a structured inventory (YAML or JSON).
type docGroup struct {
	Hosts    map[string]map[string]interface{} `yaml:"hosts" json:"hosts"`
	Vars     map[string]interface{}            `yaml:"vars" json:"vars"`
	Children map[string]docGroup               `yaml:"children" json:"children"`
}

func parseYAML(path string) (*core.Inventory, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read yaml inventory: %w", err)
	}
	inv, err := parseStructuredInventory(data, false)
	if err != nil {
		return nil, fmt.Errorf("parse yaml inventory: %w", err)
	}
	return inv, nil
}

func parseJSON(path string) (*core.Inventory, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read json inventory: %w", err)
	}
	inv, err := parseStructuredInventory(data, true)
	if err != nil {
		return nil, fmt.Errorf("parse json inventory: %w", err)
	}
	return inv, nil
}

func parseStructuredInventory(data []byte, asJSON bool) (*core.Inventory, error) {
	// Top-level keys are groups; "all" is optional.
	var doc map[string]docGroup
	var err error
	if asJSON {
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.UseNumber() // keep 1000000 from becoming 1e+06
		err = dec.Decode(&doc)
	} else {
		err = yaml.Unmarshal(data, &doc)
	}
	if err != nil {
		return nil, err
	}

	inv := newInventory()
	for _, name := range sortedKeys(doc) {
		processDocGroup(inv, name, doc[name])
	}
	return inv, nil
}

func processDocGroup(inv *core.Inventory, name string, data docGroup) {
	g := findOrCreateGroup(inv, name)
	for k, v := range data.Vars {
		g.Vars[k] = yamlValueString(v)
	}

	for _, pattern := range sortedKeys(data.Hosts) {
		names, port := expandHosts(pattern)
		for _, hostName := range names {
			host := findOrCreateHost(inv, hostName)
			host.Groups = appendUnique(host.Groups, name)
			if port != "" {
				host.Vars["ansible_port"] = port
			}
			for k, v := range data.Hosts[pattern] {
				host.Vars[k] = yamlValueString(v)
			}
			g.Hosts = appendUnique(g.Hosts, hostName)
			inv.Groups["all"].Hosts = appendUnique(inv.Groups["all"].Hosts, hostName)
		}
	}

	for _, childName := range sortedKeys(data.Children) {
		if name != "all" { // every group is below "all" already
			g.Children = appendUnique(g.Children, childName)
		}
		processDocGroup(inv, childName, data.Children[childName])
	}
}

// sortedKeys makes the display order stable: Go maps iterate at random.
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
