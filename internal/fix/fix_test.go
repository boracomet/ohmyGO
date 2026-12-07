package fix

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const src = `package x

import (
	"errors"
	"fmt"
)

func A(err error) error { return fmt.Errorf("open %s: %v", "f", err) }

func B(err error) error { return fmt.Errorf("already wrapped: %w", err) }

func C(err, err2 error) error { return fmt.Errorf("%v and %v", err, err2) }

func D(err error) error { return fmt.Errorf("padded %10v", err) }

func E(readErr error) error { return fmt.Errorf(` + "`raw: %s`" + `, readErr) }

func F(n int) error { return fmt.Errorf("n=%d", n) }

var _ = errors.New
`

func TestFixErrorfWrap(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "x.go")
	if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	rep, err := Run(Options{CWD: dir})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Changes) != 2 {
		t.Fatalf("changes = %+v, want A and E", rep.Changes)
	}
	if b, _ := os.ReadFile(p); string(b) != src { //nolint:errcheck // compared below
		t.Fatal("dry run wrote the file")
	}
	if _, err = Run(Options{CWD: dir, Apply: true}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	got := string(b)
	for _, want := range []string{`"open %s: %w", "f", err`, "`raw: %w`, readErr", `"%v and %v", err, err2`, `"padded %10v", err`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in:\n%s", want, got)
		}
	}
	if rep, _ := Run(Options{CWD: dir}); len(rep.Changes) != 0 { //nolint:errcheck // idempotence check
		t.Fatalf("second run still finds %+v", rep.Changes)
	}
}
