package main

import (
	"bytes"
	"encoding/json"
	"testing"
)

// TestDemoScores pins the numbers the README quotes for testdata/demo.
func TestDemoScores(t *testing.T) {
	for _, tc := range []struct {
		dir      string
		score    int
		findings int
		code     int
	}{
		{"../../testdata/demo/before", 70, 9, 2},
		{"../../testdata/demo/after", 100, 0, 0},
	} {
		var out, errb bytes.Buffer
		code := run([]string{"audit", "--json", "--cwd", tc.dir}, &out, &errb)
		var rep struct {
			Score    int   `json:"score"`
			Findings []any `json:"findings"`
		}
		if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
			t.Fatalf("%s: %v\n%s", tc.dir, err, errb.String())
		}
		if code != tc.code || rep.Score != tc.score || len(rep.Findings) != tc.findings {
			t.Errorf("%s: code %d score %d findings %d; README says code %d score %d findings %d",
				tc.dir, code, rep.Score, len(rep.Findings), tc.code, tc.score, tc.findings)
		}
	}
}
