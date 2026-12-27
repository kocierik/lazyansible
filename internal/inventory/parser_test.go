package inventory

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestParseYAMLFlatGroups(t *testing.T) {
	dir := t.TempDir()
	content := `groupename:
  hosts:
    client1:
      ansible_host: 192.168.1.100
      flatpak_user: alice
    client2:
      ansible_host: client2.blackwall.lan
      flatpak_user: bob
`
	p := filepath.Join(dir, "inventory.yml")
	if err := os.WriteFile(p, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	inv, err := Parse(p)
	if err != nil {
		t.Fatal("Parse error:", err)
	}

	if len(inv.Hosts) != 2 {
		t.Errorf("expected 2 hosts, got %d", len(inv.Hosts))
	}
	if _, ok := inv.Hosts["client1"]; !ok {
		t.Error("missing host client1")
	}
	if _, ok := inv.Hosts["client2"]; !ok {
		t.Error("missing host client2")
	}
	if _, ok := inv.Groups["groupename"]; !ok {
		t.Error("missing group groupename")
	}
	if h := inv.Hosts["client1"]; h != nil {
		if h.Vars["ansible_host"] != "192.168.1.100" {
			t.Errorf("client1 ansible_host = %q, want 192.168.1.100", h.Vars["ansible_host"])
		}
	}
}

func TestParseYAMLStandardAllFormat(t *testing.T) {
	dir := t.TempDir()
	content := `all:
  hosts:
    server1:
      ansible_host: 10.0.0.1
  children:
    webservers:
      hosts:
        web1:
          ansible_host: 10.0.0.10
        web2:
          ansible_host: 10.0.0.11
    dbservers:
      hosts:
        db1:
          ansible_host: 10.0.0.20
`
	p := filepath.Join(dir, "inventory.yml")
	if err := os.WriteFile(p, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	inv, err := Parse(p)
	if err != nil {
		t.Fatal("Parse error:", err)
	}

	if len(inv.Hosts) != 4 {
		t.Errorf("expected 4 hosts, got %d", len(inv.Hosts))
	}
	if _, ok := inv.Groups["webservers"]; !ok {
		t.Error("missing group webservers")
	}
	if _, ok := inv.Groups["dbservers"]; !ok {
		t.Error("missing group dbservers")
	}
	if _, ok := inv.Hosts["server1"]; !ok {
		t.Error("missing host server1")
	}
}

func TestParseYAMLMultipleFlatGroups(t *testing.T) {
	dir := t.TempDir()
	content := `webservers:
  hosts:
    web1:
      ansible_host: 10.0.0.10
    web2:
      ansible_host: 10.0.0.11
dbservers:
  hosts:
    db1:
      ansible_host: 10.0.0.20
`
	p := filepath.Join(dir, "inventory.yml")
	if err := os.WriteFile(p, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	inv, err := Parse(p)
	if err != nil {
		t.Fatal("Parse error:", err)
	}

	if len(inv.Hosts) != 3 {
		t.Errorf("expected 3 hosts, got %d", len(inv.Hosts))
	}
	if _, ok := inv.Groups["webservers"]; !ok {
		t.Error("missing group webservers")
	}
	if _, ok := inv.Groups["dbservers"]; !ok {
		t.Error("missing group dbservers")
	}
}

func TestParseJSONFlatGroups(t *testing.T) {
	dir := t.TempDir()
	content := `{
  "groupename": {
    "hosts": {
      "client1": {
        "ansible_host": "192.168.1.100",
        "flatpak_user": "alice"
      },
      "client2": {
        "ansible_host": "client2.blackwall.lan",
        "flatpak_user": "bob"
      }
    }
  }
}`
	p := filepath.Join(dir, "inventory.json")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	inv, err := Parse(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(inv.Hosts) != 2 {
		t.Errorf("expected 2 hosts, got %d", len(inv.Hosts))
	}
	if _, ok := inv.Groups["groupename"]; !ok {
		t.Error("missing group groupename")
	}
}

func TestParseJSONStandardAllFormat(t *testing.T) {
	dir := t.TempDir()
	content := `{
  "all": {
    "hosts": {
      "server1": { "ansible_host": "10.0.0.1" }
    },
    "children": {
      "webservers": {
        "hosts": {
          "web1": { "ansible_host": "10.0.0.10", "http_port": 8080 }
        }
      }
    }
  }
}`
	p := filepath.Join(dir, "inventory.json")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	inv, err := Parse(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(inv.Hosts) != 2 {
		t.Errorf("expected 2 hosts, got %d", len(inv.Hosts))
	}
	if h := inv.Hosts["web1"]; h == nil || h.Vars["http_port"] != "8080" {
		var got string
		if h != nil {
			got = h.Vars["http_port"]
		}
		t.Errorf("web1 http_port = %q, want 8080", got)
	}
}

func write(t *testing.T, path, content string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestParseINISyntax(t *testing.T) {
	dir := t.TempDir()
	p := write(t, filepath.Join(dir, "hosts"), `lonely:2222
[web] # front
web[08:10].lan ansible_ssh_common_args="-o A=1 -o B=2"  # comment
[db]
db-[a:c]
[prod:children]
web
db
[prod:vars]
motd="hello world"
`)
	write(t, filepath.Join(dir, "group_vars", "all"), "from_all: 1\nwho: all\n")
	write(t, filepath.Join(dir, "group_vars", "prod.yml"), "who: prod\n")
	write(t, filepath.Join(dir, "group_vars", "web.yml"), "who: web\n")
	write(t, filepath.Join(dir, "group_vars", "ghost.yml"), "who: ghost\n")
	write(t, filepath.Join(dir, "host_vars", "web09.lan"), "who: me\n")
	inv, err := Parse(p)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(inv.Hosts); got != 7 {
		t.Errorf("hosts = %d, want 7: %v", got, inv.Groups["all"].Hosts)
	}
	if got := inv.Hosts["web08.lan"].Vars["ansible_ssh_common_args"]; got != "-o A=1 -o B=2" {
		t.Errorf("quoted var = %q", got)
	}
	if inv.Hosts["lonely"] == nil || inv.Hosts["lonely"].Vars["ansible_port"] != "2222" {
		t.Error("host:port not split")
	}
	if got := len(inv.GroupHosts("prod")); got != 6 {
		t.Errorf("prod hosts = %d, want 6", got)
	}
	if inv.Groups["ghost"] != nil {
		t.Error("group_vars must not create groups")
	}
	for host, want := range map[string]string{"web08.lan": "web", "web09.lan": "me", "db-a": "prod", "lonely": "all"} {
		vars := map[string]string{}
		for _, v := range inv.EffectiveVars(host, true) {
			vars[v.Key] = v.Value
		}
		if vars["who"] != want || vars["from_all"] != "1" {
			t.Errorf("%s: vars = %v, want who=%s", host, vars, want)
		}
	}
	if inv.Groups["prod"].Vars["motd"] != "hello world" {
		t.Errorf("motd = %q", inv.Groups["prod"].Vars["motd"])
	}
}

func TestParseDirectoryAndStableOrder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "prod")
	write(t, filepath.Join(dir, "a.ini"), "[web]\nw1\n")
	write(t, filepath.Join(dir, "b.yml"), "all:\n  children:\n    db: {hosts: {d2: , d1: }}\n    app: {hosts: {a1: }}\n    cache:\n")
	write(t, filepath.Join(dir, "group_vars", "web.yml"), "x: 1\n")
	for i := 0; i < 10; i++ {
		inv, err := Parse(dir)
		if err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprint(inv.OrderedGroups, inv.Groups["all"].Hosts); got != "[all web app cache db] [w1 a1 d1 d2]" {
			t.Fatalf("got %s", got)
		}
		if inv.Groups["web"].Vars["x"] != "1" {
			t.Fatal("group_vars inside the directory not loaded")
		}
	}
}

func TestParseRejectsPlaybooksAndScripts(t *testing.T) {
	dir := t.TempDir()
	if _, err := Parse(write(t, filepath.Join(dir, "site.yml"), "- hosts: all\n")); err == nil {
		t.Error("a playbook is not an inventory")
	}
	if _, err := Parse(write(t, filepath.Join(dir, "dyn"), "#!/usr/bin/env python3\nprint(1)\n")); err == nil {
		t.Error("a script is not an INI inventory")
	}
}

func TestDiscoverPlaybooks(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "files") // a name that is skipped when nested
	write(t, filepath.Join(dir, "a", "site.yml"), "- hosts: [web, db]\n  tags: one, two\n")
	write(t, filepath.Join(dir, "b", "site.yml"), "- ansible.builtin.import_playbook: x.yml\n")
	write(t, filepath.Join(dir, "vars", "x.yml"), "- hosts: all\n")
	pbs, err := DiscoverPlaybooks(dir)
	if err != nil || len(pbs) != 2 {
		t.Fatalf("got %d playbooks, err %v", len(pbs), err)
	}
	if got := fmt.Sprint(filepath.ToSlash(pbs[0].Name), pbs[0].Hosts, pbs[0].Tags); got != "a/site[web db] [one two]" {
		t.Errorf("got %s", got)
	}
}
