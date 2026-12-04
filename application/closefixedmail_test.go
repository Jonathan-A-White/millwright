package application

import (
	"strings"
	"testing"
)

func TestTheNoCommitsRefusalMailNamesTheCommandThatClosesAStoryFixedOnMain(t *testing.T) {
	c := &closeOut{id: "mw-1.1", target: "main"}
	c.detail.Story.Title = "The story"
	next := Next{Host: "vps"}
	report := &NextReport{Host: "vps", StoryID: "mw-1.1", Target: "main", Refused: true, Reason: ReasonNoCommits}

	body := next.mayorMail(c, report, MailRefused, "").Body
	cause, fixed := strings.Index(body, CauseLine("mw-1.1")), strings.Index(body, CloseFixedLine("mw-1.1"))
	if fixed < 0 || cause < 0 || fixed < cause {
		t.Errorf("expected the cause line and then the close-fixed line, got:\n%s", body)
	}
	if !strings.Contains(body, "mw close-fixed mw-1.1 <commit>") {
		t.Errorf("expected the mail to name the command, got:\n%s", body)
	}

	report.Reason = ReasonTestsFail
	if body := next.mayorMail(c, report, MailRefused, "").Body; strings.Contains(body, "close-fixed") {
		t.Errorf("expected only a no-commits refusal to name it, got:\n%s", body)
	}
}
