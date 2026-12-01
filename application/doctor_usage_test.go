package application_test

import (
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
)

func TestUsageStaleLinesNameTheConsequenceAndTheCureWithinTheStatusWidth(t *testing.T) {
	lines := application.UsageStaleLines()
	text := strings.Join(strings.Fields(strings.Join(lines, " ")), " ")
	for _, want := range []string{
		"STOPPED: " + application.UsageStaleConsequence,
		"CURE: " + application.UsageStaleCure,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the stale lines should say %q, got %q", want, text)
		}
	}
	for _, line := range lines {
		if len([]rune(line)) > application.Width {
			t.Errorf("line %q is wider than the status's %d", line, application.Width)
		}
	}
}
