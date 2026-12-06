package main

import (
	"bytes"
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestScaffoldAuditEndToEnd(t *testing.T) {
	dir := t.TempDir()
	for _, kind := range []string{"cli", "lib", "service", "workspace"} {
		var out, errb bytes.Buffer
		if code := run([]string{"new", kind, "demo-" + kind, "--cwd", dir}, &out, &errb); code != 0 {
			t.Fatalf("new %s: code %d: %s", kind, code, errb.String())
		}
		projDir := filepath.Join(dir, "demo-"+kind)
		out.Reset()
		if code := run([]string{"audit", "--cwd", projDir}, &out, &errb); code != 0 {
			t.Fatalf("audit %s: code %d: %s", kind, code, out.String())
		}
		if kind == "workspace" {
			for _, sub := range []string{"app", "lib"} {
				cmd := exec.CommandContext(context.Background(), "go", "test", "./...")
				cmd.Dir = filepath.Join(projDir, sub)
				if b, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("go test workspace/%s: %v\n%s", sub, err, b)
				}
			}
			continue
		}
		cmd := exec.CommandContext(context.Background(), "go", "test", "./...")
		cmd.Dir = projDir
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go test %s: %v\n%s", kind, err, b)
		}
	}
}

func TestUnknownCommandAndHelp(t *testing.T) {
	var out, errb bytes.Buffer
	if run([]string{"bogus"}, &out, &errb) != 2 {
		t.Fatal("unknown command must exit 2")
	}
	out.Reset()
	if run([]string{"help"}, &out, &errb) != 0 || !strings.Contains(out.String(), "Usage:") {
		t.Fatal("help must print usage")
	}
}
