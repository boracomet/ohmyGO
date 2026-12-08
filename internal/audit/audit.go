// Package audit performs a zero-compile, AST-based static scan of Go sources.
package audit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Severity of a finding.
type Severity string

// Severity levels.
const (
	SevError Severity = "error"
	SevWarn  Severity = "warn"
)

// Finding is a single rule violation.
type Finding struct {
	Rule     string   `json:"rule"`
	Severity Severity `json:"severity"`
	File     string   `json:"file"`
	Line     int      `json:"line"`
	Message  string   `json:"message"`
}

// Waiver silences a rule, optionally only below a path prefix.
type Waiver struct {
	Rule   string `json:"rule"`
	Path   string `json:"path,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// ProjectConfig is the subset of .ohmygo/project.json audit reads.
type ProjectConfig struct {
	Waivers []Waiver `json:"waivers"`
	// AllowedModules are module paths NEW_DEPENDENCY never flags. An entry
	// ending in "/" allows every module below it (e.g. "golang.org/x/").
	AllowedModules []string `json:"allowed_modules"`
}

// Report is the audit result.
type Report struct {
	CWD      string    `json:"cwd"`
	Score    int       `json:"score"`
	Files    int       `json:"files_scanned"`
	Errors   int       `json:"errors"`
	Warnings int       `json:"warnings"`
	Waived   int       `json:"waived"`
	Blocking bool      `json:"blocking"`
	Findings []Finding `json:"findings"`
}

// Options control a run.
type Options struct {
	CWD     string
	Strict  bool     // warnings also block
	Exclude []string // slash-separated path prefixes (relative to CWD) to skip
	// BaseRef is the git revision whose go.mod is the NEW_DEPENDENCY baseline
	// (e.g. origin/main in CI). Empty means HEAD.
	BaseRef string
}

// RuleDoc describes a rule for --list-rules.
type RuleDoc struct {
	ID       string
	Severity Severity
	Summary  string
}

// Rules lists every rule the audit implements.
var Rules = []RuleDoc{
	{"PROD_PANIC", SevError, "panic() in non-main, non-test code (except Must* helpers)"},
	{"MUTEX_COPY", SevError, "sync.Mutex/RWMutex/WaitGroup/Once/Cond passed or received by value"},
	{"DEFER_IN_LOOP", SevError, "defer inside a for/range body (runs at function exit, leaks resources)"},
	{"BLANK_ERROR_DROP", SevWarn, "error discarded into _: `_ = f()`, or `x, _ := f()` for well-known fallible calls (Open, ReadFile, Atoi, Unmarshal, ...)"},
	{"CTX_BACKGROUND", SevWarn, "context.Background()/TODO() inside a function that already has a ctx"},
	{"CTX_NOT_FIRST", SevWarn, "context.Context parameter that is not the first parameter"},
	{"ERRORF_NO_WRAP", SevWarn, "fmt.Errorf formats an error without %w"},
	{"INIT_SIDE_EFFECT", SevWarn, "func init() in a non-main, non-test package"},
	{"ANY_DENSITY", SevWarn, "file with many interface{}/any types"},
	{"TIME_AFTER_IN_LOOP", SevWarn, "time.After in a loop allocates a timer per iteration"},
	{"GOROUTINE_NO_STOP", SevWarn, "go func with an infinite for loop and no ctx/done/return exit"},
	{"PRINT_IN_LIB", SevWarn, "fmt.Print* in a library package (use log/slog or return values)"},
	{"NOLINT_NO_REASON", SevWarn, "//nolint without an explanation"},
	{"LOOPVAR_CAPTURE", SevWarn, "closure captures loop variable and go.mod go < 1.22"},
	{"REPLACE_DIRECTIVE", SevWarn, "replace directive in go.mod"},
	{"LOCAL_REPLACE", SevError, "go.mod replace points to a local path outside the repository"},
	{"NEW_DEPENDENCY", SevWarn, "direct third-party module required in go.mod that is not in the git baseline (HEAD or --base) or allowed_modules"},
	{"DEBUG_OR_STUB", SevWarn, "builtin print/println, or panic(\"TODO\"/\"not implemented\") left in non-test code"},
}

const anyThreshold = 8

// errorReturning lists well-known callees whose last result is an error.
var errorReturning = map[string]bool{
	"Open": true, "OpenFile": true, "Create": true, "ReadFile": true, "WriteFile": true,
	"ReadAll": true, "ReadDir": true, "Stat": true, "Atoi": true, "ParseInt": true,
	"ParseUint": true, "ParseFloat": true, "ParseBool": true, "Marshal": true,
	"MarshalIndent": true, "Unmarshal": true, "Decode": true, "Encode": true, "Copy": true,
	"Mkdir": true, "MkdirAll": true, "Remove": true, "Rename": true, "Getwd": true,
	"Abs": true, "Rel": true,
}

var skipDirs = map[string]bool{
	".git": true, "vendor": true, "node_modules": true, "testdata": true, ".ohmygo": true,
}

var nolintRe = regexp.MustCompile(`//\s*nolint(:[\w,-]+)?\s*(//\s*\S.*)?$`)

// Run audits every Go file below opts.CWD.
func Run(opts Options) (*Report, error) {
	root, err := filepath.Abs(opts.CWD)
	if err != nil {
		return nil, fmt.Errorf("resolve cwd: %w", err)
	}
	cfg := loadConfig(root)
	goMinor := goDirectiveMinor(root)
	rep := &Report{CWD: root, Findings: []Finding{}}
	var all []Finding

	ignored := gitignoredDirs(root)
	walkErr := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path == root {
				return nil
			}
			relDir, _ := filepath.Rel(root, path) //nolint:errcheck // path is under root
			relDir = filepath.ToSlash(relDir)
			if skipDirs[d.Name()] || ignored[d.Name()] || excluded(opts.Exclude, relDir) {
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
		rel = filepath.ToSlash(rel)
		fnds, scanned := auditFile(path, rel, goMinor)
		if scanned {
			rep.Files++
		}
		all = append(all, fnds...)
		return nil
	})
	if walkErr != nil {
		return nil, fmt.Errorf("walk %s: %w", root, walkErr)
	}
	repo := repoRoot(root)
	all = append(all, auditGoMod(root, repo)...)
	all = append(all, auditNewDeps(root, repo, opts.BaseRef, cfg.AllowedModules)...)

	for _, f := range all {
		if waived(cfg, f) {
			rep.Waived++
			continue
		}
		rep.Findings = append(rep.Findings, f)
		if f.Severity == SevError {
			rep.Errors++
		} else {
			rep.Warnings++
		}
	}
	sort.Slice(rep.Findings, func(i, j int) bool {
		a, b := rep.Findings[i], rep.Findings[j]
		if a.File != b.File {
			return a.File < b.File
		}
		return a.Line < b.Line
	})
	rep.Score = max(0, 100-rep.Errors*8-rep.Warnings*2)
	rep.Blocking = rep.Errors > 0 || (opts.Strict && rep.Warnings > 0)
	return rep, nil
}

