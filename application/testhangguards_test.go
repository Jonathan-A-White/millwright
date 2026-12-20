package application_test

// A test's wait for what it waits on (a channel, a lock, a call that must come
// back) is bounded by internal/hangguard's one bound, a minute or more, met
// only by a wait that never ends: a bound of 2 s to 20 s read off the host's
// clock failed a sound landing on a loaded host (mw-gq6.2073, from mw-gq6.2064's
// own run). This reads every *_test.go of the repository with go/parser and
// names each wait whose bound is a constant of whole seconds under 30 that is
// not marked '// a real-time wait: <reason>' on the call's line or the line
// above: a window in which nothing must happen, a time stamp compared, or a test
// whose subject is the time itself.
//
// A wait is a call of time.After, time.NewTimer, time.NewTicker, time.Tick,
// time.AfterFunc, context.WithTimeout or time.Now().Add. Its bound is read as a
// constant expression (a literal such as 2*time.Second, or a const or var of the
// package that is one, as long as its own declaration is not marked). A
// time.Duration parameter of a function, a method or a func value of the same
// package that reaches a wait, directly or through any number of other such
// helpers, makes that helper a wait too, at that parameter's position
// (mw-gq6.2090, which ended the one-regex-a-shape reading of mw-gq6.2073,
// .2078, .2084 and .2089). A call is one node, so one that spans several lines
// is read, and is marked on its first line or the line above, or on the line of
// its bound or the line above that.

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

var aWaitMark = regexp.MustCompile(`// a real-time (?:wait|hold):\s*\S`)

// unmarkedLines names the lines of source that bad reads as a bound and that
// carry no '// a real-time wait: <reason>' on the line or the line above.
// Comment lines are not read. The elapsed-time lint below reads lines this way.
func unmarkedLines(file, source string, bad func(code string) bool) []string {
	var found []string
	marked := false
	for number, line := range strings.Split(source, "\n") {
		code := strings.TrimSpace(line)
		mark := aWaitMark.MatchString(code)
		if strings.HasPrefix(code, "//") {
			marked = mark
			continue
		}
		if !mark && !marked && bad(code) {
			found = append(found, file+":"+strconv.Itoa(number+1)+": "+code)
		}
		marked = mark
	}
	return found
}

// aTestSource is one *_test.go file: its path from the repository's root and its text.
type aTestSource struct{ path, source string }

// waitSinks are the calls of the time and context packages that wait, and the
// position of the argument that is how long.
var waitSinks = map[string]int{
	"time.After":          0,
	"time.NewTimer":       0,
	"time.NewTicker":      0,
	"time.Tick":           0,
	"time.AfterFunc":      0,
	"context.WithTimeout": 1,
}

// aTestFile is a parsed *_test.go file and the package it is in.
type aTestFile struct {
	src  aTestSource
	ast  *ast.File
	pkg  string
	imps map[string]bool
}

// aHelper is a function, a method or a func value of a test package, with the
// objects of its time.Duration parameters by position.
type aHelper struct {
	name   string
	params map[int]*ast.Object
	body   *ast.BlockStmt
	file   *aTestFile
}

// aWaitReader holds what the reading of the test files needs.
type aWaitReader struct {
	fset    *token.FileSet
	files   []*aTestFile
	marks   map[string]map[int]bool
	decls   map[string]map[string]*ast.ValueSpec // package-level consts and vars, by package and name
	helpers map[string]map[string]map[int]bool   // by package, name and the position of a parameter that reaches a wait
}

// packageOf names the package a file is in, the directory and the package
// clause: two directories, or a package and its _test package, each have names
// of their own.
func packageOf(path string, f *ast.File) string {
	return filepath.Dir(path) + " " + f.Name.Name
}

