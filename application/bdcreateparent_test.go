package application_test

import (
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// mw-gq6.2091: bd hands a parent's labels (his-priority, hitl) down to a child
// made with --parent, so a create through mw bd says --no-inherit-labels unless
// the caller asks for --inherit-labels, which is mw's word and never reaches bd.

// createdWith is the arguments of the one bd create the fake saw.
func createdWith(t *testing.T, bd *apptest.FakeBd) string {
	t.Helper()
	for _, call := range bd.Calls() {
		line := strings.Join(call, " ")
		if strings.Contains(" "+line+" ", " create ") || strings.Contains(" "+line+" ", " new ") {
			return line
		}
	}
	t.Fatalf("no create was run: %v", bd.Calls())
	return ""
}

func TestACreateUnderAParentSaysNoInheritLabels(t *testing.T) {
	for _, tc := range [][]string{
		{"-C", "/vault", "create", "a slice", "--parent", "mw-x.1", "-p", "3"},
		{"create", "a slice", "--parent=mw-x.1"},
		{"new", "a slice", "--parent", "mw-x.1"},
		{"create", "a slice", "-p", "3", "--parent", "mw-x.1", "--silent"},
	} {
		bd := apptest.NewFakeBd()
		if run := runBdRetry(t, bd, tc...); run.exit != 0 {
			t.Fatalf("%v: exit %d %q", tc, run.exit, run.errs.String())
		}
		got := createdWith(t, bd)
		if strings.Count(got, "--no-inherit-labels") != 1 {
			t.Errorf("%v: bd was run as %q, want --no-inherit-labels once", tc, got)
		}
	}
}

func TestACreateThatAlreadySaysNoInheritLabelsIsNotGivenItTwice(t *testing.T) {
	bd := apptest.NewFakeBd()
	runBdRetry(t, bd, "create", "a slice", "--parent", "mw-x.1", "--no-inherit-labels")
	if got := createdWith(t, bd); strings.Count(got, "--no-inherit-labels") != 1 {
		t.Errorf("bd was run as %q, want --no-inherit-labels once", got)
	}
}

func TestACreateThatAsksToInheritLabelsKeepsThemAndBdNeverSeesTheFlag(t *testing.T) {
	for _, flag := range []string{"--inherit-labels"} {
		bd := apptest.NewFakeBd()
		runBdRetry(t, bd, "create", "a slice", "--parent", "mw-x.1", flag)
		got := createdWith(t, bd)
		if strings.Contains(got, "no-inherit-labels") || strings.Contains(got, "--inherit-labels") {
			t.Errorf("bd was run as %q, want neither flag", got)
		}
	}
}

func TestACreateWithNoParentAndOtherCommandsAreRunAsGiven(t *testing.T) {
	for _, tc := range [][]string{
		{"create", "a top bead", "-p", "2"},
		{"update", "mw-x.1", "--parent", "mw-x.2"},
		{"list", "--parent", "mw-x.1", "--all", "--limit", "5"},
	} {
		bd := apptest.NewFakeBd()
		runBdRetry(t, bd, tc...)
		for _, call := range bd.Calls() {
			if strings.Contains(strings.Join(call, " "), "inherit-labels") {
				t.Errorf("%v: bd was run as %q, want no label flag added", tc, call)
			}
		}
	}
}
