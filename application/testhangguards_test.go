package application_test

// A test's wait for what it waits on (a channel, a lock, a call that must come
// back) is bounded by internal/hangguard's one bound, a minute or more, met
// only by a wait that never ends: a bound of 2 s to 20 s read off the host's
// clock failed a sound landing on a loaded host (mw-gq6.2073, from mw-gq6.2064's
// own run). This reads every *_test.go of the repository for a time.After,
// context.WithTimeout, time.NewTimer or a deadline written time.Now().Add(...)
// with a number of whole seconds under 30 and names each that is not marked
// '// a real-time wait: <reason>' on its line or the line above: a window in
// which nothing must happen, a time stamp compared, or a test whose subject is
// the time itself (mw-gq6.2078 added the deadline form). A bound written as a
// name (a const or var of the same package's test files that is whole seconds
// under 30) is read the same way, and is marked on the use or on its declaration
// (mw-gq6.2084).

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// aWholeSecondsBound finds the call whose last argument is the bound, in whole
// seconds. A line with a quote before it is source written out in a string (a
// test of a lint), and a sum such as longWait + time.Second is not a bound of 1 s.
var aWholeSecondsBound = regexp.MustCompile(`(?:(?:time\.After|time\.NewTimer|context\.WithTimeout)\((?:[^"]*,\s*)?|time\.Now\(\)\.Add\()(?:(\d+)\s*\*\s*)?time\.Second\s*\)`)

var aWaitMark = regexp.MustCompile(`// a real-time (?:wait|hold):\s*\S`)

// unmarkedLines names the lines of source that bad reads as a bound and that
// carry no '// a real-time wait: <reason>' on the line or the line above.
// Comment lines are not read.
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

// secondsBoundsUnder30 names the lines of source that set a bound of whole
// seconds under 30 without a mark.
func secondsBoundsUnder30(file, source string) []string {
	return unmarkedLines(file, source, func(code string) bool {
		m := aWholeSecondsBound.FindStringSubmatch(code)
		if m == nil {
			return false
		}
		seconds := 1
		if m[1] != "" {
			seconds, _ = strconv.Atoi(m[1])
		}
		return seconds < 30
	})
}

// aShortSecondsDeclaration finds a const or var, one a line of a block or of its
// own, whose value is whole seconds: N * time.Second or time.Second.
var aShortSecondsDeclaration = regexp.MustCompile(`^(?:const\s+|var\s+)?(\w+)\s*(?:time\.Duration\s*)?=\s*(?:(\d+)\s*\*\s*)?time\.Second\s*(?://.*)?$`)

// aNamedBound finds the call whose last argument is a bare name, as the bound.
var aNamedBound = regexp.MustCompile(`(?:(?:time\.After|time\.NewTimer|context\.WithTimeout)\((?:[^"]*,\s*)?|time\.Now\(\)\.Add\()(\w+)\s*\)`)

var aPackageClause = regexp.MustCompile(`(?m)^package\s+(\w+)`)

// aTestSource is one *_test.go file: its path from the repository's root and its text.
type aTestSource struct{ path, source string }

// packageOf names the package a file is in, the directory and the package
// clause: two directories, or a package and its _test package, each have names
// of their own.
func packageOf(f aTestSource) string {
	name := ""
	if m := aPackageClause.FindStringSubmatch(f.source); m != nil {
		name = m[1]
	}
	return filepath.Dir(f.path) + " " + name
}

// shortSecondsNames names the consts and vars of source whose value is whole
// seconds under 30 and whose declaration carries no mark.
func shortSecondsNames(source string) map[string]bool {
	names := map[string]bool{}
	// unmarkedLines reads the mark; what bad finds it records, and it says no line.
	unmarkedLines("", source, func(code string) bool {
		m := aShortSecondsDeclaration.FindStringSubmatch(code)
		if m == nil {
			return false
		}
		seconds := 1
		if m[2] != "" {
			seconds, _ = strconv.Atoi(m[2])
		}
		if seconds < 30 {
			names[m[1]] = true
		}
		return false
	})
	return names
}

// namedSecondsBounds names the lines of files that bound a wait by a name that
// is whole seconds under 30 in the same package's test files, without a mark on
// the use or on the name's declaration.
func namedSecondsBounds(files []aTestSource) []string {
	short := map[string]map[string]bool{}
	for _, f := range files {
		pkg := packageOf(f)
		if short[pkg] == nil {
			short[pkg] = map[string]bool{}
		}
		for name := range shortSecondsNames(f.source) {
			short[pkg][name] = true
		}
	}
	var found []string
	for _, f := range files {
		names := short[packageOf(f)]
		found = append(found, unmarkedLines(f.path, f.source, func(code string) bool {
			for _, m := range aNamedBound.FindAllStringSubmatchIndex(code, -1) {
				if strings.Contains(code[:m[0]], `"`) {
					continue
				}
				if names[code[m[2]:m[3]]] {
					return true
				}
			}
			return false
		})...)
	}
	return found
}