func newWaitReader(files []aTestSource) (*aWaitReader, error) {
	r := &aWaitReader{
		fset:    token.NewFileSet(),
		marks:   map[string]map[int]bool{},
		decls:   map[string]map[string]*ast.ValueSpec{},
		helpers: map[string]map[string]map[int]bool{},
	}
	for _, src := range files {
		f, err := parser.ParseFile(r.fset, src.path, src.source, parser.ParseComments)
		if err != nil {
			return nil, err
		}
		tf := &aTestFile{src: src, ast: f, pkg: packageOf(src.path, f), imps: map[string]bool{}}
		for _, imp := range f.Imports {
			name := path.Base(strings.Trim(imp.Path.Value, `"`))
			if imp.Name != nil {
				name = imp.Name.Name
			}
			tf.imps[name] = true
		}
		r.files = append(r.files, tf)
		r.marks[src.path] = map[int]bool{}
		for _, group := range f.Comments {
			for _, c := range group.List {
				if aWaitMark.MatchString(c.Text) {
					r.marks[src.path][r.fset.Position(c.Pos()).Line] = true
				}
			}
		}
		if r.decls[tf.pkg] == nil {
			r.decls[tf.pkg] = map[string]*ast.ValueSpec{}
		}
		for _, decl := range f.Decls {
			if gen, ok := decl.(*ast.GenDecl); ok && (gen.Tok == token.CONST || gen.Tok == token.VAR) {
				for _, spec := range gen.Specs {
					vs := spec.(*ast.ValueSpec)
					for _, name := range vs.Names {
						r.decls[tf.pkg][name.Name] = vs
					}
				}
			}
		}
	}
	r.findHelpers()
	return r, nil
}

// markedAt says whether a mark is on the line of pos or the line above.
func (r *aWaitReader) markedAt(pos token.Pos) bool {
	p := r.fset.Position(pos)
	return r.marks[p.Filename][p.Line] || r.marks[p.Filename][p.Line-1]
}

// isTime says whether e is the package time named as such (not a name that a
// declaration of the file hides it behind).
func isTime(e ast.Expr, member string) bool {
	sel, ok := e.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != member {
		return false
	}
	x, ok := sel.X.(*ast.Ident)
	return ok && x.Name == "time" && x.Obj == nil
}

var timeUnits = map[string]int64{
	"Nanosecond": 1, "Microsecond": 1e3, "Millisecond": 1e6,
	"Second": 1e9, "Minute": 60e9, "Hour": 3600e9,
}

// eval reads e as a constant expression of a duration, in nanoseconds: whole
// numbers, the units of package time, + - * /, parentheses, time.Duration(x),
// and a const or var of the package whose declaration is not marked.
func (r *aWaitReader) eval(pkg string, e ast.Expr, depth int) (int64, bool) {
	if depth > 8 {
		return 0, false
	}
	switch e := e.(type) {
	case *ast.BasicLit:
		if e.Kind != token.INT {
			return 0, false
		}
		n, err := strconv.ParseInt(e.Value, 0, 64)
		return n, err == nil
	case *ast.ParenExpr:
		return r.eval(pkg, e.X, depth)
	case *ast.SelectorExpr:
		for unit, n := range timeUnits {
			if isTime(e, unit) {
				return n, true
			}
		}
	case *ast.CallExpr:
		if isTime(e.Fun, "Duration") && len(e.Args) == 1 {
			return r.eval(pkg, e.Args[0], depth)
		}
	case *ast.BinaryExpr:
		a, ok := r.eval(pkg, e.X, depth)
		if !ok {
			return 0, false
		}
		b, ok := r.eval(pkg, e.Y, depth)
		if !ok {
			return 0, false
		}
		switch e.Op {
		case token.ADD:
			return a + b, true
		case token.SUB:
			return a - b, true
		case token.MUL:
			return a * b, true
		case token.QUO:
			if b != 0 {
				return a / b, true
			}
		}
	case *ast.Ident:
		var spec *ast.ValueSpec
		if e.Obj != nil {
			spec, _ = e.Obj.Decl.(*ast.ValueSpec)
		} else {
			spec = r.decls[pkg][e.Name]
		}
		if spec == nil || r.markedAt(spec.Pos()) || len(spec.Values) != len(spec.Names) {
			return 0, false
		}
		for i, name := range spec.Names {
			if name.Name == e.Name {
				return r.eval(pkg, spec.Values[i], depth+1)
			}
		}
	}
	return 0, false
}

// isShortSeconds says whether n nanoseconds is whole seconds under 30.
func isShortSeconds(n int64) bool {
	return n > 0 && n%int64(time.Second) == 0 && n < int64(30*time.Second)
}

