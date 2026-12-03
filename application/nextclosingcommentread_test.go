package application

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/domain"
)

// readFailLanding fails the read of the branch's commits with err, or after the
// first fails times, says the newest commit was made at committed.
type readFailLanding struct {
	Landing
	committed time.Time
	err       error
	fails     int
	reads     int
}

func (l *readFailLanding) Commits(context.Context, string, string, string) ([]Commit, error) {
	l.reads++
	if l.err != nil && l.reads <= l.fails {
		return nil, l.err
	}
	return []Commit{{Committed: l.committed}}, nil
}

// readFailTracker holds a story's comments and fails the read of them with err
// the first fails times.
type readFailTracker struct {
	WorkTracker
	comments []Comment
	err      error
	fails    int
	reads    int
}

func (t *readFailTracker) StoryComments(context.Context, string) ([]Comment, error) {
	t.reads++
	if t.err != nil && t.reads <= t.fails {
		return nil, t.err
	}
	return t.comments, nil
}

const aRealClosingComment = "Done.\n\nInternal: nothing for the Governor to look at\n\nFor the rig memory:\nnothing"

func closingReadNext(landing *readFailLanding, tracker *readFailTracker) (Next, *closeOut) {
	n := Next{Landing: landing, Tracker: tracker, RetryWait: func(context.Context, time.Duration) error { return nil }}
	c := &closeOut{id: "mw-t.1", rigDir: "/rig", branch: "mw/mw-t.1", target: "main"}
	c.detail.Molecule.RootID = "mw-mol-1"
	return n, c
}

func aStoryWithItsClosingComment() (*readFailLanding, *readFailTracker) {
	at := time.Now()
	return &readFailLanding{committed: at},
		&readFailTracker{comments: []Comment{{Text: aRealClosingComment, Created: at.Add(time.Minute)}}}
}

func TestAClosingCommentThatCannotBeReadIsNotRefusedAsMissingAndTheClaimIsKept(t *testing.T) {
	timeout := errors.New("bd comments mw-t.1 --json: Dolt server unreachable: i/o timeout")
	landing, tracker := aStoryWithItsClosingComment()
	tracker.err, tracker.fails = timeout, 100
	n, c := closingReadNext(landing, tracker)
	refusal, refused := n.closingCommentRefusal(context.Background(), c, &NextReport{}, "main")
	if !refused || refusal.Reason != ReasonTrackerFailed {
		t.Fatalf("expected a refusal for %s, got %+v, %v", ReasonTrackerFailed, refusal, refused)
	}
	if !strings.Contains(refusal.Why, "the comments of mw-t.1 could not be read") || !strings.Contains(refusal.Why, "i/o timeout") {
		t.Errorf("expected the refusal to name the read and its failure, got %q", refusal.Why)
	}
	if ContinuesFrom(refusal.Reason) {
		t.Errorf("expected %s not to hand its branch on", refusal.Reason)
	}
}

func TestAClosingCommentWhoseCommitsCannotBeReadIsNotRefusedAsMissingAndTheClaimIsKept(t *testing.T) {
	landing, tracker := aStoryWithItsClosingComment()
	landing.err, landing.fails = errors.New("git log: bad object"), 100
	n, c := closingReadNext(landing, tracker)
	refusal, refused := n.closingCommentRefusal(context.Background(), c, &NextReport{}, "main")
	if !refused || refusal.Reason != ReasonGitFailed {
		t.Fatalf("expected a refusal for %s, got %+v, %v", ReasonGitFailed, refusal, refused)
	}
	if !strings.Contains(refusal.Why, "the commits of mw/mw-t.1 could not be read") || !strings.Contains(refusal.Why, "bad object") {
		t.Errorf("expected the refusal to name the read and its failure, got %q", refusal.Why)
	}
}

func TestAClosingCommentReadThatMetAPassingFaultIsTriedAgainAndFound(t *testing.T) {
	landing, tracker := aStoryWithItsClosingComment()
	tracker.err = &TransientFault{Why: "dolt server unreachable", Err: errors.New("i/o timeout")}
	tracker.fails = 2
	n, c := closingReadNext(landing, tracker)
	report := &NextReport{}
	if refusal, refused := n.closingCommentRefusal(context.Background(), c, report, "main"); refused {
		t.Fatalf("expected the comment to be found after the retries, got %+v", refusal)
	}
	if tracker.reads != 3 {
		t.Errorf("expected 3 reads of the comments, got %d", tracker.reads)
	}
	if len(report.Notes) != 2 {
		t.Errorf("expected a note for each retry, got %v", report.Notes)
	}
}

func TestAClosingCommentReadThatFailsEveryTryIsRefusedAfterTheRetries(t *testing.T) {
	landing, tracker := aStoryWithItsClosingComment()
	tracker.err = &TransientFault{Why: "dolt server unreachable", Err: errors.New("i/o timeout")}
	tracker.fails = 100
	n, c := closingReadNext(landing, tracker)
	refusal, refused := n.closingCommentRefusal(context.Background(), c, &NextReport{}, "main")
	if !refused || refusal.Reason != ReasonTrackerFailed {
		t.Fatalf("expected a refusal for %s, got %+v, %v", ReasonTrackerFailed, refusal, refused)
	}
	if tracker.reads != ReadRetries+1 {
		t.Errorf("expected %d reads, got %d", ReadRetries+1, tracker.reads)
	}
}

