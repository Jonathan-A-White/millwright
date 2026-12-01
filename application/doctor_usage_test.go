package application_test

import (
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
)

func TestUsageStaleLineNamesTheConsequenceAndTheCure(t *testing.T) {
	line := application.UsageStaleLine()
	for _, want := range []string{
		"mw release-paced releases nothing until mw usage read succeeds",
		"claude auth login on that host, then mw usage read",
	} {
		if !strings.Contains(line, want) {
			t.Errorf("the stale line should say %q, got %q", want, line)
		}
	}
}