// sinkArgument gives the argument of call that says how long, when call is one
// of waitSinks or time.Now().Add.
func sinkArgument(call *ast.CallExpr) (ast.Expr, bool) {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return nil, false
	}
	if x, ok := sel.X.(*ast.Ident); ok && x.Obj == nil {
		if at, found := waitSinks[x.Name+"."+sel.Sel.Name]; found && at < len(call.Args) {
			return call.Args[at], true
		}
	}
	if inner, ok := sel.X.(*ast.CallExpr); ok && sel.Sel.Name == "Add" && isTime(inner.Fun, "Now") && len(call.Args) == 1 {
		return call.Args[0], true
	}
	return nil, false
}

// calleeName names the function a call is of, when it can be a helper of the
// package: a plain name, or a method or func-value field (not a member of an
// imported package).
func (f *aTestFile) calleeName(call *ast.CallExpr) string {
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		return fun.Name
	case *ast.SelectorExpr:
		if x, ok := fun.X.(*ast.Ident); ok && x.Obj == nil && f.imps[x.Name] {
			return ""
		}
		return fun.Sel.Name
	}
	return ""
}

// carries says whether e is the parameter obj, as it is or in time.Duration(...)
// or parentheses.
func carries(e ast.Expr, obj *ast.Object) bool {
	for {
		switch x := e.(type) {
		case *ast.ParenExpr:
			e = x.X
		case *ast.CallExpr:
			if !isTime(x.Fun, "Duration") || len(x.Args) != 1 {
				return false
			}
			e = x.Args[0]
		case *ast.Ident:
			return obj != nil && x.Obj == obj
		default:
			return false
		}
	}
}

// durationParams gives the objects of the time.Duration parameters of a
// function type, by position.
func durationParams(ft *ast.FuncType) map[int]*ast.Object {
	found := map[int]*ast.Object{}
	at := 0
	for _, field := range ft.Params.List {
		isDuration := isTime(field.Type, "Duration")
		if len(field.Names) == 0 {
			at++
			continue
		}
		for _, name := range field.Names {
			if isDuration && name.Name != "_" {
				found[at] = name.Obj
			}
			at++
		}
	}
	return found
}

// findHelpers fills r.helpers: the functions, methods and func values of each
// package that hand a time.Duration parameter to a wait, or to another such
// helper, until no more are found.
func (r *aWaitReader) findHelpers() {
	var all []aHelper
	for _, f := range r.files {
		add := func(name string, ft *ast.FuncType, body *ast.BlockStmt) {
			if body == nil {
				return
			}
			if params := durationParams(ft); len(params) > 0 {
				all = append(all, aHelper{name, params, body, f})
			}
		}
		nameOf := func(e ast.Expr) string {
			switch e := e.(type) {
			case *ast.Ident:
				return e.Name
			case *ast.SelectorExpr:
				return e.Sel.Name
			}
			return ""
		}
		ast.Inspect(f.ast, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncDecl:
				add(n.Name.Name, n.Type, n.Body)
			case *ast.AssignStmt:
				if len(n.Lhs) == len(n.Rhs) {
					for i, rhs := range n.Rhs {
						if lit, ok := rhs.(*ast.FuncLit); ok && nameOf(n.Lhs[i]) != "" {
							add(nameOf(n.Lhs[i]), lit.Type, lit.Body)
						}
					}
				}
			case *ast.ValueSpec:
				if len(n.Names) == len(n.Values) {
					for i, v := range n.Values {
						if lit, ok := v.(*ast.FuncLit); ok {
							add(n.Names[i].Name, lit.Type, lit.Body)
						}
					}
				}
			}
			return true
		})
	}
	for changed := true; changed; {
		changed = false
		for _, h := range all {
			pkg := h.file.pkg
			for at, obj := range h.params {
				if r.helpers[pkg][h.name][at] || !r.reachesAWait(h.file, h.body, obj) {
					continue
				}
				if r.helpers[pkg] == nil {
					r.helpers[pkg] = map[string]map[int]bool{}
				}
				if r.helpers[pkg][h.name] == nil {
					r.helpers[pkg][h.name] = map[int]bool{}
				}
				r.helpers[pkg][h.name][at] = true
				changed = true
			}
		}
	}
}