func TestAClosingCommentThatCannotBeReadIsNotTakenForOpenStepsWhenOneStepIsOpen(t *testing.T) {
	landing, tracker := aStoryWithItsClosingComment()
	tracker.err, tracker.fails = errors.New("i/o timeout"), 100
	n, c := closingReadNext(landing, tracker)
	step := FormulaStep{ID: "mw-mol-s", Title: ClosingCommentStepTitle + " for mw-t.1"}
	if refusal, ok := readRefusal(&closeReadError{ReasonTrackerFailed, "x", errors.New("y")}); !ok || refusal.Reason != ReasonTrackerFailed {
		t.Fatalf("expected readRefusal to name a tracker failure, got %+v, %v", refusal, ok)
	}
	if written, err := n.closingCommentWritten(context.Background(), c, &NextReport{}, step, "main"); written || err == nil {
		t.Errorf("expected an error and no 'written', got %v, %v", written, err)
	}
}

// twoCommitLanding says the branch holds the session's commit and, a minute after
// it, a second commit.
type twoCommitLanding struct {
	Landing
	first, second time.Time
}

func (l twoCommitLanding) Commits(context.Context, string, string, string) ([]Commit, error) {
	return []Commit{{Hash: "aaa", Message: "the work", Committed: l.first}, {Hash: "bbb", Message: "regenerate", Committed: l.second}}, nil
}

// commitDiffs is what each commit of a branch changed and the files as each
// revision held them.
type commitDiffs struct {
	BranchChanges
	files map[string][]string // by commit hash
	data  map[string]string   // by "<rev>:<path>"
}

func (d commitDiffs) ChangedFiles(context.Context, string, string, string) ([]string, error) {
	return nil, nil
}

func (d commitDiffs) CommitFiles(_ context.Context, _, hash string) ([]string, error) {
	return d.files[hash], nil
}

func (d commitDiffs) ReadFileAt(_ context.Context, _, rev, file string) ([]byte, bool, error) {
	text, found := d.data[rev+":"+file]
	return []byte(text), found, nil
}

type regeneratedRules struct{ entries []domain.RegeneratedFiles }

func (r regeneratedRules) EpicRequirements(context.Context, string) (domain.EpicRequirements, error) {
	return domain.EpicRequirements{RegeneratedFiles: r.entries}, nil
}

// aClosingCommentBetween is a story whose closing comment was written between its
// two commits, so that it stands only when the second does not count.
func aClosingCommentBetween(diffs commitDiffs) (Next, *closeOut) {
	at := time.Now()
	landing := twoCommitLanding{first: at, second: at.Add(2 * time.Minute)}
	tracker := &readFailTracker{comments: []Comment{{Text: aRealClosingComment, Created: at.Add(time.Minute)}}}
	n := Next{Landing: landing, Tracker: tracker, Changes: diffs,
		Rules:     regeneratedRules{[]domain.RegeneratedFiles{{Paths: []string{"docs/*.gen"}, Run: "make gen"}}},
		RetryWait: func(context.Context, time.Duration) error { return nil }}
	c := &closeOut{id: "mw-t.1", rigDir: "/rig", branch: "mw/mw-t.1", target: "main"}
	c.detail.Molecule.RootID = "mw-mol-1"
	c.path.Rig = "lampas"
	return n, c
}

func TestAClosingCommentOlderThanACommitOfOnlyGeneratedFilesStands(t *testing.T) {
	n, c := aClosingCommentBetween(commitDiffs{files: map[string][]string{"bbb": {"docs/a.gen", "docs/b.gen"}}})
	if refusal, refused := n.closingCommentRefusal(context.Background(), c, &NextReport{}, "main"); refused {
		t.Fatalf("expected a commit of regenerated files not to make the comment old, got %+v", refusal)
	}
}

func TestAClosingCommentOlderThanACommitOfOnlyATableOfContentsStands(t *testing.T) {
	before := "# T\n\n## A\n\n## B\n"
	after := domain.ApplyToc(before, 0)
	if after == before {
		t.Fatal("expected the table to change the doc")
	}
	n, c := aClosingCommentBetween(commitDiffs{
		files: map[string][]string{"bbb": {"docs/x.md"}},
		data:  map[string]string{"bbb^:docs/x.md": before, "bbb:docs/x.md": after},
	})
	if refusal, refused := n.closingCommentRefusal(context.Background(), c, &NextReport{}, "main"); refused {
		t.Fatalf("expected a commit of only a table of contents not to make the comment old, got %+v", refusal)
	}
}

func TestAClosingCommentOlderThanACommitOfAnyOtherFileIsStillRefused(t *testing.T) {
	before := "# T\n\n## A\n\n## B\n"
	changed := domain.ApplyToc(before, 0) + "\nA new paragraph.\n"
	for name, diffs := range map[string]commitDiffs{
		"another file alone":             {files: map[string][]string{"bbb": {"application/x.go"}}},
		"another file with a generated":  {files: map[string][]string{"bbb": {"docs/a.gen", "application/x.go"}}},
		"a doc whose text changed":       {files: map[string][]string{"bbb": {"docs/x.md"}}, data: map[string]string{"bbb^:docs/x.md": before, "bbb:docs/x.md": changed}},
		"a commit that changed no file":  {files: map[string][]string{}},
		"a doc that cannot be read":      {files: map[string][]string{"bbb": {"docs/x.md"}}},
		"a doc of a table and its prose": {files: map[string][]string{"bbb": {"docs/x.md", "docs/a.gen"}}, data: map[string]string{"bbb^:docs/x.md": before, "bbb:docs/x.md": changed}},
	} {
		n, c := aClosingCommentBetween(diffs)
		refusal, refused := n.closingCommentRefusal(context.Background(), c, &NextReport{}, "main")
		if !refused || refusal.Reason != ReasonNoClosingComment {
			t.Errorf("%s: expected %s, got %+v, %v", name, ReasonNoClosingComment, refusal, refused)
		}
		if refused && !strings.Contains(refusal.Why, "no closing comment") {
			t.Errorf("%s: unexpected why %q", name, refusal.Why)
		}
	}
}
