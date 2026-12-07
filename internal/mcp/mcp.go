// Package mcp serves ohmygo's commands as Model Context Protocol tools over
// stdio (newline-delimited JSON-RPC 2.0), with no third-party dependencies.
//
//	claude mcp add ohmygo -- ohmygo mcp
package mcp

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/boracomet/ohmyGO/internal/audit"
	"github.com/boracomet/ohmyGO/internal/doctor"
	"github.com/boracomet/ohmyGO/internal/fix"
	"github.com/boracomet/ohmyGO/internal/gate"
	"github.com/boracomet/ohmyGO/internal/scaffold"
)

// protocolVersion is the newest MCP revision this server implements; older
// revisions a client asks for are echoed back, since the tools subset is the same.
const protocolVersion = "2025-06-18"

var knownVersions = map[string]bool{"2025-06-18": true, "2025-03-26": true, "2024-11-05": true}

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type tool struct {
	Name        string                                        `json:"name"`
	Description string                                        `json:"description"`
	InputSchema map[string]any                                `json:"inputSchema"`
	run         func(args json.RawMessage) (any, bool, error) // result, blocking, error
}

func obj(props map[string]any, required ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

var (
	cwdProp    = map[string]any{"type": "string", "description": "Absolute path of the Go module (directory with go.mod)."}
	strictProp = map[string]any{"type": "boolean", "description": "Warnings (audit) or degraded steps (gate) also block."}
)

func decode[T any](raw json.RawMessage) (T, error) {
	var v T
	if len(raw) == 0 {
		return v, nil
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return v, fmt.Errorf("bad arguments: %w", err)
	}
	return v, nil
}

func tools() []tool {
	return []tool{
		{
			Name:        "audit",
			Description: "Zero-compile go/ast scan for Go anti-patterns (ignored errors, production panics, context misuse, leaked goroutines, ...). Returns findings and a 0-100 score. Fix blocking findings before adding features.",
			InputSchema: obj(map[string]any{
				"cwd": cwdProp, "strict": strictProp,
				"exclude": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Path prefixes to skip."},
			}, "cwd"),
			run: func(raw json.RawMessage) (any, bool, error) {
				a, err := decode[struct {
					CWD     string   `json:"cwd"`
					Strict  bool     `json:"strict"`
					Exclude []string `json:"exclude"`
				}](raw)
				if err != nil {
					return nil, false, err
				}
				rep, err := audit.Run(audit.Options{CWD: a.CWD, Strict: a.Strict, Exclude: a.Exclude})
				if err != nil {
					return nil, false, err
				}
				return rep, rep.Blocking, nil
			},
		},
		{
			Name:        "gate",
			Description: "Run the verification gate: audit, gofmt, go vet, golangci-lint, go test -race, govulncheck, go mod tidy -diff. Work is done only when this passes. Missing tools are reported as degraded, never as pass.",
			InputSchema: obj(map[string]any{"cwd": cwdProp, "strict": strictProp}, "cwd"),
			run: func(raw json.RawMessage) (any, bool, error) {
				a, err := decode[struct {
					CWD    string `json:"cwd"`
					Strict bool   `json:"strict"`
				}](raw)
				if err != nil {
					return nil, false, err
				}
				rep := gate.Run(gate.Options{CWD: a.CWD, Strict: a.Strict, Timeout: 5 * time.Minute})
				return rep, rep.ExitCode != 0, nil
			},
		},
		{
			Name:        "doctor",
			Description: "Report the Go toolchain, cache locations and sizes, GOFLAGS conflicts and missing tools for a project.",
			InputSchema: obj(map[string]any{"cwd": cwdProp}, "cwd"),
			run: func(raw json.RawMessage) (any, bool, error) {
				a, err := decode[struct {
					CWD string `json:"cwd"`
				}](raw)
				if err != nil {
					return nil, false, err
				}
				rep := doctor.Run(a.CWD)
				return rep, rep.ExitCode != 0, nil
			},
		},
		{
			Name:        "fix",
			Description: "Apply safe mechanical fixes (fmt.Errorf with %v/%s on an error becomes %w). Lists the changes unless apply is true.",
			InputSchema: obj(map[string]any{"cwd": cwdProp, "apply": map[string]any{"type": "boolean", "description": "Write the changes."}}, "cwd"),
			run: func(raw json.RawMessage) (any, bool, error) {
				a, err := decode[struct {
					CWD   string `json:"cwd"`
					Apply bool   `json:"apply"`
				}](raw)
				if err != nil {
					return nil, false, err
				}
				rep, err := fix.Run(fix.Options{CWD: a.CWD, Apply: a.Apply})
				return rep, false, err
			},
		},
		{
			Name:        "new",
			Description: "Scaffold a lint-clean Go project: cli, lib, service, workspace or gui (MyGo desktop app). Refuses a non-empty directory.",
			InputSchema: obj(map[string]any{
				"kind":    map[string]any{"type": "string", "enum": scaffold.Kinds},
				"name":    map[string]any{"type": "string", "description": "Project and directory name."},
				"parent":  map[string]any{"type": "string", "description": "Absolute path of the directory to create the project in."},
				"module":  map[string]any{"type": "string", "description": "Go module path; defaults to name."},
				"dry_run": map[string]any{"type": "boolean", "description": "List the files without writing them."},
			}, "kind", "name", "parent"),
			run: func(raw json.RawMessage) (any, bool, error) {
				a, err := decode[struct {
					Kind   string `json:"kind"`
					Name   string `json:"name"`
					Parent string `json:"parent"`
					Module string `json:"module"`
					DryRun bool   `json:"dry_run"`
				}](raw)
				if err != nil {
					return nil, false, err
				}
				rep, err := scaffold.Run(scaffold.Options{Kind: a.Kind, Name: a.Name, Parent: a.Parent, Module: a.Module, DryRun: a.DryRun})
				return rep, false, err
			},
		},
		{
			Name:        "list_rules",
			Description: "List every audit rule with its severity and summary.",
			InputSchema: obj(map[string]any{}),
			run: func(json.RawMessage) (any, bool, error) {
				return audit.Rules, false, nil
			},
		},
	}
}

// Serve answers MCP requests from in until it ends.
func Serve(in io.Reader, out io.Writer, version string) error {
	ts := tools()
	byName := map[string]tool{}
	for _, t := range ts {
		byName[t.Name] = t
	}
	enc := json.NewEncoder(out)
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var req request
		if err := json.Unmarshal(line, &req); err != nil {
			if encErr := enc.Encode(response{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{-32700, "parse error"}}); encErr != nil {
				return fmt.Errorf("write: %w", encErr)
			}
			continue
		}
		if len(req.ID) == 0 {
			continue // notification, e.g. notifications/initialized
		}
		resp := response{JSONRPC: "2.0", ID: req.ID}
		resp.Result, resp.Error = handle(req, ts, byName, version)
		if err := enc.Encode(resp); err != nil {
			return fmt.Errorf("write: %w", err)
		}
	}
	if err := sc.Err(); err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("read: %w", err)
	}
	return nil
}

func handle(req request, ts []tool, byName map[string]tool, version string) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		v := protocolVersion
		if json.Unmarshal(req.Params, &p) == nil && knownVersions[p.ProtocolVersion] {
			v = p.ProtocolVersion
		}
		return map[string]any{
			"protocolVersion": v,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "ohmygo", "version": version},
			"instructions":    "Go engineering guardrails. Run audit before changing code, fix blocking findings, and call gate before saying work is done. Report degraded gate steps honestly.",
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": ts}, nil
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, &rpcError{-32602, "invalid params"}
		}
		t, ok := byName[p.Name]
		if !ok {
			return nil, &rpcError{-32602, "unknown tool " + p.Name}
		}
		res, blocking, err := t.run(p.Arguments)
		if err != nil {
			return toolResult(err.Error(), true), nil
		}
		text, err := json.MarshalIndent(res, "", "  ")
		if err != nil {
			return toolResult("encode result: "+err.Error(), true), nil
		}
		return toolResult(string(text), blocking), nil
	default:
		return nil, &rpcError{-32601, "method not found: " + req.Method}
	}
}

func toolResult(text string, isError bool) map[string]any {
	return map[string]any{
		"content": []any{map[string]any{"type": "text", "text": text}},
		"isError": isError,
	}
}
