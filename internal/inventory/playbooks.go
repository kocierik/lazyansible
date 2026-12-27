// Package inventory also handles playbook discovery.
package inventory

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/kocierik/lazyansible/internal/core"
	"gopkg.in/yaml.v3"
)

// DiscoverPlaybooks walks dir and returns all files that look like Ansible playbooks.
func DiscoverPlaybooks(dir string) ([]*core.Playbook, error) {
	var playbooks []*core.Playbook

	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil // skip unreadable entries
		}
		if d.IsDir() {
			name := d.Name()
			if path == dir {
				return nil // the user chose this directory, whatever its name
			}
			if strings.HasPrefix(name, ".") ||
				name == "roles" || name == "collections" || name == "files" ||
				name == "templates" || name == "vars" || name == "defaults" ||
				name == "handlers" || name == "meta" || name == "tasks" ||
				name == "node_modules" || name == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}

		ext := strings.ToLower(filepath.Ext(path))
		if ext != ".yml" && ext != ".yaml" {
			return nil
		}

		pb, ok := looksLikePlaybook(path)
		if ok {
			playbooks = append(playbooks, pb)
		}
		return nil
	})

	// Playbooks that share a file name are told apart by their relative path.
	count := map[string]int{}
	for _, pb := range playbooks {
		count[pb.Name]++
	}
	for _, pb := range playbooks {
		if rel, relErr := filepath.Rel(dir, pb.Path); relErr == nil && count[pb.Name] > 1 {
			pb.Name = strings.TrimSuffix(rel, filepath.Ext(rel))
		}
	}
	return playbooks, err
}

// ParseSinglePlaybook attempts to parse a single file as an Ansible playbook.
// It is exported so callers (e.g. loadPlaybooksCmd) can probe specific paths.
func ParseSinglePlaybook(path string) (*core.Playbook, bool) {
	return looksLikePlaybook(path)
}

// looksLikePlaybook returns a Playbook if the file is a valid Ansible playbook.
func looksLikePlaybook(path string) (*core.Playbook, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}

	// Parse as a generic YAML list to detect the playbook shape.
	var raw []interface{}
	if err := yaml.Unmarshal(data, &raw); err != nil || len(raw) == 0 {
		return nil, false
	}

	pb := &core.Playbook{
		Name: displayName(path),
		Path: path,
	}

	isPlaybook := false
	tagSet := make(map[string]bool)

	for _, item := range raw {
		m, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		switch h := m["hosts"].(type) {
		case string:
			isPlaybook = true
			pb.Hosts = appendUnique(pb.Hosts, h)
		case []interface{}:
			isPlaybook = true
			for _, v := range h {
				pb.Hosts = appendUnique(pb.Hosts, fmt.Sprint(v))
			}
		}
		for _, key := range []string{"import_playbook", "ansible.builtin.import_playbook"} {
			if _, ok := m[key]; ok {
				isPlaybook = true
			}
		}
		// Collect all tags recursively.
		collectTags(m, tagSet)
	}

	if !isPlaybook {
		return nil, false
	}

	for tag := range tagSet {
		pb.Tags = append(pb.Tags, tag)
	}
	sort.Strings(pb.Tags)

	return pb, true
}

// collectTags recurses through a YAML map/list and collects all "tags" values.
func collectTags(node interface{}, tagSet map[string]bool) {
	switch v := node.(type) {
	case map[string]interface{}:
		if tags, ok := v["tags"]; ok {
			addTags(tags, tagSet)
		}
		// Recurse into task lists.
		for _, key := range []string{"tasks", "pre_tasks", "post_tasks", "block", "rescue", "always", "roles"} {
			if sub, ok := v[key]; ok {
				collectTags(sub, tagSet)
			}
		}
	case []interface{}:
		for _, item := range v {
			collectTags(item, tagSet)
		}
	}
}

func addTags(tags interface{}, tagSet map[string]bool) {
	switch t := tags.(type) {
	case string:
		for _, tag := range strings.Split(t, ",") {
			if tag = strings.TrimSpace(tag); tag != "" {
				tagSet[tag] = true
			}
		}
	case []interface{}:
		for _, item := range t {
			if s, ok := item.(string); ok && s != "" {
				tagSet[s] = true
			}
		}
	}
}

func displayName(path string) string {
	base := filepath.Base(path)
	return strings.TrimSuffix(strings.TrimSuffix(base, ".yml"), ".yaml")
}