// reachesAWait says whether body hands the parameter obj to a wait or to a
// position of a helper that is known to hand it to one.
func (r *aWaitReader) reachesAWait(f *aTestFile, body *ast.BlockStmt, obj *ast.Object) bool {
	reaches := false
	ast.Inspect(body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || reaches {
			return !reaches
		}
		if arg, ok := sinkArgument(call); ok && carries(arg, obj) {
			reaches = true
		}
		for at := range r.helpers[f.pkg][f.calleeName(call)] {
			if at < len(call.Args) && carries(call.Args[at], obj) {
				reaches = true
			}
		}
		return !reaches
	})
	return reaches
}

// unmarkedWaits names, as 'file:line: code', each call of a wait, or of a helper
// that hands a time.Duration parameter to a wait, that is given a bound of whole
// seconds under 30 and is not marked '// a real-time wait: <reason>': in order
// of the files, then of the lines.
func unmarkedWaits(files []aTestSource) ([]string, error) {
	r, err := newWaitReader(files)
	if err != nil {
		return nil, err
	}
	type finding struct {
		order, line int
		text        string
	}
	var found []finding
	for order, f := range r.files {
		lines := strings.Split(f.src.source, "\n")
		ast.Inspect(f.ast, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			var bounds []ast.Expr
			if arg, ok := sinkArgument(call); ok {
				bounds = append(bounds, arg)
			}
			for at := range r.helpers[f.pkg][f.calleeName(call)] {
				if at < len(call.Args) {
					bounds = append(bounds, call.Args[at])
				}
			}
			for _, bound := range bounds {
				if n, ok := r.eval(f.pkg, bound, 0); !ok || !isShortSeconds(n) {
					continue
				}
				if r.markedAt(call.Pos()) || r.markedAt(bound.Pos()) {
					continue
				}
				line := r.fset.Position(call.Pos()).Line
				found = append(found, finding{order, line, fmt.Sprintf("%s:%d: %s", f.src.path, line, strings.TrimSpace(lines[line-1]))})
				break
			}
			return true
		})
	}
	sort.SliceStable(found, func(i, j int) bool {
		if found[i].order != found[j].order {
			return found[i].order < found[j].order
		}
		return found[i].line < found[j].line
	})
	var text []string
	for _, f := range found {
		text = append(text, f.text)
	}
	return text, nil
}

// anElapsedUpperBound finds an elapsed time (time.Since(...), took, waited or
// elapsed) compared with > or >=, and what it is compared with up to the brace
// or closing parenthesis. A lower bound (took < N) is not found, nor is a field
// of a result (run.waited, a sum of the sleeps a fake clock was asked for).
var anElapsedUpperBound = regexp.MustCompile(`(?:time\.Since\([^)]*\)|(?:^|[^.\w])(?:took|waited|elapsed)\b)\s*>=?\s*([^{)]*)`)

var aDurationTerm = regexp.MustCompile(`^(?:(\d+)\s*\*\s*)?time\.(Hour|Minute|Second|Millisecond)$`)

// elapsedBoundUnder30 reads the bound written out after an elapsed time: a
// number of a unit, or a sum of them. A bound of a name or a call is not read
// (it is no literal under 30 s).
func elapsedBoundUnder30(written string) bool {
	unit := map[string]time.Duration{"Hour": time.Hour, "Minute": time.Minute, "Second": time.Second, "Millisecond": time.Millisecond}
	var total time.Duration
	for _, part := range strings.Split(written, "+") {
		m := aDurationTerm.FindStringSubmatch(strings.TrimSpace(part))
		if m == nil {
			return false
		}
		count := 1
		if m[1] != "" {
			count, _ = strconv.Atoi(m[1])
		}
		total += time.Duration(count) * unit[m[2]]
	}
	return total < 30*time.Second
}

// elapsedBoundsUnder30 names the lines of source that fail a test when an
// elapsed time is over a bound of under 30 s, without a mark: a test says a
// call does not wait for X by making X endless and bounding the call with
// internal/hangguard (mw-gq6.2079). A line with a quote before the comparison
// is source written out in a string, a test of a lint.
func elapsedBoundsUnder30(file, source string) []string {
	return unmarkedLines(file, source, func(code string) bool {
		for _, m := range anElapsedUpperBound.FindAllStringSubmatchIndex(code, -1) {
			if strings.Contains(code[:m[0]], `"`) {
				continue
			}
			if elapsedBoundUnder30(code[m[2]:m[3]]) {
				return true
			}
		}
		return false
	})
}

