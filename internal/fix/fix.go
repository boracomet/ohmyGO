// Package fix applies safe, mechanical fixes for audit findings.
//
// Today it fixes ERRORF_NO_WRAP: fmt.Errorf("...: %v", err) becomes
// fmt.Errorf("...: %w", err), so errors.Is and errors.As see the cause.
// Every change is local to one string literal and keeps the program's output.
package fix

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Change is one rewrite.
type Change struct {
	Rule   string `json:"rule"`
	File   string `json:"file"`
	Line   int    `json:"line"`
	Before string `json:"before"`
	After  string `json:"after"`
}

// Report is the result of a run.
type Report struct {
	CWD     string   `json:"cwd"`
	Applied bool     `json:"applied"`
	Changes []Change `json:"changes"`
}

// Options control a run.
type Options struct {
	CWD   string
	Apply bool // write files; default is to report only
}

var skipDirs = map[string]bool{".git": true, "vendor": true, "node_modules": true, "testdata": true, ".ohmygo": true}

// Run finds fixable findings below opts.CWD and, with Apply, rewrites the files.
func Run(opts Options) (*Report, error) {
	root, err := filepath.Abs(opts.CWD)
	if err != nil {
		return nil, fmt.Errorf("resolve cwd: %w", err)
	}
	rep := &Report{CWD: root, Applied: opts.Apply, Changes: []Change{}}
	walkErr := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			rel = path
		}
		changes, err := fixFile(path, filepath.ToSlash(rel), opts.Apply)
		if err != nil {
			return err
		}
		rep.Changes = append(rep.Changes, changes...)
		return nil
	})
	if walkErr != nil {
		return nil, fmt.Errorf("walk %s: %w", root, walkErr)
	}
	sort.SliceStable(rep.Changes, func(i, j int) bool {
		a, b := rep.Changes[i], rep.Changes[j]
		if a.File != b.File {
			return a.File < b.File
		}
		return a.Line < b.Line
	})
	return rep, nil
}

type edit struct {
	start, end int
	text       string
}

func fixFile(path, rel string, apply bool) ([]Change, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", rel, err)
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, src, parser.ParseComments)
	if err != nil || ast.IsGenerated(file) {
		return nil, nil //nolint:nilerr // files that do not parse are the audit's job, not fix's
	}
	fmtName := importName(file, "fmt")
	if fmtName == "" {
		return nil, nil
	}
	var edits []edit
	var changes []Change
	ast.Inspect(file, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := c.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Errorf" {
			return true
		}
		if pkgID, isIdent := sel.X.(*ast.Ident); !isIdent || pkgID.Name != fmtName {
			return true
		}
		lit, after, ok := wrapErrorf(c)
		if !ok {
			return true
		}
		start, end := fset.Position(lit.Pos()).Offset, fset.Position(lit.End()).Offset
		edits = append(edits, edit{start, end, after})
		changes = append(changes, Change{
			Rule: "ERRORF_NO_WRAP", File: rel, Line: fset.Position(lit.Pos()).Line,
			Before: lit.Value, After: after,
		})
		return true
	})
	if apply && len(edits) > 0 {
		sort.Slice(edits, func(i, j int) bool { return edits[i].start > edits[j].start })
		out := src
		for _, e := range edits {
			out = append(out[:e.start:e.start], append([]byte(e.text), out[e.end:]...)...)
		}
		if bytes.Equal(out, src) {
			return changes, nil
		}
		info, statErr := os.Stat(path)
		if statErr != nil {
			return nil, fmt.Errorf("stat %s: %w", rel, statErr)
		}
		//nolint:gosec // path comes from walking the user's own module, not from input
		if err := os.WriteFile(path, out, info.Mode().Perm()); err != nil {
			return nil, fmt.Errorf("write %s: %w", rel, err)
		}
	}
	return changes, nil
}

func importName(file *ast.File, path string) string {
	for _, imp := range file.Imports {
		if p, err := strconv.Unquote(imp.Path.Value); err == nil && p == path {
			if imp.Name != nil {
				if imp.Name.Name == "_" || imp.Name.Name == "." {
					return ""
				}
				return imp.Name.Name
			}
			return path
		}
	}
	return ""
}

// isErrName is the audit's heuristic for an error value without type information.
func isErrName(name string) bool {
	return name == "err" || strings.HasSuffix(name, "Err") || strings.HasPrefix(name, "err")
}

// wrapErrorf returns the format literal and its rewritten source when exactly one
// error-named argument is printed with a plain %v or %s and no %w is present.
func wrapErrorf(c *ast.CallExpr) (*ast.BasicLit, string, bool) {
	if len(c.Args) < 2 {
		return nil, "", false
	}
	lit, ok := c.Args[0].(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return nil, "", false
	}
	format, err := strconv.Unquote(lit.Value)
	if err != nil || strings.Contains(format, "%w") {
		return nil, "", false
	}
	verbs, ok := parseVerbs(format)
	if !ok || len(verbs) != len(c.Args)-1 {
		return nil, "", false
	}
	target := -1
	for i, a := range c.Args[1:] {
		if id, ok := a.(*ast.Ident); ok && isErrName(id.Name) {
			if target >= 0 {
				return nil, "", false // more than one error: leave it to a human
			}
			target = i
		}
	}
	if target < 0 {
		return nil, "", false
	}
	v := verbs[target]
	if v.plain != "%v" && v.plain != "%s" {
		return nil, "", false
	}
	newFormat := format[:v.start] + "%w" + format[v.end:]
	if strings.HasPrefix(lit.Value, "`") {
		if strings.Contains(newFormat, "`") {
			return nil, "", false
		}
		return lit, "`" + newFormat + "`", true
	}
	return lit, strconv.Quote(newFormat), true
}

type verb struct {
	start, end int
	plain      string // the verb text, e.g. "%v" or "%-8s"
}

// parseVerbs lists the verbs of a printf format in argument order. It refuses
// formats with explicit argument indexes or * widths, where order is not linear.
func parseVerbs(f string) ([]verb, bool) {
	var vs []verb
	for i := 0; i < len(f); i++ {
		if f[i] != '%' {
			continue
		}
		start := i
		i++
		if i < len(f) && f[i] == '%' {
			continue
		}
		for i < len(f) && strings.IndexByte("+-# 0123456789.", f[i]) >= 0 {
			i++
		}
		if i >= len(f) || f[i] == '[' || f[i] == '*' {
			return nil, false
		}
		vs = append(vs, verb{start: start, end: i + 1, plain: f[start : i+1]})
	}
	return vs, true
}