// excluded reports whether rel (a slash path) is at or below any exclude prefix.
func excluded(prefixes []string, rel string) bool {
	for _, p := range prefixes {
		p = strings.Trim(filepath.ToSlash(p), "/")
		if p != "" && (rel == p || strings.HasPrefix(rel, p+"/")) {
			return true
		}
	}
	return false
}

// gitignoredDirs returns plain directory names ("build/", "tmp") from the root
// .gitignore; patterns with wildcards or slashes in the middle are ignored.
func gitignoredDirs(root string) map[string]bool {
	m := map[string]bool{}
	data, err := os.ReadFile(filepath.Join(root, ".gitignore"))
	if err != nil {
		return m
	}
	for _, line := range strings.Split(string(data), "\n") {
		l := strings.TrimSpace(line)
		if l == "" || strings.HasPrefix(l, "#") || strings.HasPrefix(l, "!") {
			continue
		}
		l = strings.Trim(l, "/")
		if l == "" || strings.ContainsAny(l, "*?[/.") {
			continue
		}
		m[l] = true
	}
	return m
}

func loadConfig(root string) ProjectConfig {
	var cfg ProjectConfig
	data, err := os.ReadFile(filepath.Join(root, ".ohmygo", "project.json"))
	if err != nil {
		return cfg
	}
	// A malformed config simply means no waivers; doctor reports config problems.
	if err := json.Unmarshal(data, &cfg); err != nil {
		return ProjectConfig{}
	}
	return cfg
}

