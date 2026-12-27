package ssh

import "testing"

func TestToExtraVarsRaw(t *testing.T) {
	p := Profile{User: "ops", KeyFile: "/k/my key", BastionHost: "jump", ExtraArgs: "-o X=1"}
	want := `ansible_user=ops ansible_ssh_private_key_file="/k/my key" ansible_ssh_common_args="-o ProxyJump=jump -o X=1"`
	if got := p.ToExtraVarsRaw(); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestSaveLoad(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	if err := Save([]*Profile{{Name: "a"}}); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(); err != nil || len(got) != 1 || got[0].Name != "a" {
		t.Errorf("got %v, %v", got, err)
	}
}
