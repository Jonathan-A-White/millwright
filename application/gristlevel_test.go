package application_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// aLevelWithLampas is a home whose checkout of lampas is one commit behind
// origin's main, which a story landed on another host moved, and whose
// [after_landing] table names a line for lampas.
func aLevelWithLampas(t *testing.T) (application.GristLevel, *fakeCheckout, *rigCommands, fakeBuilt, *apptest.FakeMailbox, *bytes.Buffer) {
	t.Helper()
	dir := t.TempDir()
	checkout := &fakeCheckout{head: "1111111aaaaaaaa", tip: "2222222bbbbbbbb"}
	after := &rigCommands{commands: map[string]string{"lampas": "hosts/lampas-morpheus-sync.sh"}}
	built := fakeBuilt{}
	mail := apptest.NewFakeMailbox()
	var out bytes.Buffer
	apps := map[string]string{"lampas": dir}
	return application.GristLevel{
		Apps: apps, Rigs: apps, Checkout: dirCheckouts{dir: checkout},
		Mailbox: mail, Host: "laptop", Out: &out,
		After: application.AfterLandingRun{AfterLanding: after, Built: built, Checkout: dirCheckouts{dir: checkout}},
	}, checkout, after, built, mail, &out
}

// mw-gq6.1843: a story landed on another host moved the home's checkout of
// lampas through the level tick, and the rig's [after_landing] line, which
// builds its Morpheus cache, ran on no host.
func TestTheHomeRunsTheAfterLandingLineWhenItsCheckoutIsLevelledOntoARemoteLanding(t *testing.T) {
	level, checkout, after, built, mail, out := aLevelWithLampas(t)

	if err := level.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if checkout.head != "2222222bbbbbbbb" {
		t.Fatalf("the checkout was not fast-forwarded: %s", checkout.head)
	}
	if after.runs["lampas"] != 1 {
		t.Fatalf("expected lampas's after-landing line run once, ran %d; log:\n%s", after.runs["lampas"], out)
	}
	if built["lampas.deployed"] != "2222222bbbbbbbb" {
		t.Errorf("expected the deployed mark at the new commit, so the home's self-update does not run it again: %v", built)
	}
	if !strings.Contains(out.String(), "after landing: hosts/lampas-morpheus-sync.sh") {
		t.Errorf("expected the run said in the log, got:\n%s", out)
	}

	if err := level.Run(context.Background()); err != nil {
		t.Fatalf("second Run: %v", err)
	}
	if after.runs["lampas"] != 1 {
		t.Errorf("a tick with nothing new ran the line again: %d runs", after.runs["lampas"])
	}
	if inbox, _ := mail.Inbox(context.Background(), application.MayorMailbox); len(inbox) != 0 {
		t.Errorf("a passing line was mailed: %v", inbox)
	}
}

func TestAFailingAfterLandingLineOfALevelledCheckoutIsMailedToTheMayor(t *testing.T) {
	level, _, after, built, mail, out := aLevelWithLampas(t)
	after.ran = application.Ran{Status: 2, Output: "no such mapping m9\n"}

	if err := level.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if after.runs["lampas"] != 1 {
		t.Fatalf("expected the line run once, ran %d", after.runs["lampas"])
	}
	if built["lampas.deployed"] != "" {
		t.Errorf("a failed line set the deployed mark: %v", built)
	}
	if !strings.Contains(out.String(), "exit status 2") {
		t.Errorf("expected the failure said in the log, got:\n%s", out)
	}
	inbox, _ := mail.Inbox(context.Background(), application.MayorMailbox)
	if len(inbox) != 1 {
		t.Fatalf("expected one mail to the Mayor, got %d", len(inbox))
	}
	if !strings.Contains(inbox[0].Subject, "after-landing") || !strings.Contains(inbox[0].Subject, "lampas") {
		t.Errorf("expected the mail to name the after-landing line and the rig, got %q", inbox[0].Subject)
	}
}

func TestALevelRunsNoLineForARigTheHostNamesNone(t *testing.T) {
	level, _, after, _, mail, _ := aLevelWithLampas(t)
	after.commands = map[string]string{}

	if err := level.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if after.runs["lampas"] != 0 {
		t.Errorf("ran a line the host does not name: %d", after.runs["lampas"])
	}
	if inbox, _ := mail.Inbox(context.Background(), application.MayorMailbox); len(inbox) != 0 {
		t.Errorf("mailed for a rig with no line: %v", inbox)
	}
}

func TestALevelLeavesAnAfterLandingLineUnrunWhenTheCheckoutIsLeftAlone(t *testing.T) {
	level, checkout, after, _, _, _ := aLevelWithLampas(t)
	checkout.left = "it has 1 uncommitted path(s): notes.md"

	if err := level.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if after.runs["lampas"] != 0 {
		t.Errorf("ran the line over a checkout that was not moved: %d", after.runs["lampas"])
	}
}