func waived(cfg ProjectConfig, f Finding) bool {
	for _, w := range cfg.Waivers {
		if w.Rule != f.Rule {
			continue
		}
		if w.Path == "" || strings.HasPrefix(f.File, strings.TrimPrefix(w.Path, "./")) {
			return true
		}
	}
	return false
}

// goDirectiveMinor returns N from "go 1.N" in go.mod, or 99 when unknown.
func goDirectiveMinor(root string) int {
	data, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return 99
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == "go" {
			parts := strings.Split(fields[1], ".")
			if len(parts) >= 2 {
				if n, convErr := strconv.Atoi(parts[1]); convErr == nil {
					return n
				}
			}
		}
	}
	return 99
}

// repoRoot returns the nearest directory at or above root that holds .git,
// or root itself when there is none.
func repoRoot(root string) string {
	for d := root; ; {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return d
		}
		parent := filepath.Dir(d)
		if parent == d {
			return root
		}
		d = parent
	}
}

// localReplaceTarget returns the local path a replace line points to, or "".
func localReplaceTarget(line string) string {
	_, after, ok := strings.Cut(line, "=>")
	if !ok {
		return ""
	}
	fields := strings.Fields(after)
	if len(fields) == 0 {
		return ""
	}
	t := fields[0]
	if strings.HasPrefix(t, "./") || strings.HasPrefix(t, "../") || t == "." || t == ".." || filepath.IsAbs(t) {
		return t
	}
	return ""
}

func replaceFinding(root, repo, line string, n int) Finding {
	if t := localReplaceTarget(line); t != "" {
		abs := t
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(root, filepath.FromSlash(t))
		}
		if rel, err := filepath.Rel(repo, abs); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return Finding{
				Rule: "LOCAL_REPLACE", Severity: SevError, File: "go.mod", Line: n,
				Message: "replace points to " + t + ", outside the repository; the build breaks on every other machine",
			}
		}
	}
	return Finding{
		Rule: "REPLACE_DIRECTIVE", Severity: SevWarn, File: "go.mod", Line: n,
		Message: "replace directive in go.mod; make sure it is not committed by accident",
	}
}

func auditGoMod(root, repo string) []Finding {
	data, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return nil
	}
	var out []Finding
	inBlock := false
	for i, line := range strings.Split(string(data), "\n") {
		t := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(t, "replace ("):
			inBlock = true
		case inBlock && t == ")":
			inBlock = false
		case strings.HasPrefix(t, "replace ") || (inBlock && t != "" && !strings.HasPrefix(t, "//")):
			out = append(out, replaceFinding(root, repo, t, i+1))
		}
	}
	return out
}

// requirement is one module listed in a go.mod require directive.
type requirement struct {
	path     string
	version  string
	line     int
	indirect bool
}

// parseRequires returns the modules in go.mod require directives, single-line and block form.
func parseRequires(data []byte) []requirement {
	var out []requirement
	inBlock := false
	for i, line := range strings.Split(string(data), "\n") {
		code, comment, _ := strings.Cut(line, "//")
		t := strings.TrimSpace(code)
		switch {
		case t == "require (":
			inBlock = true
			continue
		case inBlock && t == ")":
			inBlock = false
			continue
		case strings.HasPrefix(t, "require "):
			t = strings.TrimSpace(strings.TrimPrefix(t, "require "))
		case !inBlock:
			continue
		}
		fields := strings.Fields(t)
		if len(fields) < 2 {
			continue
		}
		out = append(out, requirement{
			path: strings.Trim(fields[0], `"`), version: fields[1], line: i + 1,
			indirect: isIndirectComment(comment),
		})
	}
	return out
}

// isIndirectComment matches the go.mod marker: "// indirect" or "// indirect; note".
func isIndirectComment(comment string) bool {
	c := strings.TrimSpace(comment)
	return c == "indirect" || strings.HasPrefix(c, "indirect;")
}

