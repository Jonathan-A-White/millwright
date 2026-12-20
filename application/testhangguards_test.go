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
// the time itself (mw-gq6.2078 added the deadline form).

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// aWholeSecondsBound finds the call whose last argument is the bound, in whole
// seconds. A line with a quote before it is source written out in a string (a
// test of a lint), and a sum such as longWait + time.Second is not a bound of 1 s.
var aWholeSecondsBound = regexp.MustCompile(`(?:(?:time\.After|time\.NewTimer|context\.WithTimeout)\((?:[^"]*,\s*)?|time\.Now\(\)\.Add\()(?:(\d+)\s*\*\s*)?time\.Second\s*\)`)

var aWaitMark = regexp.MustCompile(`// a real-time (?:wait|hold):\s*\S`)

// secondsBoundsUnder30 names the lines of source that set a bound of whole
// seconds under 30 without a mark.
func secondsBoundsUnder30(file, source string) []string {
	var found []string
	marked := false
	for number, line := range strings.Split(source, "\n") {
		code := strings.TrimSpace(line)
		mark := aWaitMark.MatchString(code)
		if strings.HasPrefix(code, "//") {
			marked = mark
			continue
		}
		if m := aWholeSecondsBound.FindStringSubmatch(code); m != nil && !mark && !marked {
			seconds := 1
			if m[1] != "" {
				seconds, _ = strconv.Atoi(m[1])
			}
			if seconds < 30 {
				found = append(found, file+":"+strconv.Itoa(number+1)+": "+code)
			}
		}
		marked = mark
	}
	return found
}

func TestNoTestBoundsAWaitByUnder30SecondsOfRealTimeWithoutSayingWhy(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	read := 0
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
		read++
		rel, _ := filepath.Rel(root, path)
		for _, line := range secondsBoundsUnder30(rel, string(source)) {
			t.Errorf("a bound of real seconds under 30 on a wait: wait on internal/hangguard's bound (hangguard.After(), hangguard.Context, hangguard.Wait), or mark it '// a real-time wait: <reason>': %s", line)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if read == 0 {
		t.Fatal("expected the lint to read the repository's test files, it read none")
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
