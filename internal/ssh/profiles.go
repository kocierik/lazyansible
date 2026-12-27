// Package ssh manages named SSH connection profiles for Ansible.
package ssh

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Profile holds the SSH connection parameters for a named profile.
type Profile struct {
	Name        string `json:"name"`
	User        string `json:"user,omitempty"`
	KeyFile     string `json:"key_file,omitempty"`
	Port        int    `json:"port,omitempty"`
	BastionHost string `json:"bastion_host,omitempty"`
	BastionUser string `json:"bastion_user,omitempty"`
	ExtraArgs   string `json:"extra_args,omitempty"`
}

// ToExtraVarsRaw returns the profile as a space-separated key=val string
// suitable for passing as ansible --extra-vars.
func (p *Profile) ToExtraVarsRaw() string {
	var parts []string
	add := func(key, val string) {
		if strings.ContainsAny(val, " \t\"'\\") {
			val = `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(val) + `"`
		}
		parts = append(parts, key+"="+val)
	}
	if p.User != "" {
		add("ansible_user", p.User)
	}
	if p.KeyFile != "" {
		add("ansible_ssh_private_key_file", p.KeyFile)
	}
	if p.Port > 0 && p.Port != 22 {
		add("ansible_port", fmt.Sprint(p.Port))
	}
	var sshArgs []string
	if p.BastionHost != "" {
		jump := p.BastionHost
		if p.BastionUser != "" {
			jump = p.BastionUser + "@" + jump
		}
		sshArgs = append(sshArgs, "-o ProxyJump="+jump)
	}
	if p.ExtraArgs != "" {
		sshArgs = append(sshArgs, p.ExtraArgs)
	}
	if len(sshArgs) > 0 {
		add("ansible_ssh_common_args", strings.Join(sshArgs, " "))
	}
	return strings.Join(parts, " ")
}

// Summary returns a short one-line description for the list view.
func (p *Profile) Summary() string {
	parts := []string{p.Name}
	if p.User != "" {
		parts = append(parts, p.User)
	}
	port := 22
	if p.Port > 0 {
		port = p.Port
	}
	parts = append(parts, fmt.Sprintf(":%d", port))
	if p.KeyFile != "" {
		parts = append(parts, shortenPath(p.KeyFile))
	}
	if p.BastionHost != "" {
		parts = append(parts, "via "+p.BastionHost)
	}
	return strings.Join(parts, "  ")
}

// ─── Storage ──────────────────────────────────────────────────────────────────

func profilesPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, ".lazyansible")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return filepath.Join(dir, "ssh-profiles.json"), nil
}

// Load reads profiles from disk. Returns an empty slice if the file doesn't exist.
func Load() ([]*Profile, error) {
	path, err := profilesPath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var profiles []*Profile
	if err := json.Unmarshal(data, &profiles); err != nil {
		return nil, err
	}
	return profiles, nil
}

// Save writes profiles to disk.
func Save(profiles []*Profile) error {
	path, err := profilesPath()
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(profiles, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

func shortenPath(p string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return p
	}
	return strings.Replace(p, home, "~", 1)
}
