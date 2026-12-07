// Package install copies the embedded ohmygo skill into coding-agent skill directories.
package install

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/boracomet/ohmyGO/skills"
)

// Result is one installation outcome.
type Result struct {
	Agent string `json:"agent"`
	Path  string `json:"path"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

type agent struct {
	name, detectDir, skillsDir string
	// always installs even when detectDir is missing. The shared .agents
	// directory has no owning app to create it, yet agents such as Pi and
	// DeepSeek Harness read skills from it.
	always bool
}

func agents() []agent {
	return []agent{
		{"claude", ".claude", ".claude/skills", false},
		{"codex", ".codex", ".codex/skills", false},
		{"gemini", ".gemini", ".gemini/skills", false},
		{"cursor", ".cursor", ".cursor/skills", false},
		{"opencode", ".config/opencode", ".config/opencode/skills", false},
		{"agents", ".agents", ".agents/skills", true},
	}
}

// Options select where to install.
type Options struct {
	Target  string // single agent name
	All     bool   // every agent dir, even undetected
	Project string // install into <project>/.agents/skills/ohmygo
}

// Run installs the skill and returns one Result per destination.
func Run(opts Options) ([]Result, error) {
	if opts.Project != "" {
		dst := filepath.Join(opts.Project, ".agents", "skills", skills.Root)
		return []Result{copyTo("project", dst)}, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("home dir: %w", err)
	}
	var res []Result
	for _, a := range agents() {
		if opts.Target != "" && opts.Target != a.name {
			continue
		}
		_, statErr := os.Stat(filepath.Join(home, filepath.FromSlash(a.detectDir)))
		if !opts.All && opts.Target == "" && !a.always && statErr != nil {
			continue
		}
		res = append(res, copyTo(a.name, filepath.Join(home, filepath.FromSlash(a.skillsDir), skills.Root)))
	}
	if len(res) == 0 {
		return nil, fmt.Errorf("no matching agent found; use --all, --target NAME or --project DIR")
	}
	return res, nil
}

func copyTo(name, dst string) Result {
	r := Result{Agent: name, Path: dst}
	// Start from an empty skill directory so files a newer release dropped or
	// renamed do not linger next to the current ones. Only a directory named
	// after the skill is ever removed.
	if filepath.Base(dst) == skills.Root {
		if err := os.RemoveAll(dst); err != nil {
			r.Error = fmt.Sprintf("remove old skill: %v", err)
			return r
		}
	}
	err := fs.WalkDir(skills.FS, skills.Root, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel := p[len(skills.Root):]
		out := filepath.Join(dst, filepath.FromSlash(rel))
		if d.IsDir() {
			return os.MkdirAll(out, 0o755)
		}
		data, readErr := fs.ReadFile(skills.FS, p)
		if readErr != nil {
			return readErr
		}
		return os.WriteFile(out, data, 0o644)
	})
	if err != nil {
		r.Error = err.Error()
		return r
	}
	r.OK = true
	return r
}