func TestNoTestBoundsAWaitByUnder30SecondsOfRealTimeWithoutSayingWhy(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	var files []aTestSource
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == ".git" || d.Name() == "node_modules" || d.Name() == "vendor") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, "_test.go") {
			return nil
		}
		source, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		files = append(files, aTestSource{rel, string(source)})
		for _, line := range elapsedBoundsUnder30(rel, string(source)) {
			t.Errorf("an elapsed time failed over a bound under 30 s: make what the call must not wait for endless and bound the call with internal/hangguard (hangguard.Call), or mark it '// a real-time wait: <reason>': %s", line)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("expected the lint to read the repository's test files, it read none")
	}
	found, err := unmarkedWaits(files)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range found {
		t.Errorf("a bound of whole seconds under 30 on a wait, given to it or to a helper that waits on it (a name of the package counts too): use internal/hangguard's bound (hangguard.Bound, hangguard.After(), hangguard.Context), or mark the call or the name's declaration '// a real-time wait: <reason>': %s", line)
	}
}

func TestTheHelperSecondsBoundLintReadsACallOfAHelperThatPassesItsBoundToAWait(t *testing.T) {
	// Each source line is a string, and the forms are written in parts, so that
	// this file holds neither a declaration nor a wait of the kinds it tests for.
	method := "func (r *rig) waitFor(t *testing.T, within time.Duration) {"
	wait := "case <-time" + ".After(within):"
	plain := "func settle(n int, pause time.Duration) {"
	use := "time" + ".Sleep(pause)"
	source := strings.Join([]string{
		"package a", "",
		method, "select {", wait, "}", "}", "",
		plain, use, "}", "",
		"func f(t *testing.T) {",
		"r.waitFor(t, 2*time.Second)", // refused
		"// a real-time wait: the subject is the time",
		"r.waitFor(t, 3*time.Second)", // marked on the line above
		"r.waitFor(t, 4*time.Second) // a real-time wait: a window",
		"r.waitFor(t, 30*time.Second)", // not under 30
		"r.waitFor(t, hangguard.Bound)",
		"settle(1, 2*time.Second)", // bounds no wait
		"waitForN := func(n int, limit time.Duration) {",
		"deadline := time" + ".Now().Add(limit)",
		"_ = deadline",
		"}",
		"waitForN(2, 3*time.Second)", // a func value, refused
		"waitForN(2, 31*time.Second)",
		"r.waitFor(t, short)", // a name of whole seconds under 30, refused
		"body := \"r.waitFor(t, 5*time.Second)\"",
		"}", "",
		"const short = 6 * time.Second",
	}, "\n")
	found, err := unmarkedWaits([]aTestSource{
		{"a/x_test.go", source},
		// another package has no such helper
		{"b/y_test.go", "package b\n\nfunc f() {\nr.waitFor(t, 2*time.Second)\n}"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"a/x_test.go:14", "a/x_test.go:25", "a/x_test.go:27"}
	for i, line := range found {
		t.Logf("found %d: %s", i, line)
	}
	if len(found) != len(want) {
		t.Fatalf("expected the call of a method, of a func value and of a name of short seconds named, got %d: %v", len(found), found)
	}
	for i, prefix := range want {
		if !strings.HasPrefix(found[i], prefix+":") {
			t.Errorf("finding %d is %q, want a line starting %s", i, found[i], prefix)
		}
	}
}

func TestTheNamedSecondsBoundLintReadsANameOfThePackageAndHonoursAMark(t *testing.T) {
	// Written in parts so that this file does not hold the forms it tests for.
	use := "<-time" + ".After(guard)"
	timer := "t := time" + ".NewTimer(guard)"
	ctx := "ctx, stop := context" + ".WithTimeout(context.Background(), guard)"
	deadline := "for deadline := time" + ".Now().Add(guard); ; {}"
	files := []aTestSource{
		{"a/x_test.go", "package a\n\nconst guard = 10 * time.Second\nconst long = 30 * time.Second\nconst bare = time.Second\n" +
			"func f() {\n" + use + "\n" + timer + "\n" + ctx + "\n" + deadline + "\n" +
			"<-time" + ".After(long)\n" + "<-time" + ".After(bare)\n" +
			"// a real-time wait: nothing must happen in this window\n" + use + "\n" +
			use + " // a real-time wait: the subject is the time\n}"},
		// the same spelling in another package, where it is a long wait
		{"b/y_test.go", "package b\n\nconst guard = 2 * time.Minute\nfunc f() {\n" + use + "\n}"},
		// the same spelling in the _test package of the same directory is another package
		{"a/z_test.go", "package a_test\n\nfunc f() {\n" + use + "\n}"},
		// a name marked where it is declared is marked where it is used
		{"c/w_test.go", "package c\n\n// a real-time wait: the subject is the time\nconst window = 5 * time.Second\n" +
			"const same = 5 * time.Second // a real-time wait: a window\nfunc f() {\n<-time" + ".After(window)\n<-time" + ".After(same)\n}"},
		// a setting of the code under test that bounds no wait
		{"d/v_test.go", "package d\n\nconst settle = 5 * time.Second\nfunc f() {\nrun.Settle = settle\n}"},
		// a second file of the package declares what the first uses
		{"e/one_test.go", "package e\n\nfunc f() {\n<-time" + ".After(wait)\n}"},
		{"e/two_test.go", "package e\n\nvar wait = 3 * time.Second"},
	}
	found, err := unmarkedWaits(files)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"a/x_test.go:7", "a/x_test.go:8", "a/x_test.go:9", "a/x_test.go:10", "a/x_test.go:12", "e/one_test.go:4"}
	if len(found) != len(want) {
		t.Fatalf("expected the four forms and the bare time.Second of a short name and the name of a second file named, got %d: %v", len(found), found)
	}
	for i, prefix := range want {
		if !strings.HasPrefix(found[i], prefix+":") {
			t.Errorf("finding %d is %q, want a line starting %s", i, found[i], prefix)
		}
	}
}

func TestTheSecondsBoundLintReadsTheFormsAndHonoursAMark(t *testing.T) {
	after := "<-time" + ".After(5 * time.Second)"
	ctx := "context" + ".WithTimeout(context.Background(), 20*time.Second)"
	timer := "time" + ".NewTimer(time.Second)"
	long := "time" + ".After(30 * time.Second)"
	short := "time" + ".After(100 * time.Millisecond)"
	deadline := "deadline := time" + ".Now().Add(10 * time.Second)"
	bare := "time" + ".Now().Add(time.Second)"
	guarded := "deadline := time" + ".Now().Add(hangguard.Bound)"
	source := strings.Join([]string{
		"package x", "func f() {", "select {",
		"case " + after + ":",
		"ctx, cancel := " + ctx,
		"t := " + timer,
		"case <-" + long + ":",
		"case <-" + short + ":",
		"// a real-time wait: nothing must happen in this window",
		"case " + after + ":",
		"case " + after + ": // a real-time wait: the subject is the time",
		"// a real-time wait:",
		"case " + after + ":",
		"// " + after,
		deadline,
		"if stamp.After(" + bare + ") {", "}",
		guarded,
		"// a real-time wait: a time stamp compared",
		deadline,
		deadline + " // a real-time wait: a window",
		"}", "}",
	}, "\n")
	found, err := unmarkedWaits([]aTestSource{{"x_test.go", source}})
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 6 {
		t.Fatalf("expected the three forms, the mark with no reason, and the deadline and bare forms, got %v", found)
	}
}

func TestTheElapsedBoundLintReadsTheFormsAndHonoursAMark(t *testing.T) {
	// Each is written in two parts so that this file does not hold the form it
	// tests for.
	since := "if took := time" + ".Since(began); took > 5*time.Second {"
	sum := "if took := time" + ".Since(began); took > 300*time.Millisecond+time.Second {"
	bare := "if time" + ".Since(started) > 10*time.Second {"
	waited := "if waited := time" + ".Since(started); waited >= 2*time.Second {"
	elapsed := "if elapsed > time.Second {"
	either := "if took := time" + ".Since(began); took < time.Second || took > 20*time.Second {"
	source := strings.Join([]string{
		since,
		sum,
		bare,
		waited,
		elapsed,
		either,
		"if took := time" + ".Since(began); took < 20*time.Second {", // a lower bound
		"if took := time" + ".Since(began); took > 30*time.Second {", // not under 30
		"if took := time" + ".Since(began); took > 2*time.Minute {",
		"if took := time" + ".Since(began); took > hangguard.Bound {",
		"if took > limit+time.Second {",
		"if run.waited > 11*time.Second {", // a sum of a fake clock's sleeps
		"// " + since,
		"body := \"" + since + "\\n\"",
		"// a real-time wait: the time is the subject",
		since,
		since + " // a real-time wait: the subject is the time",
		"// a real-time wait:",
		since,
	}, "\n")
	found := elapsedBoundsUnder30("x_test.go", source)
	if len(found) != 7 {
		t.Fatalf("expected the six forms and the mark with no reason named, got %d: %v", len(found), found)
	}
}

func TestTheWaitLintFollowsADurationThroughHelpersAndReadsACallOfSeveralLines(t *testing.T) {
	source := `package a

import (
	"testing"
	"time"
)

func settleOne(t *testing.T, within time.Duration) {
	<-time.After(within)
}

func settleTwo(t *testing.T, within time.Duration) {
	settleOne(t, within)
}

func settleThree(t *testing.T, label string, within time.Duration) {
	settleTwo(t, within)
}

const five = 5 * time.Second

// a real-time wait: the subject is the time
const marked = 6 * time.Second

func f(t *testing.T) {
	settleOne(t, 2*time.Second)
	settleTwo(t, 2*time.Second)
	settleThree(t, "x", 2*time.Second)
	settleThree(t,
		"x",
		2*time.Second)
	settleThree(t, "x", 30*time.Second)
	settleThree(t, "x", hangguard.Bound)
	settleThree(t, "x", five)
	settleThree(t, "x", marked)
	// a real-time wait: a window
	settleThree(t, "x", five)
	settleThree(t, "x", five) // a real-time wait: a window
	// a real-time wait: a window
	settleThree(t,
		"x",
		five)
	settleThree(t,
		"x", // a real-time wait: a window
		five)
	settleThree(t, "x",
		2*time.Second,
	)
}
`
	found, err := unmarkedWaits([]aTestSource{{"a/x_test.go", source}})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"a/x_test.go:26", "a/x_test.go:27", "a/x_test.go:28", "a/x_test.go:29", "a/x_test.go:34", "a/x_test.go:46"}
	for i, line := range found {
		t.Logf("found %d: %s", i, line)
	}
	if len(found) != len(want) {
		t.Fatalf("expected the calls through one, two and three helpers, the calls of several lines and the name of five seconds named, got %d: %v", len(found), found)
	}
	for i, prefix := range want {
		if !strings.HasPrefix(found[i], prefix+":") {
			t.Errorf("finding %d is %q, want a line starting %s", i, found[i], prefix)
		}
	}
}

