package hooks

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInstallMergesAndIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	existing := `{"model":"opus","hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"echo hi"}]}]}}`
	if err := os.WriteFile(p, []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}
	rep, err := Install(InstallOptions{Project: dir})
	if err != nil || rep.Action != "add" || rep.Applied {
		t.Fatalf("dry run: %v %+v", err, rep)
	}
	if b, _ := os.ReadFile(p); string(b) != existing { //nolint:errcheck // compared
		t.Fatal("dry run wrote settings")
	}
	if _, err = Install(InstallOptions{Project: dir, Apply: true}); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got["model"] != "opus" || !strings.Contains(string(b), "PreToolUse") || !strings.Contains(string(b), StopCommand) {
		t.Fatalf("settings lost or missing data:\n%s", b)
	}
	rep, err = Install(InstallOptions{Project: dir, Apply: true})
	if err != nil || rep.Action != "already-installed" {
		t.Fatalf("second install: %v %+v", err, rep)
	}
	if n := strings.Count(mustRead(t, p), StopCommand); n != 1 {
		t.Fatalf("hook written %d times", n)
	}
}

func mustRead(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestStop(t *testing.T) {
	var stderr bytes.Buffer
	notGo := t.TempDir()
	if code := Stop(strings.NewReader(`{"cwd":"`+notGo+`"}`), &stderr, time.Minute); code != 0 {
		t.Fatalf("non-Go dir: code %d", code)
	}

	bad := t.TempDir()
	if err := os.WriteFile(filepath.Join(bad, "go.mod"), []byte("module bad\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bad, "bad.go"), []byte("package bad\n\nfunc F()  { panic(\"boom\") }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	in := `{"cwd":"` + bad + `","stop_hook_active":false}`
	if code := Stop(strings.NewReader(in), &stderr, time.Minute); code != 2 {
		t.Fatalf("failing gate: code %d, stderr %s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "audit failed") {
		t.Fatalf("stderr does not name the failing step:\n%s", stderr.String())
	}
	if code := Stop(strings.NewReader(`{"cwd":"`+bad+`","stop_hook_active":true}`), &stderr, time.Minute); code != 0 {
		t.Fatal("must not block twice in a row")
	}
}