// baselineGoMod returns go.mod at ref (HEAD when empty) from git. ok is false
// when there is no repository, no git binary, or go.mod is not in that revision:
// with no baseline, NEW_DEPENDENCY stays silent instead of flagging every module.
func baselineGoMod(root, repo, ref string) (data []byte, ok bool) {
	if _, err := os.Stat(filepath.Join(repo, ".git")); err != nil {
		return nil, false
	}
	if ref == "" {
		ref = "HEAD"
	}
	rel, err := filepath.Rel(repo, filepath.Join(root, "go.mod"))
	if err != nil {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	//nolint:gosec // fixed git subcommand; ref and path are passed as arguments, not through a shell
	out, err := exec.CommandContext(ctx, "git", "-C", repo, "show", ref+":"+filepath.ToSlash(rel)).Output()
	if err != nil {
		return nil, false
	}
	return out, true
}

func moduleAllowed(allowed []string, path string) bool {
	for _, a := range allowed {
		if a == path || (strings.HasSuffix(a, "/") && strings.HasPrefix(path, a)) {
			return true
		}
	}
	return false
}

// auditNewDeps flags direct requirements that the baseline go.mod does not list
// at all (direct or indirect): a module an agent pulled into the project.
func auditNewDeps(root, repo, ref string, allowed []string) []Finding {
	data, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return nil
	}
	base, ok := baselineGoMod(root, repo, ref)
	if !ok {
		return nil
	}
	known := map[string]bool{}
	for _, r := range parseRequires(base) {
		known[r.path] = true
	}
	baseName := ref
	if baseName == "" {
		baseName = "HEAD"
	}
	var out []Finding
	for _, r := range parseRequires(data) {
		if r.indirect || known[r.path] || moduleAllowed(allowed, r.path) {
			continue
		}
		out = append(out, Finding{
			Rule: "NEW_DEPENDENCY", Severity: SevWarn, File: "go.mod", Line: r.line,
			Message: "new third-party module " + r.path + " " + r.version + " (not in " + baseName +
				"); prefer the standard library, or justify it and add it to allowed_modules in .ohmygo/project.json",
		})
	}
	return out
}

func isGenerated(file *ast.File) bool {
	for _, cg := range file.Comments {
		for _, c := range cg.List {
			if strings.HasPrefix(c.Text, "// Code generated") && strings.HasSuffix(c.Text, "DO NOT EDIT.") {
				return true
			}
		}
	}
	return false
}

func auditFile(path, rel string, goMinor int) ([]Finding, bool) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
	if err != nil {
		var list interface{ Error() string }
		if errors.As(err, &list) {
			return []Finding{{Rule: "PARSE_ERROR", Severity: SevError, File: rel, Line: 1, Message: err.Error()}}, false
		}
		return nil, false
	}
	if isGenerated(file) {
		return nil, false
	}
	v := &visitor{
		fset: fset, rel: rel, goMinor: goMinor, commentLines: commentLines(fset, file),
		isTest: strings.HasSuffix(rel, "_test.go"),
		isMain: file.Name.Name == "main",
	}
	v.scanComments(file)
	if v.isTest {
		return v.out, true
	}
	ast.Inspect(file, v.visit)
	if v.anyCount > anyThreshold {
		v.add("ANY_DENSITY", SevWarn, 1, fmt.Sprintf("%d uses of interface{}/any; prefer concrete types or generics", v.anyCount))
	}
	return v.out, true
}

type visitor struct {
	fset     *token.FileSet
	rel      string
	goMinor  int
	isTest   bool
	isMain   bool
	stack    []ast.Node
	anyCount int
	out      []Finding
	// commentLines marks lines that carry a comment; a documented discard is accepted.
	commentLines map[int]bool
}

func commentLines(fset *token.FileSet, file *ast.File) map[int]bool {
	m := map[int]bool{}
	for _, cg := range file.Comments {
		for _, c := range cg.List {
			start, end := fset.Position(c.Pos()).Line, fset.Position(c.End()).Line
			for l := start; l <= end; l++ {
				m[l] = true
			}
		}
	}
	return m
}

func (v *visitor) add(rule string, sev Severity, line int, msg string) {
	v.out = append(v.out, Finding{Rule: rule, Severity: sev, File: v.rel, Line: line, Message: msg})
}

