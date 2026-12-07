// Package hooks wires ohmygo into coding-agent lifecycle hooks, so an agent
// cannot end its turn while the Go gate fails.
//
// Today it supports Claude Code's Stop hook: `ohmygo hooks install` adds
// `ohmygo hooks stop` to .claude/settings.json, and `ohmygo hooks stop` runs
// the gate and blocks the stop (exit 2, reasons on stderr) when it fails.
package hooks

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/boracomet/ohmyGO/internal/gate"
	"github.com/boracomet/ohmyGO/internal/initcmd"
)

// StopCommand is the hook command written into settings.
const StopCommand = "ohmygo hooks stop"

// stopTimeoutSec is the hook timeout in Claude Code settings; tests and lint can be slow.
const stopTimeoutSec = 600

// InstallOptions select the settings file.
type InstallOptions struct {
	Project string // write <Project>/.claude/settings.json
	Global  bool   // write ~/.claude/settings.json instead
	Apply   bool   // default is to report only
}

// InstallReport says what install did or would do.
type InstallReport struct {
	Settings string `json:"settings"`
	Action   string `json:"action"` // add, already-installed
	Applied  bool   `json:"applied"`
}

// Install adds the Stop hook to a Claude Code settings file, keeping every other setting.
func Install(o InstallOptions) (*InstallReport, error) {
	dir := o.Project
	if o.Global {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("home dir: %w", err)
		}
		dir = home
	}
	if dir == "" {
		dir = "."
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("resolve %s: %w", dir, err)
	}
	path := filepath.Join(abs, ".claude", "settings.json")
	settings := map[string]any{}
	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		if jsonErr := json.Unmarshal(data, &settings); jsonErr != nil {
			return nil, fmt.Errorf("%s is not valid JSON; fix it first: %w", path, jsonErr)
		}
	case !errors.Is(err, os.ErrNotExist):
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	rep := &InstallReport{Settings: path, Action: "add", Applied: o.Apply}
	if hasStopHook(settings) {
		rep.Action = "already-installed"
		rep.Applied = false
		return rep, nil
	}
	if !o.Apply {
		return rep, nil
	}
	hooksMap, _ := settings["hooks"].(map[string]any) //nolint:errcheck // absent or foreign shape: start fresh below
	if hooksMap == nil {
		if _, exists := settings["hooks"]; exists {
			return nil, fmt.Errorf("%s: \"hooks\" is not an object", path)
		}
		hooksMap = map[string]any{}
		settings["hooks"] = hooksMap
	}
	stop, _ := hooksMap["Stop"].([]any) //nolint:errcheck // absent: start a new list
	hooksMap["Stop"] = append(stop, map[string]any{
		"hooks": []any{map[string]any{"type": "command", "command": StopCommand, "timeout": stopTimeoutSec}},
	})
	out, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode settings: %w", err)
	}
	if err := initcmd.WriteFile(path, append(out, '\n')); err != nil {
		return nil, err
	}
	return rep, nil
}

func hasStopHook(settings map[string]any) bool {
	hooksMap, _ := settings["hooks"].(map[string]any) //nolint:errcheck // any other shape means no hook
	stop, _ := hooksMap["Stop"].([]any)               //nolint:errcheck // any other shape means no hook
	for _, group := range stop {
		g, _ := group.(map[string]any) //nolint:errcheck // skip foreign entries
		list, _ := g["hooks"].([]any)  //nolint:errcheck // skip foreign entries
		for _, h := range list {
			m, _ := h.(map[string]any)      //nolint:errcheck // skip foreign entries
			cmd, _ := m["command"].(string) //nolint:errcheck // skip foreign entries
			if strings.Contains(cmd, StopCommand) {
				return true
			}
		}
	}
	return false
}

// stopInput is the part of Claude Code's Stop hook payload this hook reads.
type stopInput struct {
	CWD            string `json:"cwd"`
	StopHookActive bool   `json:"stop_hook_active"`
}

// Stop runs the gate for a Stop hook. It returns the process exit code: 0 lets
// the agent stop, 2 blocks it and stderr tells the agent what to fix.
func Stop(stdin io.Reader, stderr io.Writer, timeout time.Duration) int {
	var in stopInput
	if err := json.NewDecoder(stdin).Decode(&in); err != nil && !errors.Is(err, io.EOF) {
		_, _ = fmt.Fprintf(stderr, "ohmygo hooks stop: bad hook input: %v\n", err) //nolint:errcheck // best effort
		return 0                                                                   // never trap the agent on our own bug
	}
	// A previous block already sent the agent back once; do not loop forever.
	if in.StopHookActive {
		return 0
	}
	cwd := in.CWD
	if cwd == "" {
		cwd = "."
	}
	if _, err := os.Stat(filepath.Join(cwd, "go.mod")); err != nil {
		return 0 // not a Go module: nothing to gate
	}
	rep := gate.Run(gate.Options{CWD: cwd, Timeout: timeout})
	if rep.ExitCode == 0 {
		return 0
	}
	var b strings.Builder
	b.WriteString("ohmygo gate failed; fix these before finishing (or tell the user why you cannot):\n")
	if rep.Error != "" {
		b.WriteString("- " + rep.Error + "\n")
	}
	for _, s := range rep.Steps {
		if s.Status != gate.Fail {
			continue
		}
		fmt.Fprintf(&b, "- %s failed (%s)\n", s.Name, s.Command)
		if s.Output != "" {
			b.WriteString(indent(truncate(s.Output, 40)))
		}
	}
	_, _ = io.WriteString(stderr, b.String()) //nolint:errcheck // best effort
	return 2
}

func truncate(s string, maxLines int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > maxLines {
		lines = append(lines[:maxLines], fmt.Sprintf("... %d more lines", len(lines)-maxLines))
	}
	return strings.Join(lines, "\n")
}

func indent(s string) string {
	return "    " + strings.ReplaceAll(s, "\n", "\n    ") + "\n"
}
