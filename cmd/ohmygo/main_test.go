package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestScaffoldAuditEndToEnd(t *testing.T) {
	dir := t.TempDir()
	for _, kind := range []string{"cli", "lib", "service", "workspace", "gui"} {
		var out, errb bytes.Buffer
		if code := run([]string{"new", kind, "demo-" + kind, "--cwd", dir}, &out, &errb); code != 0 {
			t.Fatalf("new %s: code %d: %s", kind, code, errb.String())
		}
		projDir := filepath.Join(dir, "demo-"+kind)
		out.Reset()
		if code := run([]string{"audit", "--cwd", projDir}, &out, &errb); code != 0 {
			t.Fatalf("audit %s: code %d: %s", kind, code, out.String())
		}
		if kind == "gui" {
			// The gui blueprint needs MyGo from the network and Go 1.27.3+;
			// set OHMYGO_NET_TESTS=1 to build and test it too.
			if os.Getenv("OHMYGO_NET_TESTS") == "" {
				continue
			}
			for _, args := range [][]string{{"mod", "tidy"}, {"test", "./..."}} {
				cmd := exec.CommandContext(context.Background(), "go", args...)
				cmd.Dir = projDir
				if b, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("go %v gui: %v\n%s", args, err, b)
				}
			}
			continue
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

func TestNewDryRunWritesNothing(t *testing.T) {
	dir := t.TempDir()
	var out, errb bytes.Buffer
	if code := run([]string{"new", "cli", "demo", "--cwd", dir, "--dry-run", "--json"}, &out, &errb); code != 0 {
		t.Fatalf("code %d: %s", code, errb.String())
	}
	var rep struct {
		DryRun bool     `json:"dry_run"`
		Files  []string `json:"files"`
	}
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}
	if !rep.DryRun || len(rep.Files) == 0 {
		t.Fatalf("report %+v", rep)
	}
	if _, err := os.Stat(filepath.Join(dir, "demo")); !os.IsNotExist(err) {
		t.Fatalf("dry run created the project: %v", err)
	}
}

func TestVersion(t *testing.T) {
	for _, args := range [][]string{{"version"}, {"--version"}, {"-v"}} {
		var out, errb bytes.Buffer
		if code := run(args, &out, &errb); code != 0 || !strings.HasPrefix(out.String(), "ohmygo ") {
			t.Fatalf("%v: code %d, out %q", args, code, out.String())
		}
	}
}