// aFuncDeclaration finds a function, a method or a func value (name := func(...)
// or var name = func(...)) at the start of a line, and where its parameters open.
var aFuncDeclaration = regexp.MustCompile(`(?m)^[ \t]*(?:func\s+(?:\([^)]*\)\s*)?(\w+)|(?:var\s+)?(\w+)\s*:?=\s*func)\s*\(`)

// aLiteralSecondsArgument is an argument that is whole seconds written out.
var aLiteralSecondsArgument = regexp.MustCompile(`^(?:(\d+)\s*\*\s*)?time\.Second$`)

// matching gives the index of the bracket that closes the one at s[open], or -1.
// Strings, raw strings, runes and comments are stepped over.
func matching(s string, open int) int {
	closer := map[byte]byte{'(': ')', '{': '}', '[': ']'}[s[open]]
	depth := 0
	for i := open; i < len(s); i++ {
		switch c := s[i]; {
		case c == '"' || c == '\'':
			for i++; i < len(s) && s[i] != c; i++ {
				if s[i] == '\\' {
					i++
				}
			}
		case c == '`':
			for i++; i < len(s) && s[i] != '`'; i++ {
			}
		case c == '/' && i+1 < len(s) && s[i+1] == '/':
			for i < len(s) && s[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(s) && s[i+1] == '*':
			end := strings.Index(s[i+2:], "*/")
			if end < 0 {
				return -1
			}
			i += end + 3
		case c == s[open]:
			depth++
		case c == closer:
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// topLevelCommas splits list at the commas that are not inside a bracket.
func topLevelCommas(list string) []string {
	var parts []string
	start := 0
	for i := 0; i < len(list); i++ {
		switch list[i] {
		case '(', '{', '[':
			if end := matching(list, i); end > 0 {
				i = end
			}
		case '"', '\'', '`':
			if end := strings.IndexByte(list[i+1:], list[i]); end >= 0 {
				i += end + 1
			}
		case ',':
			parts = append(parts, strings.TrimSpace(list[start:i]))
			start = i + 1
		}
	}
	return append(parts, strings.TrimSpace(list[start:]))
}

// durationParameters gives, for the parameter list of a function, the position
// and name of each parameter whose type is time.Duration.
func durationParameters(list string) map[int]string {
	pieces := topLevelCommas(list)
	found := map[int]string{}
	typ := ""
	for i := len(pieces) - 1; i >= 0; i-- {
		fields := strings.Fields(pieces[i])
		switch {
		case len(fields) >= 2:
			typ = strings.Join(fields[1:], " ")
		case len(fields) == 1 && typ != "":
		default:
			continue
		}
		if typ == "time.Duration" {
			found[i] = fields[0]
		}
	}
	return found
}

// boundsAWait says whether body passes the duration called name to a time.After,
// time.NewTimer, context.WithTimeout or time.Now().Add.
func boundsAWait(body, name string) bool {
	use := regexp.MustCompile(`(?:(?:time\.After|time\.NewTimer|context\.WithTimeout)\((?:[^"\n]*,\s*)?|time\.Now\(\)\.Add\()` + regexp.QuoteMeta(name) + `\s*\)`)
	return use.MatchString(body)
}

// helperBounds names, for each package, each function or func value of its test
// files whose time.Duration parameter is passed to a wait, as the positions of
// those parameters.
func helperBounds(files []aTestSource) map[string]map[string]map[int]bool {
	found := map[string]map[string]map[int]bool{}
	for _, f := range files {
		for _, m := range aFuncDeclaration.FindAllStringSubmatchIndex(f.source, -1) {
			name := ""
			for _, group := range [][2]int{{m[2], m[3]}, {m[4], m[5]}} {
				if group[0] >= 0 {
					name = f.source[group[0]:group[1]]
				}
			}
			open := m[1] - 1
			closed := matching(f.source, open)
			if closed < 0 {
				continue
			}
			durations := durationParameters(f.source[open+1 : closed])
			if len(durations) == 0 {
				continue
			}
			start := strings.IndexByte(f.source[closed:], '{')
			for start >= 0 {
				before := strings.TrimSpace(f.source[:closed+start])
				if !strings.HasSuffix(before, "interface") && !strings.HasSuffix(before, "struct") {
					break
				}
				skip := matching(f.source, closed+start)
				if skip < 0 {
					start = -1
					break
				}
				next := strings.IndexByte(f.source[skip:], '{')
				if next < 0 {
					start = -1
					break
				}
				start = skip - closed + next
			}
			if start < 0 {
				continue
			}
			end := matching(f.source, closed+start)
			if end < 0 {
				continue
			}
			body := f.source[closed+start : end]
			for at, param := range durations {
				if param == "_" || !boundsAWait(body, param) {
					continue
				}
				pkg := packageOf(f)
				if found[pkg] == nil {
					found[pkg] = map[string]map[int]bool{}
				}
				if found[pkg][name] == nil {
					found[pkg][name] = map[int]bool{}
				}
				found[pkg][name][at] = true
			}
		}
	}
	return found
}

// helperSecondsBounds names the lines of files that give a helper of the same
// package's test files, one that passes a time.Duration parameter to a wait, a
// bound of whole seconds under 30 (written out or as a name), without a mark on
// the call's line or the line above, or on the name's declaration (mw-gq6.2089).
func helperSecondsBounds(files []aTestSource) []string {
	short := map[string]map[string]bool{}
	for _, f := range files {
		pkg := packageOf(f)
		if short[pkg] == nil {
			short[pkg] = map[string]bool{}
		}
		for name := range shortSecondsNames(f.source) {
			short[pkg][name] = true
		}
	}
	helpers := helperBounds(files)
	underThirty := func(pkg, arg string) bool {
		if m := aLiteralSecondsArgument.FindStringSubmatch(arg); m != nil {
			seconds := 1
			if m[1] != "" {
				seconds, _ = strconv.Atoi(m[1])
			}
			return seconds < 30
		}
		return short[pkg][arg]
	}
	var found []string
	for _, f := range files {
		pkg := packageOf(f)
		found = append(found, unmarkedLines(f.path, f.source, func(code string) bool {
			for name, positions := range helpers[pkg] {
				call := regexp.MustCompile(`(?:^|[^\w])` + regexp.QuoteMeta(name) + `\(`)
				for _, m := range call.FindAllStringIndex(code, -1) {
					if strings.Contains(code[:m[0]], `"`) {
						continue
					}
					open := m[1] - 1
					closed := matching(code, open)
					if closed < 0 {
						continue
					}
					args := topLevelCommas(code[open+1 : closed])
					for at := range positions {
						if at < len(args) && underThirty(pkg, args[at]) {
							return true
						}
					}
				}
			}
			return false
		})...)
	}
	return found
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
		for _, line := range secondsBoundsUnder30(rel, string(source)) {
			t.Errorf("a bound of real seconds under 30 on a wait: wait on internal/hangguard's bound (hangguard.After(), hangguard.Context, hangguard.Wait), or mark it '// a real-time wait: <reason>': %s", line)
		}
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
	for _, line := range namedSecondsBounds(files) {
		t.Errorf("a wait bounded by a name of whole seconds under 30: use internal/hangguard's bound (hangguard.Bound, hangguard.After(), hangguard.Context), or mark the use or the name's declaration '// a real-time wait: <reason>': %s", line)
	}
	for _, line := range helperSecondsBounds(files) {
		t.Errorf("a bound of whole seconds under 30 given to a helper that waits on it: give the helper the hang guard's bound (hangguard.Bound), or mark the call '// a real-time wait: <reason>': %s", line)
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
	found := helperSecondsBounds([]aTestSource{
		{"a/x_test.go", source},
		// another package has no such helper
		{"b/y_test.go", "package b\n\nfunc f() {\nr.waitFor(t, 2*time.Second)\n}"},
	})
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
	deadline := "for deadline := time" + ".Now().Add(guard); ; {"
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
	found := namedSecondsBounds(files)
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
		"case " + after + ":",
		"ctx, cancel := " + ctx,
		"t := " + timer,
		"case <-" + long + ":",
		"case <-" + short + ":",
		"// a real-time wait: nothing must happen in this window",
		"case " + after + ":",
		"case " + after + " // a real-time wait: the subject is the time",
		"// a real-time wait:",
		"case " + after + ":",
		"// " + after,
		deadline,
		"if stamp.After(" + bare + ") {",
		guarded,
		"// a real-time wait: a time stamp compared",
		deadline,
		deadline + " // a real-time wait: a window",
	}, "\n")
	found := secondsBoundsUnder30("x_test.go", source)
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
