package mcp

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestServe(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module x\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "x.go"), []byte("package x\n\nfunc F() { panic(\"boom\") }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	call, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 3, "method": "tools/call",
		"params": map[string]any{"name": "audit", "arguments": map[string]any{"cwd": dir}},
	})
	if err != nil {
		t.Fatal(err)
	}
	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		string(call),
		`{"jsonrpc":"2.0","id":"x","method":"nope"}`,
	}, "\n") + "\n"
	var out bytes.Buffer
	if err := Serve(strings.NewReader(in), &out, "test"); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 4 {
		t.Fatalf("want 4 responses (no reply to the notification), got %d:\n%s", len(lines), out.String())
	}
	var resp []map[string]any
	for _, l := range lines {
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatal(err)
		}
		resp = append(resp, m)
	}
	if v := resp[0]["result"].(map[string]any)["protocolVersion"]; v != "2025-03-26" { //nolint:forcetypeassert // test
		t.Fatalf("protocolVersion %v", v)
	}
	if n := len(resp[1]["result"].(map[string]any)["tools"].([]any)); n != 6 { //nolint:forcetypeassert // test
		t.Fatalf("tools = %d", n)
	}
	res := resp[2]["result"].(map[string]any)                                               //nolint:forcetypeassert // test
	text := res["content"].([]any)[0].(map[string]any)["text"].(string)                     //nolint:forcetypeassert // test
	if isErr, _ := res["isError"].(bool); !isErr || !strings.Contains(text, "PROD_PANIC") { //nolint:errcheck // test

		t.Fatalf("audit call: %v", res)
	}
	if resp[3]["error"].(map[string]any)["code"].(float64) != -32601 { //nolint:forcetypeassert // test
		t.Fatalf("unknown method: %v", resp[3])
	}
}
