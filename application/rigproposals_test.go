package application_test

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

func TestTheFiveProposalFormsAndNothingAreParsedTyped(t *testing.T) {
	comment := "Done.\n\nFor the rig memory:\n" +
		"gotcha [bd]: Point every bd call at the vault with -C.\n" +
		"decision [tmux]: Tests use a private socket.\n" +
		"supersede bd-dash-c: Use -C, as its own call.\n" +
		"retire old-note: The script it described is gone.\n" +
		"recheck some-fact: bd 1.4 may have changed it.\n" +
		"nothing\n"
	got := application.ParseFactProposals(comment)
	want := []application.FactProposal{
		{Verb: application.ProposeGotcha, Subject: "bd", Sentence: "Point every bd call at the vault with -C."},
		{Verb: application.ProposeDecision, Subject: "tmux", Sentence: "Tests use a private socket."},
		{Verb: application.ProposeSupersede, Slug: "bd-dash-c", Sentence: "Use -C, as its own call."},
		{Verb: application.ProposeRetire, Slug: "old-note", Sentence: "The script it described is gone."},
		{Verb: application.ProposeRecheck, Slug: "some-fact", Sentence: "bd 1.4 may have changed it."},
		{Verb: application.ProposeNothing},
	}
	if !got.Found {
		t.Fatalf("the section was not found")
	}
	if len(got.Lines) != len(want) {
		t.Fatalf("got %d lines, want %d: %+v", len(got.Lines), len(want), got.Lines)
	}
	for i, line := range got.Lines {
		if line.Malformed != "" {
			t.Errorf("line %d was flagged malformed: %q", i, line.Malformed)
		}
		if !reflect.DeepEqual(line.Proposal, want[i]) {
			t.Errorf("line %d: got %+v, want %+v", i, line.Proposal, want[i])
		}
	}
}

func TestAMalformedProposalLineIsNamed(t *testing.T) {
	for name, line := range map[string]string{
		"a missing colon":       "gotcha [bd] Point every bd call at the vault",
		"an unknown verb":       "remember [bd]: Something.",
		"an empty sentence":     "gotcha [bd]:",
		"a missing subject":     "decision: No subject given.",
		"a slug with a space":   "retire two words: Because.",
		"a verb alone":          "supersede",
		"prose that is no verb": "The tests were slow.",
	} {
		got := application.ParseFactProposals("For the rig memory:\n" + line + "\n")
		if len(got.Lines) != 1 || got.Lines[0].Malformed != line {
			t.Errorf("%s: got %+v, want one malformed line %q", name, got.Lines, line)
		}
	}
}

func TestTheSectionRunsFromItsHeadingToTheEndAndTakesListMarkers(t *testing.T) {
	got := application.ParseFactProposals("gotcha [x]: before the heading, not read.\n" +
		"For the rig memory: nothing\n")
	if len(got.Lines) != 1 || got.Lines[0].Proposal.Verb != application.ProposeNothing {
		t.Errorf("a line after the heading's colon: got %+v", got.Lines)
	}

	got = application.ParseFactProposals("For the rig memory:\n\n- gotcha [bd]: A bulleted one.\n2. nothing.\n")
	if len(got.Lines) != 2 || got.Lines[0].Proposal.Sentence != "A bulleted one." || got.Lines[1].Proposal.Verb != application.ProposeNothing {
		t.Errorf("bullets and blanks: got %+v", got.Lines)
	}

	if got := application.ParseFactProposals("Done. Nothing else."); got.Found {
		t.Errorf("a comment with no section was found to have one: %+v", got)
	}
}

func aRigMemorySection() application.FactProposals {
	return application.ParseFactProposals("Done.\nFor the rig memory:\n" +
		"gotcha [bd]: Point every bd call at the vault with -C.\n" +
		"decision [tmux]: Tests use a private socket.\n" +
		"supersede bd-dash-c: Use -C, as its own call.\n" +
		"retire old-note: The script it described is gone.\n" +
		"recheck some-fact: bd 1.4 may have changed it.\n" +
		"nothing\n")
}