func (v *visitor) line(n ast.Node) int { return v.fset.Position(n.Pos()).Line }

func (v *visitor) scanComments(file *ast.File) {
	for _, cg := range file.Comments {
		for _, c := range cg.List {
			if strings.Contains(c.Text, "nolint") && strings.HasPrefix(strings.TrimSpace(strings.TrimPrefix(c.Text, "//")), "nolint") {
				if !nolintRe.MatchString(c.Text) || !strings.Contains(c.Text[strings.Index(c.Text, "nolint")+6:], "//") {
					v.add("NOLINT_NO_REASON", SevWarn, v.fset.Position(c.Pos()).Line,
						"//nolint needs a reason: //nolint:rule // why")
				}
			}
		}
	}
}

func (v *visitor) visit(n ast.Node) bool {
	if n == nil {
		v.stack = v.stack[:len(v.stack)-1]
		return true
	}
	v.stack = append(v.stack, n)

	switch node := n.(type) {
	case *ast.FuncDecl:
		v.checkFuncDecl(node)
	case *ast.FuncLit:
		v.checkParams(node.Type)
	case *ast.CallExpr:
		v.checkCall(node)
	case *ast.DeferStmt:
		if v.inLoop() {
			v.add("DEFER_IN_LOOP", SevError, v.line(node), "defer inside a loop runs at function exit; wrap the body in a func or close explicitly")
		}
	case *ast.AssignStmt:
		v.checkAssign(node)
	case *ast.GoStmt:
		v.checkGo(node)
	case *ast.InterfaceType:
		if node.Methods == nil || len(node.Methods.List) == 0 {
			v.anyCount++
		}
	case *ast.Ident:
		if node.Name == "any" && node.Obj == nil && v.isTypePosition() {
			v.anyCount++
		}
	}
	return true
}

func (v *visitor) isTypePosition() bool {
	// Identifiers named any inside a Field/ArrayType/etc. are types; approximate by parent kind.
	if len(v.stack) < 2 {
		return false
	}
	switch v.stack[len(v.stack)-2].(type) {
	case *ast.Field, *ast.ArrayType, *ast.MapType, *ast.StarExpr, *ast.TypeSpec, *ast.ValueSpec, *ast.IndexExpr, *ast.Ellipsis:
		return true
	}
	return false
}

// inLoop reports whether the current node is inside a loop within the nearest function.
func (v *visitor) inLoop() bool {
	for i := len(v.stack) - 2; i >= 0; i-- {
		switch v.stack[i].(type) {
		case *ast.FuncLit, *ast.FuncDecl:
			return false
		case *ast.ForStmt, *ast.RangeStmt:
			return true
		}
	}
	return false
}

func (v *visitor) enclosingHasCtx() bool {
	for i := len(v.stack) - 2; i >= 0; i-- {
		var ft *ast.FuncType
		switch f := v.stack[i].(type) {
		case *ast.FuncDecl:
			ft = f.Type
		case *ast.FuncLit:
			ft = f.Type
		default:
			continue
		}
		if hasCtxParam(ft) {
			return true
		}
	}
	return false
}

func hasCtxParam(ft *ast.FuncType) bool {
	if ft == nil || ft.Params == nil {
		return false
	}
	for _, p := range ft.Params.List {
		if isSelector(p.Type, "context", "Context") {
			return true
		}
	}
	return false
}

func isSelector(e ast.Expr, pkg, name string) bool {
	sel, ok := e.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && id.Name == pkg && sel.Sel.Name == name
}

func callName(c *ast.CallExpr) (pkg, name string) {
	switch f := c.Fun.(type) {
	case *ast.Ident:
		return "", f.Name
	case *ast.SelectorExpr:
		if id, ok := f.X.(*ast.Ident); ok {
			return id.Name, f.Sel.Name
		}
	}
	return "", ""
}

func (v *visitor) checkFuncDecl(fd *ast.FuncDecl) {
	if fd.Recv != nil {
		for _, r := range fd.Recv.List {
			if isLockType(r.Type) {
				v.add("MUTEX_COPY", SevError, v.line(fd), "sync type used as a value receiver; use a pointer receiver")
			}
		}
	}
	v.checkParams(fd.Type)
	if fd.Name.Name == "init" && fd.Recv == nil && !v.isMain {
		v.add("INIT_SIDE_EFFECT", SevWarn, v.line(fd), "init() hides side effects in library code; use explicit constructors")
	}
}

