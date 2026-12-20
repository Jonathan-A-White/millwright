package application

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

// elapsedBoundFloor is the line under which a test of the infrastructure
// adapters may not bound an elapsed real time: a loaded host takes its time, and
// a bound of seconds read off its clock fails a sound run (mw-gq6.2063).
const elapsedBoundFloor = 30 * time.Second

// infrastructureTestsWithoutElapsedBounds are the test files whose hang guards
// were bounds on how long a call took; they now count what happened, or bound
// the call by a hang guard that only a call that never returns meets.
var infrastructureTestsWithoutElapsedBounds = []string{
	"../infrastructure/hostlock/try_test.go",
	"../infrastructure/doctor/beadssize_test.go",
	"../infrastructure/doctor/curebound_test.go",
	"../infrastructure/rig/slot_test.go",
	"../infrastructure/doctor/previewservers_test.go",
}

// elapsedBoundsUnderTheFloor names each line of a test file that compares an
// elapsed time (time.Since(...), took or waited) with a duration written out
// that is under elapsedBoundFloor, such as `took > 5*time.Second` or
// `took > time.Second+500*time.Millisecond`.
func elapsedBoundsUnderTheFloor(t *testing.T, file string) []string {
	t.Helper()
	source, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	compared := regexp.MustCompile(`(?:time\.Since\([^)]*\)|\b(?:took|waited|elapsed)\b)\s*>=?\s*([^{)]*)`)
	term := regexp.MustCompile(`^(?:(\d+)\s*\*\s*)?time\.(Hour|Minute|Second|Millisecond)$`)
	unit := map[string]time.Duration{"Hour": time.Hour, "Minute": time.Minute, "Second": time.Second, "Millisecond": time.Millisecond}
	var under []string
	for number, line := range strings.Split(string(source), "\n") {
		found := compared.FindStringSubmatch(line)
		if found == nil {
			continue
		}
		var total time.Duration
		readable := true
		for _, part := range strings.Split(found[1], "+") {
			m := term.FindStringSubmatch(strings.TrimSpace(part))
			if m == nil {
				readable = false
				break
			}
			count := 1
			if m[1] != "" {
				fmt.Sscanf(m[1], "%d", &count)
			}
			total += time.Duration(count) * unit[m[2]]
		}
		if readable && total < elapsedBoundFloor {
			under = append(under, fmt.Sprintf("%s:%d bounds an elapsed time by %s, under the %s of a hang guard: %s", file, number+1, total, elapsedBoundFloor, strings.TrimSpace(line)))
		}
	}
	return under
}

func TestNoInfrastructureTestBoundsAnElapsedTimeUnderTheFloor(t *testing.T) {
	for _, file := range infrastructureTestsWithoutElapsedBounds {
		for _, line := range elapsedBoundsUnderTheFloor(t, file) {
			t.Error(line)
		}
	}
}

// The lint reads the forms the five files held: a number of seconds, a sum, and
// time.Since written out.
func TestTheElapsedBoundLintReadsTheFormsTheFilesHeld(t *testing.T) {
	file := t.TempDir() + "/x_test.go"
	body := "if took := time.Since(began); took > 5*time.Second {\n}\n" +
		"if took := time.Since(began); took > time.Second+500*time.Millisecond {\n}\n" +
		"if waited := time.Since(started); waited > 400*time.Millisecond {\n}\n" +
		"if time.Since(started) > 10*time.Second {\n}\n" +
		"if took := time.Since(began); took > 2*time.Minute {\n}\n"
	if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := elapsedBoundsUnderTheFloor(t, file); len(got) != 4 {
		t.Fatalf("expected the four bounds under the floor named and the two minutes left, got %d: %v", len(got), got)
	}
}
