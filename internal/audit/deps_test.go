package audit

import (
	"context"
	"os/exec"
	"strings"
	"testing"
)

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(context.Background(), "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(cmd.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

const baseMod = `module example.com/app

go 1.22

require github.com/old/dep v1.0.0

require golang.org/x/sync v0.7.0 // indirect
`

const changedMod = `module example.com/app

go 1.22

require (
	github.com/old/dep v1.0.0
	github.com/new/dep v1.2.3
	golang.org/x/sync v0.8.0 // was indirect at HEAD; already in the build graph
	golang.org/x/text v0.16.0
	github.com/allowed/one v0.1.0
	github.com/sneaky/transitive v0.1.0 // indirect
)
`

func TestNewDependency(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	write(t, dir, "go.mod", baseMod)
	git(t, dir, "add", "go.mod")
	git(t, dir, "commit", "-q", "-m", "base")

	// Unchanged go.mod: nothing to report.
	rep, err := Run(Options{CWD: dir})
	if err != nil {
		t.Fatal(err)
	}
	if n := rules(rep)["NEW_DEPENDENCY"]; n != 0 {
		t.Fatalf("clean go.mod flagged %d times: %+v", n, rep.Findings)
	}

	write(t, dir, "go.mod", changedMod)
	write(t, dir, ".ohmygo/project.json", `{"allowed_modules": ["github.com/allowed/"]}`)
	rep, err = Run(Options{CWD: dir})
	if err != nil {
		t.Fatal(err)
	}
	var flagged []string
	for _, f := range rep.Findings {
		if f.Rule == "NEW_DEPENDENCY" {
			flagged = append(flagged, strings.Fields(strings.TrimPrefix(f.Message, "new third-party module "))[0])
		}
	}
	if strings.Join(flagged, ",") != "github.com/new/dep,golang.org/x/text" {
		t.Fatalf("flagged %v, want github.com/new/dep and golang.org/x/text: %+v", flagged, rep.Findings)
	}
	if rep.Blocking {
		t.Fatal("NEW_DEPENDENCY is a warning; it must block only with --strict")
	}
	if rep, err = Run(Options{CWD: dir, Strict: true}); err != nil || !rep.Blocking {
		t.Fatalf("strict run should block: %v %+v", err, rep)
	}

	// Committing the change moves the baseline; an explicit older base still sees it.
	git(t, dir, "commit", "-q", "-am", "add deps")
	if rep, err = Run(Options{CWD: dir}); err != nil || rules(rep)["NEW_DEPENDENCY"] != 0 {
		t.Fatalf("committed deps should not be flagged against HEAD: %v %+v", err, rep)
	}
	if rep, err = Run(Options{CWD: dir, BaseRef: "HEAD~1"}); err != nil || rules(rep)["NEW_DEPENDENCY"] != 2 {
		t.Fatalf("--base HEAD~1 should flag 2 deps: %v %+v", err, rep)
	}
}

func TestNewDependencyNoBaseline(t *testing.T) {
	dir := t.TempDir() // no git repository: the rule has no baseline and stays silent
	write(t, dir, "go.mod", changedMod)
	rep, err := Run(Options{CWD: dir})
	if err != nil {
		t.Fatal(err)
	}
	if n := rules(rep)["NEW_DEPENDENCY"]; n != 0 {
		t.Fatalf("no baseline should mean no findings, got %d", n)
	}
}

func TestParseRequires(t *testing.T) {
	got := parseRequires([]byte(changedMod))
	if len(got) != 6 || got[0].path != "github.com/old/dep" || got[0].line != 6 || !got[5].indirect || got[2].indirect {
		t.Fatalf("unexpected parse: %+v", got)
	}
}