func isLockType(e ast.Expr) bool {
	sel, ok := e.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok || id.Name != "sync" {
		return false
	}
	switch sel.Sel.Name {
	case "Mutex", "RWMutex", "WaitGroup", "Once", "Cond":
		return true
	}
	return false
}

func (v *visitor) checkParams(ft *ast.FuncType) {
	if ft == nil || ft.Params == nil {
		return
	}
	for i, p := range ft.Params.List {
		if isLockType(p.Type) {
			v.add("MUTEX_COPY", SevError, v.fset.Position(p.Pos()).Line, "sync type passed by value; pass a pointer")
		}
		if isSelector(p.Type, "context", "Context") && i != 0 {
			v.add("CTX_NOT_FIRST", SevWarn, v.fset.Position(p.Pos()).Line, "context.Context should be the first parameter")
		}
	}
}

func (v *visitor) checkCall(c *ast.CallExpr) {
	pkg, name := callName(c)
	switch {
	case pkg == "" && (name == "print" || name == "println"):
		v.add("DEBUG_OR_STUB", SevWarn, v.line(c), "builtin "+name+" writes to stderr unbuffered; leftover debug output? use log/slog or fmt")
	case pkg == "" && name == "panic" && isStubPanic(c):
		v.add("DEBUG_OR_STUB", SevWarn, v.line(c), "panic marks unfinished code; implement it or return an error")
	case pkg == "" && name == "panic":
		if !v.isMain && !v.inMustFunc() {
			v.add("PROD_PANIC", SevError, v.line(c), "panic in library code; return an error instead")
		}
	case pkg == "context" && (name == "Background" || name == "TODO"):
		if v.enclosingHasCtx() {
			v.add("CTX_BACKGROUND", SevWarn, v.line(c), "context."+name+"() inside a function that already receives a ctx")
		}
	case pkg == "time" && name == "After":
		if v.inLoop() {
			v.add("TIME_AFTER_IN_LOOP", SevWarn, v.line(c), "time.After in a loop; reuse a time.Timer or use context deadlines")
		}
	case pkg == "fmt" && name == "Errorf":
		v.checkErrorf(c)
	case pkg == "fmt" && strings.HasPrefix(name, "Print"):
		if !v.isMain {
			v.add("PRINT_IN_LIB", SevWarn, v.line(c), "fmt."+name+" in library code; use log/slog or return the data")
		}
	}
}

func (v *visitor) inMustFunc() bool {
	for i := len(v.stack) - 1; i >= 0; i-- {
		if fd, ok := v.stack[i].(*ast.FuncDecl); ok {
			return strings.HasPrefix(fd.Name.Name, "Must") || strings.HasPrefix(fd.Name.Name, "must")
		}
	}
	return false
}

func (v *visitor) checkErrorf(c *ast.CallExpr) {
	if len(c.Args) < 2 {
		return
	}
	lit, ok := c.Args[0].(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return
	}
	format, err := strconv.Unquote(lit.Value)
	if err != nil || strings.Contains(format, "%w") {
		return
	}
	for _, a := range c.Args[1:] {
		id, ok := a.(*ast.Ident)
		if ok && (id.Name == "err" || strings.HasSuffix(id.Name, "Err") || strings.HasPrefix(id.Name, "err")) {
			v.add("ERRORF_NO_WRAP", SevWarn, v.line(c), "fmt.Errorf formats "+id.Name+" without %w; wrap it so errors.Is/As keep working")
			return
		}
	}
}

func (v *visitor) checkAssign(a *ast.AssignStmt) {
	if len(a.Rhs) != 1 {
		return
	}
	call, ok := a.Rhs[0].(*ast.CallExpr)
	if !ok {
		return
	}
	last, ok := a.Lhs[len(a.Lhs)-1].(*ast.Ident)
	if !ok || last.Name != "_" {
		return
	}
	pkg, name := callName(call)
	// `_ = f()` is always a deliberate discard worth documenting. In `x, _ := f()`
	// only calls known to return an error last are flagged, to avoid false positives
	// (the audit has no type information).
	if len(a.Lhs) > 1 && !errorReturning[name] {
		return
	}
	if ln := v.line(a); v.commentLines[ln] || v.commentLines[ln-1] {
		return // documented discard
	}
	v.add("BLANK_ERROR_DROP", SevWarn, v.line(a), "result of "+qualified(pkg, name)+" discarded into _; handle or explicitly document the error")
}

