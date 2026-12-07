package install

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRunDefaultInstallsSharedAgentsDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}

	res, err := Run(Options{})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, r := range res {
		if !r.OK {
			t.Fatalf("%s: %s", r.Agent, r.Error)
		}
		got[r.Agent] = true
	}
	if !got["claude"] || !got["agents"] || len(got) != 2 {
		t.Fatalf("installed %v, want claude and agents only", got)
	}
	if _, err := os.Stat(filepath.Join(home, ".agents", "skills", "ohmygo", "SKILL.md")); err != nil {
		t.Fatalf("shared skill missing: %v", err)
	}
}