func TestRigMemoryBlockOfAFactsRigKeepsTheMwMemoryLines(t *testing.T) {
	want := "For the rig memory (lampas):\n" +
		"mw memory add lampas --kind gotcha --subject 'bd' --make-room --source mw-9 -- 'Point every bd call at the vault with -C.'\n" +
		"mw memory add lampas --kind decision --subject 'tmux' --make-room --source mw-9 -- 'Tests use a private socket.'\n" +
		"mw memory supersede lampas bd-dash-c --make-room --source mw-9 -- 'Use -C, as its own call.'\n" +
		"mw memory retire lampas old-note --reason 'The script it described is gone.'\n" +
		"mw memory recheck lampas some-fact --why 'bd 1.4 may have changed it.'\n" +
		"nothing"
	if got := aRigMemorySection().RigMemoryBlock("lampas", "mw-9", ""); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestRigMemoryBlockOfAFlatFileRigNamesTheFlatFileForEachVerb(t *testing.T) {
	file := application.FlatRigFile("builder", "postern")
	if file != "seats/builder/rigs/postern.md" {
		t.Fatalf("the flat file is %q", file)
	}
	want := "For the rig memory (postern):\n" +
		"place by hand in seats/builder/rigs/postern.md: gotcha [bd]: Point every bd call at the vault with -C. (mw-9)\n" +
		"place by hand in seats/builder/rigs/postern.md: decision [tmux]: Tests use a private socket. (mw-9)\n" +
		"edit by hand in seats/builder/rigs/postern.md: supersede bd-dash-c: Use -C, as its own call. (mw-9)\n" +
		"edit by hand in seats/builder/rigs/postern.md: retire old-note: The script it described is gone. (mw-9)\n" +
		"edit by hand in seats/builder/rigs/postern.md: recheck some-fact: bd 1.4 may have changed it. (mw-9)\n" +
		"nothing"
	got := aRigMemorySection().RigMemoryBlock("postern", "mw-9", file)
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if strings.Contains(got, "mw memory") {
		t.Errorf("a flat-file rig was handed an mw memory line:\n%s", got)
	}
}

func TestRigMemoryBlockOfAFlatFileRigStillFlagsMalformedLines(t *testing.T) {
	got := application.ParseFactProposals("For the rig memory:\nremember the vault\n").
		RigMemoryBlock("postern", "mw-9", application.FlatRigFile("builder", "postern"))
	if got != "For the rig memory (postern):\nMALFORMED: remember the vault" {
		t.Errorf("got %q", got)
	}
}

// foldersOf is the seat's rigs directory in memory: the rigs that have a folder.
type foldersOf map[string]bool

func (f foldersOf) ReadRigFacts(_ context.Context, _, rig string) (string, map[string]string, bool, error) {
	if !f[rig] {
		return "", nil, false, nil
	}
	return "About.", map[string]string{}, true, nil
}
func (foldersOf) WriteRigFact(context.Context, string, string, string, string) (string, error) {
	return "", nil
}
func (foldersOf) ReadRigEval(context.Context, string, string) (string, bool, error) {
	return "", false, nil
}
func (foldersOf) WriteRigEval(context.Context, string, string, string) (string, error) {
	return "", nil
}

func TestHasFactsFolderAndMemoryAddRefusalAgreeOnWhichRigsHaveOne(t *testing.T) {
	ctx := context.Background()
	files := foldersOf{"lampas": true}
	for rig, want := range map[string]bool{"lampas": true, "postern": false} {
		got, err := application.HasFactsFolder(ctx, files, "builder", rig)
		if err != nil || got != want {
			t.Errorf("%s: HasFactsFolder = %v, %v; want %v", rig, got, err, want)
		}
		err = application.Memory{Files: files, Seat: "builder", Out: io.Discard}.List(ctx, application.MemoryList{Rig: rig})
		refused := err != nil && strings.Contains(err.Error(), "make seats/builder/rigs/"+rig+"/ first")
		if refused == want {
			t.Errorf("%s: has folder %v but the list's error was %v", rig, want, err)
		}
	}
}

func TestAReadyMemoryCommandIsParsedToTheSameProposalAsTheTypedForm(t *testing.T) {
	comment := "Done.\n\nFor the rig memory:\n" +
		"mw memory add millwright --kind gotcha --subject bd --source mw-gq6.771 \"Point every bd call at the vault with -C.\"\n" +
		"- mw memory add millwright --kind decision --subject 'tmux' --slug private-socket 'Tests use a builder'\\''s private socket.'\n" +
		"mw memory supersede millwright bd-dash-c --source mw-gq6.771 \"Use -C, as its own call.\"\n" +
		"mw memory retire millwright old-note --reason \"The script it described is gone.\"\n" +
		"mw memory recheck millwright some-fact --why \"bd 1.4 may have changed it.\"\n"
	got := application.ParseFactProposals(comment)
	want := []application.FactProposal{
		{Verb: application.ProposeGotcha, Subject: "bd", Sentence: "Point every bd call at the vault with -C."},
		{Verb: application.ProposeDecision, Subject: "tmux", NewSlug: "private-socket", Sentence: "Tests use a builder's private socket."},
		{Verb: application.ProposeSupersede, Slug: "bd-dash-c", Sentence: "Use -C, as its own call."},
		{Verb: application.ProposeRetire, Slug: "old-note", Sentence: "The script it described is gone."},
		{Verb: application.ProposeRecheck, Slug: "some-fact", Sentence: "bd 1.4 may have changed it."},
	}
	if len(got.Lines) != len(want) {
		t.Fatalf("got %d lines, want %d: %+v", len(got.Lines), len(want), got.Lines)
	}
	for i, line := range got.Lines {
		if line.Malformed != "" || !reflect.DeepEqual(line.Proposal, want[i]) {
			t.Errorf("line %d: got %+v, want %+v", i, line, want[i])
		}
	}
	// The mail renders each as the command that places it, with the story as source
	// and a slug the Builder chose kept.
	block := got.RigMemoryBlock("millwright", "mw-gq6.771", "")
	for _, wantLine := range []string{
		"mw memory add millwright --kind gotcha --subject 'bd' --make-room --source mw-gq6.771 -- 'Point every bd call at the vault with -C.'",
		"mw memory add millwright --kind decision --subject 'tmux' --slug private-socket --make-room --source mw-gq6.771 -- 'Tests use a builder'\\''s private socket.'",
	} {
		if !strings.Contains(block, wantLine) {
			t.Errorf("the block lacks %q:\n%s", wantLine, block)
		}
	}
}

func TestAMemoryCommandThatCannotBeReadIsNamedMalformed(t *testing.T) {
	for name, line := range map[string]string{
		"an add without a subject":   "mw memory add millwright --kind gotcha 'A sentence.'",
		"an add of a wrong kind":     "mw memory add millwright --kind note --subject bd 'A sentence.'",
		"an unclosed quote":          "mw memory add millwright --kind gotcha --subject bd 'A sentence.",
		"a retire without a reason":  "mw memory retire millwright old-note",
		"an unknown flag":            "mw memory add millwright --kind gotcha --subject bd --bogus x 'A sentence.'",
		"an unknown mw memory verb":  "mw memory forget millwright old-note",
		"a command with extra words": "mw memory add millwright --kind gotcha --subject bd 'One.' 'Two.'",
		"a retire with a bad slug":   "mw memory retire millwright 'two words' --reason x",
		"an empty sentence":          "mw memory add millwright --kind gotcha --subject bd ''",
	} {
		got := application.ParseFactProposals("For the rig memory:\n" + line + "\n")
		if len(got.Lines) != 1 || got.Lines[0].Malformed != line {
			t.Errorf("%s: got %+v, want one malformed line %q", name, got.Lines, line)
		}
	}
}

func TestEachFormulaAsksForReadyMemoryCommands(t *testing.T) {
	for _, file := range []string{"tdd-feature.formula.json", "chore.formula.json"} {
		raw, err := os.ReadFile(filepath.Join("..", "formulas", file))
		if err != nil {
			t.Fatalf("reading %s: %v", file, err)
		}
		var formula struct {
			Steps []struct {
				ID          string `json:"id"`
				Description string `json:"description"`
			} `json:"steps"`
		}
		if err := json.Unmarshal(raw, &formula); err != nil {
			t.Fatalf("decoding %s: %v", file, err)
		}
		closing := 0
		for _, s := range formula.Steps {
			if !strings.Contains(s.Description, "For the rig memory:") {
				continue
			}
			closing++
			for _, want := range []string{"mw memory add <rig> --kind", "mw memory supersede <rig> <slug>", "mw memory retire <rig> <slug> --reason", "mw memory recheck <rig> <slug> --why"} {
				if !strings.Contains(s.Description, want) {
					t.Errorf("%s step %s: expected it to ask for %q, got %q", file, s.ID, want, s.Description)
				}
			}
		}
		if closing == 0 {
			t.Errorf("%s: no closing step names the rig memory section", file)
		}
	}
}

// mw-tkszyqr's own closing line, written after its rig-memory section.
const tkszyqrDocs = "Docs: read CLAUDE.md; unused because the work was in the grind, its example and the grind-examples test, none of which it covers."

func TestADocsLineAfterTheRigMemorySectionIsNotAProposalAndIsRead(t *testing.T) {
	comment := "Done.\n\nFor the rig memory:\nnothing\n" + tkszyqrDocs + "\n"
	if got := application.ParseFactProposals(comment); len(got.Lines) != 1 || got.Lines[0].Malformed != "" {
		t.Errorf("the Docs line was read as part of the section: %+v", got.Lines)
	}
	if got := application.ParseCommonErrors("For common errors:\nnothing\n" + tkszyqrDocs); len(got.Lines) != 1 || got.Lines[0].Malformed != "" {
		t.Errorf("the Docs line was read as a common error: %+v", got.Lines)
	}
	want := application.DocsReading{
		Found: true, Files: "CLAUDE.md", Verdict: "unused",
		Because: "the work was in the grind, its example and the grind-examples test, none of which it covers.",
	}
	if got := application.ParseDocsReading(comment); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestADocsLineIsReadWhereverItSitsAndInEachVerdict(t *testing.T) {
	for _, verdict := range []string{"helped", "unused", "hurt"} {
		for name, comment := range map[string]string{
			"first":    "Docs: read a.md, b.md; " + verdict + " because it said so.\nDone.",
			"bulleted": "Done.\n- **Docs:** read a.md, b.md; " + verdict + " because it said so.\nMore.",
		} {
			got := application.ParseDocsReading(comment)
			if !got.Found || got.Unread != "" || got.Files != "a.md, b.md" || got.Verdict != verdict || got.Because != "it said so." {
				t.Errorf("%s/%s: got %+v", name, verdict, got)
			}
		}
	}
}

func TestParseDocsReadingOfABacktickedLine(t *testing.T) {
	bare := "Docs: read a.md, b.md; helped because it said so."
	want := application.ParseDocsReading(bare)
	if !want.Found || want.Unread != "" {
		t.Fatalf("the bare line is not read: %+v", want)
	}
	for name, line := range map[string]string{
		"one pair":        "`" + bare + "`",
		"triple":          "```" + bare + "```",
		"bulleted":        "- `" + bare + "`",
		"after a comment": "Done.\n`" + bare + "`\n",
	} {
		if got := application.ParseDocsReading(line); got != want {
			t.Errorf("%s: got %+v, want %+v", name, got, want)
		}
	}
	// A backticked mention of the heading is still not a Docs line.
	if got := application.ParseDocsReading("`Docs:` is the heading I used."); got.Found {
		t.Errorf("a mention was read as a Docs line: %+v", got)
	}
}

func TestADocsLineNotOfTheShapeIsKeptUnread(t *testing.T) {
	got := application.ParseDocsReading("Done.\nDocs: I read the codemap and it was fine.\n")
	if !got.Found || got.Unread != "I read the codemap and it was fine." || got.Files != "" || got.Verdict != "" {
		t.Errorf("got %+v", got)
	}
	if got := application.ParseDocsReading("Done. The Docs: line is not here."); got.Found {
		t.Errorf("a mention in a sentence was read: %+v", got)
	}
	if got := application.ParseDocsReading("Docs: read a.md; maybe because x"); got.Verdict != "" || got.Unread == "" {
		t.Errorf("an unknown verdict was taken: %+v", got)
	}
}

func TestTheDocsLineShowsInTheLandedMailAndTheLedgerRow(t *testing.T) {
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story"})
	if err := tracker.CommentOnStory(ctx, "mw-x.1", "Done.\n\nFor the rig memory:\nnothing\n"+tkszyqrDocs); err != nil {
		t.Fatal(err)
	}
	vault := newFakeVault()
	vault.written["mw-x.1/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
	lands := &aLandingLanding{fakeRetryLanding{AheadCount: 1}}
	mailbox := apptest.NewFakeMailbox()

	report, err := application.Next{
		Tracker: tracker, Vault: vault, Worktrees: lands, Landing: lands,
		Checks: &scriptedChecks{passes: []bool{true}}, Slot: aSlot{}, Mailbox: mailbox,
		RetryWait: func(context.Context, time.Duration) error { return nil },
		Seat:      "builder", Host: "laptop",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  io.Discard, Err: io.Discard,
	}.Run(ctx, "mw-x.1")
	if err != nil || !report.Landed {
		t.Fatalf("expected a landing, got err %v and %+v", err, report)
	}
	mail, _ := mailbox.Inbox(ctx, application.MayorMailbox)
	var body string
	for _, m := range mail {
		if strings.HasPrefix(m.Subject, application.MailLanded) {
			body = m.Body
		}
	}
	if strings.Contains(body, "MALFORMED") {
		t.Errorf("the Landed mail flags a line malformed:\n%s", body)
	}
	line := "docs    files: CLAUDE.md; verdict: unused; because: the work was in the grind, its example and the grind-examples test, none of which it covers."
	if !strings.Contains(body, line) {
		t.Errorf("the Landed mail has no docs line %q:\n%s", line, body)
	}
	if len(vault.ledger) != 1 || !strings.Contains(vault.ledger[0], "docs: CLAUDE.md (unused)") {
		t.Errorf("the ledger row does not carry the docs files and verdict: %q", vault.ledger)
	}
}

func TestParseFactProposalsStopsAtABlankLineAfterNothing(t *testing.T) {
	got := application.ParseFactProposals("Done.\n\nFor the rig memory: nothing\n\nNot used: no subagents.\n")
	if !got.Found || len(got.Lines) != 1 || got.Lines[0].Malformed != "" || got.Lines[0].Proposal.Verb != application.ProposeNothing {
		t.Errorf("the paragraph after 'nothing' is not a proposal, got %+v", got)
	}
	got = application.ParseFactProposals("For the rig memory:\nnothing\n\nNot used: no subagents.\n")
	if len(got.Lines) != 1 || got.Lines[0].Malformed != "" {
		t.Errorf("nothing on its own line: got %+v", got.Lines)
	}
}

func TestABacktickedMemoryCommandIsAProposal(t *testing.T) {
	bare := "mw memory add millwright --kind gotcha --subject x --source mw-1 \"A fact.\""
	want := application.ParseFactProposals("For the rig memory:\n" + bare + "\n")
	if len(want.Lines) != 1 || want.Lines[0].Malformed != "" {
		t.Fatalf("the bare line should be a proposal, got %+v", want.Lines)
	}
	wantCommand := want.Lines[0].Proposal.MemoryCommand("millwright", "mw-1")
	for name, line := range map[string]string{
		"single backticks":       "`" + bare + "`",
		"a list marker and them": "- `" + bare + "`",
		"triple backticks":       "```" + bare + "```",
		"spaces inside them":     "` " + bare + " `",
	} {
		got := application.ParseFactProposals("For the rig memory:\n" + line + "\n")
		if len(got.Lines) != 1 || got.Lines[0].Malformed != "" {
			t.Errorf("%s: want one proposal, got %+v", name, got.Lines)
			continue
		}
		if cmd := got.Lines[0].Proposal.MemoryCommand("millwright", "mw-1"); cmd != wantCommand {
			t.Errorf("%s: got %q, want %q", name, cmd, wantCommand)
		}
	}
	for name, line := range map[string]string{
		"an opening backtick only": "`" + bare,
		"unequal fences":           "```" + bare + "`",
	} {
		got := application.ParseFactProposals("For the rig memory:\n" + line + "\n")
		if len(got.Lines) != 1 || got.Lines[0].Malformed != line {
			t.Errorf("%s: want one malformed line %q, got %+v", name, line, got.Lines)
		}
	}
}

// The closing comment of mw-gq6.1330 wrapped its whole mw memory command in
// one inline-code span; the landing mail printed it as MALFORMED (mw-gq6.1365).
const gq61330Line = "`mw memory add millwright --kind decision --subject doctor-step-budget --source mw-gq6.1330 \"Doctor.StepBudget (cmd/mw doctorStepBudget 30 s) extends RunBudget to the run's end for cures, note writes/clears and the verdict (Doctor.step): cut and said as cure-failed or note-failed; RunBudget + StepBudget + 30 s is held under the unit's TimeoutStartSec by contrib/unittimeout_test.go.\"`"

func TestTheGq61330BacktickedLineIsAProposalAlsoAfterAListMarker(t *testing.T) {
	for name, line := range map[string]string{
		"bare span":   gq61330Line,
		"list marker": "- " + gq61330Line,
		"numbered":    "1. " + gq61330Line,
	} {
		got := application.ParseFactProposals("For the rig memory:\n" + line + "\n")
		if len(got.Lines) != 1 || got.Lines[0].Malformed != "" {
			t.Fatalf("%s: want one proposal, got %+v", name, got.Lines)
		}
		p := got.Lines[0].Proposal
		if p.Verb != application.ProposalVerb("decision") || p.Subject != "doctor-step-budget" || !strings.HasPrefix(p.Sentence, "Doctor.StepBudget (cmd/mw") {
			t.Errorf("%s: got %+v", name, p)
		}
	}
}

func TestABacktickInsideTheQuotedSentenceIsKept(t *testing.T) {
	inner := "mw memory add millwright --kind gotcha --subject x --source mw-1 \"Call `Foo` first, then `Bar`.\""
	for name, line := range map[string]string{
		"bare":      inner,
		"in a span": "`" + inner + "`",
		"list":      "- `" + inner + "`",
	} {
		got := application.ParseFactProposals("For the rig memory:\n" + line + "\n")
		if len(got.Lines) != 1 || got.Lines[0].Malformed != "" {
			t.Fatalf("%s: want one proposal, got %+v", name, got.Lines)
		}
		if s := got.Lines[0].Proposal.Sentence; s != "Call `Foo` first, then `Bar`." {
			t.Errorf("%s: sentence %q", name, s)
		}
	}
}

// The closing comment of mw-gq6.1369 wrapped its whole mw memory command in
// backticks; a sentence that begins with -- could not be read or pasted
// (mw-gq6.1370).
const gq61369Line = "`mw memory add millwright --kind gotcha --subject giveway-windows-home --source mw-gq6.1369 \"The desktop runs Windows 11 Home, which has no quser.exe: contrib/windows/giveway.ps1 Screen-Occupied falls back to the console session and logs screen=quser, screen=console or screen=error(...); a PowerShell exe call there needs a branch for its absence.\"`"

func TestProposalLinesInBackticksAndWithAnEndOfFlagsAreRead(t *testing.T) {
	gq61369Sentence := "The desktop runs Windows 11 Home, which has no quser.exe: contrib/windows/giveway.ps1 Screen-Occupied falls back to the console session and logs screen=quser, screen=console or screen=error(...); a PowerShell exe call there needs a branch for its absence."
	for name, tc := range map[string]struct {
		line string
		want application.FactProposal
	}{
		"the gq6.1369 backticked command": {gq61369Line, application.FactProposal{Verb: application.ProposeGotcha, Subject: "giveway-windows-home", Sentence: gq61369Sentence}},
		"a backticked subject form":       {"`gotcha [bd]: Point every bd call at the vault with -C.`", application.FactProposal{Verb: application.ProposeGotcha, Subject: "bd", Sentence: "Point every bd call at the vault with -C."}},
		"a sentence starting with --": {"mw memory add millwright --kind gotcha --subject flags --source mw-1 -- '--flag is read as a flag.'",
			application.FactProposal{Verb: application.ProposeGotcha, Subject: "flags", Sentence: "--flag is read as a flag."}},
		"a sentence starting with a dash, backticked": {"`mw memory supersede millwright old-fact --source mw-1 -- '- a bullet in the sentence.'`",
			application.FactProposal{Verb: application.ProposeSupersede, Slug: "old-fact", Sentence: "- a bullet in the sentence."}},
		"flags after the end of flags are positional": {"mw memory add millwright --kind decision --subject s --source mw-1 -- --kind",
			application.FactProposal{Verb: application.ProposeDecision, Subject: "s", Sentence: "--kind"}},
	} {
		got := application.ParseFactProposals("For the rig memory:\n" + tc.line + "\n")
		if len(got.Lines) != 1 || got.Lines[0].Malformed != "" {
			t.Errorf("%s: want one proposal, got %+v", name, got.Lines)
			continue
		}
		if !reflect.DeepEqual(got.Lines[0].Proposal, tc.want) {
			t.Errorf("%s: got %+v, want %+v", name, got.Lines[0].Proposal, tc.want)
		}
	}
}

func TestThePrintedMemoryCommandHasAnEndOfFlagsAndRoundTrips(t *testing.T) {
	for _, p := range []application.FactProposal{
		{Verb: application.ProposeGotcha, Subject: "bd", Sentence: "--flag-like start."},
		{Verb: application.ProposeDecision, Subject: "tmux", NewSlug: "private-socket", Sentence: "- dash start."},
		{Verb: application.ProposeSupersede, Slug: "old-fact", Sentence: "--new sentence."},
		{Verb: application.ProposeSupersede, Slug: "old-fact", NewSlug: "newer", Sentence: "A plain sentence."},
	} {
		cmd := p.MemoryCommand("millwright", "mw-1")
		if !strings.Contains(cmd, " -- '") {
			t.Errorf("the printed command has no -- before the sentence: %s", cmd)
		}
		got := application.ParseFactProposals("For the rig memory:\n" + cmd + "\n")
		if len(got.Lines) != 1 || got.Lines[0].Malformed != "" || !reflect.DeepEqual(got.Lines[0].Proposal, p) {
			t.Errorf("%s: round trip gave %+v, want %+v", cmd, got.Lines, p)
		}
	}
}

// A line with a closing backtick and no opening one is not a proposal: the
// backtick would be kept in its sentence (mw-gq6.1373). The same holds for a
// common errors line.
func TestAStrayClosingBacktickMakesAMemoryLineMalformed(t *testing.T) {
	bare := "mw memory add millwright --kind gotcha --subject x --source mw-1 \"A fact.\""
	for name, line := range map[string]string{
		"a memory command":      bare + "`",
		"after a list marker":   "- " + bare + "`",
		"a typed line":          "gotcha [bd]: Point every bd call at the vault with -C.`",
		"a closing triple only": bare + "```",
	} {
		got := application.ParseFactProposals("For the rig memory:\n" + line + "\n")
		if len(got.Lines) != 1 || got.Lines[0].Malformed == "" {
			t.Errorf("%s: want one malformed line, got %+v", name, got.Lines)
		}
	}
	// A backtick pair inside the sentence, even at its end, is not stray.
	for name, line := range map[string]string{
		"a code word at the end": "gotcha [bd]: Point every call at the vault with `-C`",
		"inside a span":          "`gotcha [bd]: Point every call at the vault with `-C``",
	} {
		got := application.ParseFactProposals("For the rig memory:\n" + line + "\n")
		if len(got.Lines) != 1 || got.Lines[0].Malformed != "" {
			t.Errorf("%s: want one proposal, got %+v", name, got.Lines)
		}
	}
	errs := application.ParseCommonErrors("For common errors:\nsome-class: a fault in a thing`\n")
	if len(errs.Lines) != 1 || errs.Lines[0].Malformed == "" {
		t.Errorf("common errors: want one malformed line, got %+v", errs.Lines)
	}
}

// theLandedMailOfAStoryWithComments lands a story whose closing comments are
// comments, oldest first, and returns the Landed mail's body (mw-gq6.1258).
func theLandedMailOfAStoryWithComments(t *testing.T, comments ...string) string {
	t.Helper()
	ctx := context.Background()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-x", domain.Path{Rig: "millwright", Branch: "main", Harness: domain.HarnessClaude, Model: "sonnet", Effort: "high", Formula: "tdd-feature", Host: "laptop"})
	tracker.AddStory("mw-x", domain.Story{ID: "mw-x.1", Title: "A story"})
	for _, comment := range comments {
		if err := tracker.CommentOnStory(ctx, "mw-x.1", comment); err != nil {
			t.Fatal(err)
		}
	}
	vault := newFakeVault()
	vault.written["mw-x.1/"+application.ResultFileNameForAttempt(1)] = `{"subtype":"success"}`
	lands := &aLandingLanding{fakeRetryLanding{AheadCount: 1}}
	mailbox := apptest.NewFakeMailbox()
	report, err := application.Next{
		Tracker: tracker, Vault: vault, Worktrees: lands, Landing: lands,
		Checks: &scriptedChecks{passes: []bool{true}}, Slot: aSlot{}, Mailbox: mailbox,
		RetryWait: func(context.Context, time.Duration) error { return nil },
		Seat:      "builder", Host: "laptop",
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
		Out:  io.Discard, Err: io.Discard,
	}.Run(ctx, "mw-x.1")
	if err != nil || !report.Landed {
		t.Fatalf("expected a landing, got err %v and %+v", err, report)
	}
	mail, _ := mailbox.Inbox(ctx, application.MayorMailbox)
	for _, m := range mail {
		if strings.HasPrefix(m.Subject, application.MailLanded) {
			return m.Body
		}
	}
	t.Fatalf("no Landed mail in %+v", mail)
	return ""
}

const firstAttemptMemory = "Done.\n\nFor the rig memory:\nmw memory add millwright --kind gotcha --subject nextmail --source mw-x.1 \"The first attempt fact.\"\n"

func TestASentBackAttemptsNothingDoesNotHideTheFirstAttemptsMemoryLine(t *testing.T) {
	body := theLandedMailOfAStoryWithComments(t, firstAttemptMemory, "Changed no code.\n\nFor the rig memory: nothing\n")
	if !strings.Contains(body, "The first attempt fact.") {
		t.Errorf("the Landed mail lost the first attempt's memory line:\n%s", body)
	}
}

func TestASentBackAttemptsOwnMemoryLineStillWins(t *testing.T) {
	body := theLandedMailOfAStoryWithComments(t, firstAttemptMemory,
		"Again.\n\nFor the rig memory:\nmw memory add millwright --kind gotcha --subject nextmail --source mw-x.1 \"The second attempt fact.\"\n")
	if !strings.Contains(body, "The second attempt fact.") || strings.Contains(body, "The first attempt fact.") {
		t.Errorf("the newest comment's memory line does not win:\n%s", body)
	}
}

func TestASentBackAttemptsNothingDoesNotHideTheFirstAttemptsCommonErrorsLine(t *testing.T) {
	body := theLandedMailOfAStoryWithComments(t,
		"Done.\n\nFor common errors:\nthe-first-class: the first attempt's symptom\n\nFor the rig memory: nothing\n",
		"Changed no code.\n\nFor common errors:\nnothing\n\nFor the rig memory: nothing\n")
	if !strings.Contains(body, "the-first-class") {
		t.Errorf("the Landed mail lost the first attempt's common-errors line:\n%s", body)
	}
}

func TestASentBackAttemptsOwnCommonErrorsLineStillWins(t *testing.T) {
	body := theLandedMailOfAStoryWithComments(t,
		"Done.\n\nFor common errors:\nthe-first-class: the first symptom\n\nFor the rig memory: nothing\n",
		"Again.\n\nFor common errors:\nthe-second-class: the second symptom\n\nFor the rig memory: nothing\n")
	if !strings.Contains(body, "the-second-class") || strings.Contains(body, "the-first-class") {
		t.Errorf("the newest comment's common-errors line does not win:\n%s", body)
	}
}

func TestParseFactProposalsLeavesOutABuildersParenthesisedNoteLine(t *testing.T) {
	line := "mw memory add millwright --kind gotcha --subject x --source mw-1 \"A fact.\""
	got := application.ParseFactProposals("For the rig memory:\n" + line + "\n(nothing else to propose.)\n")
	if !got.Found || len(got.Lines) != 1 || got.Lines[0].Malformed != "" {
		t.Errorf("want one proposal and no Malformed, got %+v", got)
	}
	got = application.ParseFactProposals("For the rig memory:\n(I proposed no more.)\n\n" + line + "\n")
	if len(got.Lines) != 1 || got.Lines[0].Malformed != "" {
		t.Errorf("a note before a blank line does not end the section, got %+v", got.Lines)
	}
}

func TestParseFactProposalsReadsNothingWithItsReasonAsNothing(t *testing.T) {
	for _, line := range []string{"nothing (no fact)", "Nothing: no fact.", "- **nothing** — by design"} {
		got := application.ParseFactProposals("For the rig memory:\n" + line)
		if !got.Found || len(got.Lines) != 1 || got.Lines[0].Malformed != "" || got.Lines[0].Proposal.Verb != application.ProposeNothing {
			t.Errorf("%q should be one ProposeNothing, got %+v", line, got)
		}
	}
	got := application.ParseFactProposals("For the rig memory:\nNothing stops the clock when it is slow")
	if len(got.Lines) != 1 || got.Lines[0].Malformed == "" {
		t.Errorf("a sentence that starts with nothing is Malformed, got %+v", got.Lines)
	}
}

// The add a Landed mail prints carries --make-room, so a paste on a rig whose
// boot render is full makes the room, or writes the fact demoted with its
// question when nothing can be taken, rather than leaving the render over its
// budget (mw-gq6.1854). A supersede carries it too (mw-gq6.1855); a retire has no such flag.
func TestTheMailsAddLineCarriesMakeRoomAndRoundTrips(t *testing.T) {
	for _, p := range []application.FactProposal{
		{Verb: application.ProposeGotcha, Subject: "bd", Sentence: "Point every bd call at the vault."},
		{Verb: application.ProposeDecision, Subject: "tmux", NewSlug: "private-socket", Sentence: "Tests use a private socket."},
	} {
		cmd := p.MemoryCommand("spell-forge", "mw-1")
		if !strings.HasPrefix(cmd, "mw memory add spell-forge ") || !strings.Contains(cmd, " --make-room ") {
			t.Errorf("the mail's add line has no --make-room: %s", cmd)
		}
		got := application.ParseFactProposals("For the rig memory:\n" + cmd + "\n")
		if len(got.Lines) != 1 || got.Lines[0].Malformed != "" || !reflect.DeepEqual(got.Lines[0].Proposal, p) {
			t.Errorf("%s: round trip gave %+v, want %+v", cmd, got.Lines, p)
		}
	}
	for _, p := range []application.FactProposal{
		{Verb: application.ProposeRetire, Slug: "old-fact", Sentence: "Gone."},
		{Verb: application.ProposeRecheck, Slug: "old-fact", Sentence: "Maybe."},
	} {
		if cmd := p.MemoryCommand("spell-forge", "mw-1"); strings.Contains(cmd, "--make-room") {
			t.Errorf("a command that takes no --make-room was given one: %s", cmd)
		}
	}
	sup := application.FactProposal{Verb: application.ProposeSupersede, Slug: "old-fact", NewSlug: "new-fact", Sentence: "A plain sentence."}
	cmd := sup.MemoryCommand("spell-forge", "mw-1")
	if !strings.HasPrefix(cmd, "mw memory supersede spell-forge old-fact ") || !strings.Contains(cmd, " --make-room ") {
		t.Errorf("the mail's supersede line has no --make-room: %s", cmd)
	}
	if got := application.ParseFactProposals("For the rig memory:\n" + cmd + "\n"); len(got.Lines) != 1 || got.Lines[0].Malformed != "" || !reflect.DeepEqual(got.Lines[0].Proposal, sup) {
		t.Errorf("%s: round trip gave %+v, want %+v", cmd, got.Lines, sup)
	}
	// A Builder who writes --make-room in a proposal is read too, the flag taking no value.
	got := application.ParseFactProposals("For the rig memory:\n" +
		"mw memory add millwright --kind gotcha --subject x --make-room --source mw-1 \"A fact.\"\n")
	want := application.FactProposal{Verb: application.ProposeGotcha, Subject: "x", Sentence: "A fact."}
	if len(got.Lines) != 1 || got.Lines[0].Malformed != "" || !reflect.DeepEqual(got.Lines[0].Proposal, want) {
		t.Errorf("a proposal with --make-room: got %+v, want %+v", got.Lines, want)
	}
}

// A Mayor's comment that says only that it agrees with the Builder's rig-memory
// lines does not hide them (mw-gq6.1574); one with a line of its own does.
func TestRigMemoryProposalsPassOverAMayorsCommentThatAgreesWithTheBuilders(t *testing.T) {
	body := theLandedMailOfAStoryWithComments(t, firstAttemptMemory,
		"Re-scoped: the acceptance is met.\n\nFor the rig memory: as the Builder's comment proposes\n")
	if !strings.Contains(body, "The first attempt fact.") || strings.Contains(body, "Malformed") {
		t.Errorf("the Mayor's agreeing comment hid the Builder's memory line:\n%s", body)
	}
}

func TestRigMemoryProposalsKeepAMayorsCommentWithALineOfItsOwn(t *testing.T) {
	body := theLandedMailOfAStoryWithComments(t, firstAttemptMemory,
		"Re-scoped.\n\nFor the rig memory:\nmw memory add millwright --kind decision --subject nextmail --source mw-x.1 \"The Mayor's own fact.\"\n")
	if !strings.Contains(body, "own fact.") || strings.Contains(body, "The first attempt fact.") {
		t.Errorf("a Mayor's comment with a line of its own does not win:\n%s", body)
	}
}