func qualified(pkg, name string) string {
	if pkg == "" && name == "" {
		return "call"
	}
	if pkg == "" {
		return name + "()"
	}
	return pkg + "." + name + "()"
}

func (v *visitor) checkGo(g *ast.GoStmt) {
	lit, ok := g.Call.Fun.(*ast.FuncLit)
	if !ok {
		return
	}
	if v.goMinor < 22 {
		if names := v.enclosingLoopVars(); len(names) > 0 && usesAny(lit.Body, names) && !paramsShadow(lit, names) {
			v.add("LOOPVAR_CAPTURE", SevWarn, v.line(g), "goroutine captures loop variable with go < 1.22; pass it as an argument")
		}
	}
	if hasInfiniteLoopWithoutExit(lit.Body) {
		v.add("GOROUTINE_NO_STOP", SevWarn, v.line(g), "goroutine runs an infinite loop with no ctx.Done()/done channel/return; it can never stop")
	}
}

func (v *visitor) enclosingLoopVars() map[string]bool {
	names := map[string]bool{}
	for i := len(v.stack) - 2; i >= 0; i-- {
		switch s := v.stack[i].(type) {
		case *ast.FuncLit, *ast.FuncDecl:
			return names
		case *ast.RangeStmt:
			for _, e := range []ast.Expr{s.Key, s.Value} {
				if id, ok := e.(*ast.Ident); ok && id.Name != "_" {
					names[id.Name] = true
				}
			}
		case *ast.ForStmt:
			if as, ok := s.Init.(*ast.AssignStmt); ok {
				for _, l := range as.Lhs {
					if id, ok := l.(*ast.Ident); ok {
						names[id.Name] = true
					}
				}
			}
		}
	}
	return names
}

func usesAny(body ast.Node, names map[string]bool) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && names[id.Name] {
			found = true
		}
		return !found
	})
	return found
}

func paramsShadow(lit *ast.FuncLit, names map[string]bool) bool {
	if lit.Type.Params == nil {
		return false
	}
	for _, p := range lit.Type.Params.List {
		for _, n := range p.Names {
			if names[n.Name] {
				return true
			}
		}
	}
	return false
}

// hasInfiniteLoopWithoutExit reports a top-level `for { ... }` that has no
// return, break, labeled exit, or select/channel receive that could stop it.
func hasInfiniteLoopWithoutExit(body *ast.BlockStmt) bool {
	for _, stmt := range body.List {
		f, ok := stmt.(*ast.ForStmt)
		if !ok || f.Cond != nil || f.Init != nil || f.Post != nil {
			continue
		}
		exits := false
		ast.Inspect(f.Body, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.ReturnStmt:
				exits = true
			case *ast.BranchStmt:
				if x.Tok == token.BREAK || x.Tok == token.GOTO {
					exits = true
				}
			case *ast.SelectStmt:
				exits = true
			case *ast.UnaryExpr:
				if x.Op == token.ARROW {
					exits = true
				}
			case *ast.RangeStmt:
				exits = true
			case *ast.CallExpr:
				if pkg, name := callName(x); pkg == "os" && name == "Exit" {
					exits = true
				}
			}
			return !exits
		})
		if !exits {
			return true
		}
	}
	return false
}

// isStubPanic reports whether c is panic("TODO"), panic("not implemented") or similar.
func isStubPanic(c *ast.CallExpr) bool {
	if len(c.Args) != 1 {
		return false
	}
	lit, ok := c.Args[0].(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return false
	}
	msg, err := strconv.Unquote(lit.Value)
	if err != nil {
		return false
	}
	msg = strings.ToLower(msg)
	for _, m := range []string{"todo", "fixme", "not implemented", "unimplemented", "implement me"} {
		if strings.Contains(msg, m) {
			return true
		}
	}
	return false
}
