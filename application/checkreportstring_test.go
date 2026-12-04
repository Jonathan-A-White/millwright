package application_test

import (
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
)

// A report nothing filled in (no branch read, no commit counted, no tip) has no
// refusal and no wait, so Passed() is true of it; String must still not say
// that mw next would land it (mw-oycjczl found it, mw-n3tli6o).
func TestACheckReportWithNoBranchPrintsNoVerdict(t *testing.T) {
	got := application.CheckReport{StoryID: "mw-gq6.1", Host: "yoga"}.String()
	for _, verdict := range []string{"passed", "mw next would land it", "failed"} {
		if strings.Contains(got, verdict) {
			t.Errorf("a report that read nothing prints %q:\n%s", verdict, got)
		}
	}
	if !strings.Contains(got, "mw-gq6.1") {
		t.Errorf("the report names no story:\n%s", got)
	}
}