func TestTheWaitLintReadsAChainOfMethodsAndFuncValuesAndNotAnImportedMember(t *testing.T) {
	source := `package a

import (
	"time"

	"example.com/other"
)

type rig struct{}

func (r *rig) inner(n int, limit time.Duration) {
	deadline := time.Now().Add(limit)
	_ = deadline
}

func (r *rig) outer(limit time.Duration) {
	r.inner(1, time.Duration(limit))
}

func After(pause time.Duration) {
	<-time.After(pause)
}

func f(r *rig) {
	run := func(limit time.Duration) { r.outer((limit)) }
	run(2 * time.Second)
	r.outer(3 * time.Second)
	other.After(4 * time.Second)
	r.outer(40 * time.Second)
	r.outer(time.Minute)
	r.outer(31*time.Second - 2*time.Second)
	r.outer(time.Duration(5) * time.Second)
}
`
	found, err := unmarkedWaits([]aTestSource{{"a/x_test.go", source}})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"a/x_test.go:26", "a/x_test.go:27", "a/x_test.go:31", "a/x_test.go:32"}
	if len(found) != len(want) {
		t.Fatalf("expected the call of a func value and of a method, a difference of 29 s and a conversion, got %d: %v", len(found), found)
	}
	for i, prefix := range want {
		if !strings.HasPrefix(found[i], prefix+":") {
			t.Errorf("finding %d is %q, want a line starting %s", i, found[i], prefix)
		}
	}
}
