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

// mw-gq6.2092: bd q (quick capture) takes --parent and hands the parent's labels
// down too, and has no --no-inherit-labels, so mw bd runs a q under a --parent as
// a create --silent (the same flags, the same one line of output) with
// --no-inherit-labels.

func TestAQuickCaptureUnderAParentIsRunAsASilentCreateWithNoInheritLabels(t *testing.T) {
	for _, tc := range [][]string{
		{"-C", "/vault", "q", "a slice", "--parent", "mw-x.1", "-p", "3"},
		{"q", "a slice", "--parent=mw-x.1"},
		{"q", "a slice", "-l", "a,b", "--parent", "mw-x.1", "-t", "bug"},
	} {
		bd := apptest.NewFakeBd()
		if run := runBdRetry(t, bd, tc...); run.exit != 0 {
			t.Fatalf("%v: exit %d %q", tc, run.exit, run.errs.String())
		}
		got := createdWith(t, bd)
		for _, want := range []string{" create ", "--silent", "--no-inherit-labels"} {
			if !strings.Contains(" "+got+" ", want) && !strings.Contains(got, want) {
				t.Errorf("%v: bd was run as %q, want %q", tc, got, want)
			}
		}
		if strings.Contains(" "+got+" ", " q ") {
			t.Errorf("%v: bd was run as %q, want no q", tc, got)
		}
		if strings.Count(got, "--no-inherit-labels") != 1 || strings.Count(got, "--silent") != 1 {
			t.Errorf("%v: bd was run as %q, want each flag once", tc, got)
		}
	}
}

func TestAQuickCaptureThatAsksToInheritLabelsIsRunAsAQAndBdNeverSeesTheFlag(t *testing.T) {
	bd := apptest.NewFakeBd()
	runBdRetry(t, bd, "q", "a slice", "--parent", "mw-x.1", "--inherit-labels")
	calls := bd.Calls()
	if len(calls) != 1 {
		t.Fatalf("want one call, got %v", calls)
	}
	got := strings.Join(calls[0], " ")
	if got != "q a slice --parent mw-x.1" {
		t.Errorf("bd was run as %q, want the q as given without --inherit-labels", got)
	}
}

func TestAQuickCaptureWithNoParentIsRunAsGiven(t *testing.T) {
	bd := apptest.NewFakeBd()
	runBdRetry(t, bd, "q", "a top bead", "-p", "2")
	calls := bd.Calls()
	if len(calls) != 1 || strings.Join(calls[0], " ") != "q a top bead -p 2" {
		t.Errorf("want the q as given, got %v", calls)
	}
}
