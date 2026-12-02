package application

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// tocStub is a branch that changes the files it lists and holds the documents
// it has, by path; a changed file with no document is one it deleted.
type tocStub struct {
	branchChangesStub
	docs    map[string]string
	readErr error
}

func (s tocStub) ReadBranchFile(_ context.Context, _, _, file string) ([]byte, bool, error) {
	if s.readErr != nil {
		return nil, false, s.readErr
	}
	text, ok := s.docs[file]
	return []byte(text), ok, nil
}

func tocRefusalOf(t *testing.T, changes BranchChanges) (Refusal, bool, *NextReport) {
	t.Helper()
	report := &NextReport{}
	c := &closeOut{id: "mw-t.1", rigDir: "/rig", branch: "mw/mw-t.1", target: "main"}
	refusal, refused := Next{Changes: changes}.tocRefusal(context.Background(), c, report, true)
	return refusal, refused, report
}

// sections is a document with n "## " headings and no table of contents.
func sections(n int) string {
	var b strings.Builder
	b.WriteString("# Title\n\n")
	for i := 1; i <= n; i++ {
		b.WriteString("## Part " + string(rune('A'+i-1)) + "\n\ntext\n\n")
	}
	return b.String()
}

const staleToc = "# Title\n\n<!-- toc -->\n\n- [Old](#old)\n\n<!-- /toc -->\n\n## New\n\ntext\n"

func TestABranchThatChangesDocsWithAStaleOrMissingTableOfContentsIsRefusedOnceNamingThemAll(t *testing.T) {
	stub := tocStub{
		branchChangesStub: branchChangesStub{"docs/a.md", "docs/b.md", "docs/c.md", "CHANGELOG.md", "docs/d.md", "src/x.go"},
		docs: map[string]string{
			"docs/a.md":    staleToc,
			"docs/b.md":    sections(6),
			"docs/c.md":    sections(3),
			"CHANGELOG.md": staleToc,
		},
	}
	refusal, refused, _ := tocRefusalOf(t, stub)
	if !refused || refusal.Reason != ReasonTOCStale {
		t.Fatalf("expected a refusal for %s, got %+v, %v", ReasonTOCStale, refusal, refused)
	}
	for _, want := range []string{"2 doc(s) with a stale or missing table of contents: docs/a.md, docs/b.md", "Run: mw toc fix docs/a.md docs/b.md, then commit."} {
		if !strings.Contains(refusal.Said, want) {
			t.Errorf("expected the refusal to say %q, got:\n%s", want, refusal.Said)
		}
	}
	for _, not := range []string{"docs/c.md", "CHANGELOG", "docs/d.md", "x.go"} {
		if strings.Contains(refusal.Said, not) {
			t.Errorf("expected the refusal not to name %q, got:\n%s", not, refusal.Said)
		}
	}
	if !strings.Contains(refusal.Why, "docs/a.md") {
		t.Errorf("expected the why to name the docs, got %q", refusal.Why)
	}
}

func TestABranchWhoseChangedDocsAreAllCurrentIsNotRefusedForATableOfContents(t *testing.T) {
	// A current table: what mw toc fix writes.
	current := "# Title\n\n<!-- toc -->\n\n- [Part A](#part-a)\n- [Part B](#part-b)\n- [Part C](#part-c)\n- [Part D](#part-d)\n\n<!-- /toc -->\n\n" +
		strings.TrimPrefix(sections(4), "# Title\n\n")
	stub := tocStub{
		branchChangesStub: branchChangesStub{"docs/a.md", "docs/c.md", "docs/d.md"},
		docs:              map[string]string{"docs/a.md": current, "docs/c.md": sections(3)},
	}
	if refusal, refused, _ := tocRefusalOf(t, stub); refused {
		t.Fatalf("expected no refusal, got %+v", refusal)
	}
}

func TestAChangedDocWithTheOptOutLineIsNeverRefusedForATableOfContents(t *testing.T) {
	stub := tocStub{
		branchChangesStub: branchChangesStub{"docs/a.md", "docs/b.md"},
		docs: map[string]string{
			"docs/a.md": "<!-- toc: none -->\n" + sections(9),
			"docs/b.md": strings.Replace(staleToc, "# Title\n", "# Title\n\n<!-- toc: none -->\n", 1),
		},
	}
	if refusal, refused, _ := tocRefusalOf(t, stub); refused {
		t.Fatalf("expected no refusal, got %+v", refusal)
	}
}

func TestATableOfContentsRefusalIsOnlyANetAndSaysNothingWhenTheBranchCannotBeRead(t *testing.T) {
	if _, refused, _ := tocRefusalOf(t, nil); refused {
		t.Errorf("expected no refusal with no Changes")
	}
	if _, refused, _ := tocRefusalOf(t, branchChangesStub{"docs/a.md"}); refused {
		t.Errorf("expected no refusal from a Changes that cannot read a file")
	}
	stub := tocStub{branchChangesStub: branchChangesStub{"docs/a.md"}, docs: map[string]string{"docs/a.md": staleToc}, readErr: errors.New("git is down")}
	refusal, refused, report := tocRefusalOf(t, stub)
	if refused {
		t.Errorf("expected no refusal when a file cannot be read, got %+v", refusal)
	}
	if len(report.Notes) == 0 {
		t.Errorf("expected a note that the file could not be read")
	}
}

// tocFixingStub is a tocStub whose worktree can be mended and committed: it
// keeps what CommitToc was asked, rewrites each file it is given to a current
// table, or fails with err.
type tocFixingStub struct {
	*tocStub
	err      error
	dir      string
	files    []string
	messages []string
}

func (s *tocFixingStub) CommitToc(_ context.Context, worktree string, files []string, message string) error {
	if s.err != nil {
		return s.err
	}
	s.dir, s.files = worktree, files
	s.messages = append(s.messages, message)
	for _, file := range files {
		s.docs[file] = "# Title\n\n<!-- toc -->\n\n- [New](#new)\n\n<!-- /toc -->\n\n## New\n\ntext\n"
	}
	return nil
}

func aTOCFixingBranch(changed ...string) *tocFixingStub {
	docs := map[string]string{}
	for _, file := range changed {
		docs[file] = staleToc
	}
	return &tocFixingStub{tocStub: &tocStub{branchChangesStub: branchChangesStub(changed), docs: docs}}
}

func tocFixOf(t *testing.T, changes BranchChanges, all bool) (Refusal, bool, *NextReport) {
	t.Helper()
	report := &NextReport{}
	c := &closeOut{id: "mw-t.1", rigDir: "/rig", worktree: "/rig/wt", branch: "mw/mw-t.1", target: "main"}
	refusal, refused := Next{Changes: changes}.tocRefusal(context.Background(), c, report, all)
	return refusal, refused, report
}

func TestATOCThatOnlyNeedsMwTocFixIsFixedAndCommittedByMwAndTheCloseOutGoesOn(t *testing.T) {
	stub := aTOCFixingBranch("docs/a.md", "docs/b.md", "src/x.go")
	refusal, refused, report := tocFixOf(t, stub, false)
	if refused {
		t.Fatalf("expected no refusal after the fix, got %+v", refusal)
	}
	if stub.dir != "/rig/wt" || strings.Join(stub.files, " ") != "docs/a.md docs/b.md" {
		t.Errorf("expected the two stale docs fixed in the worktree, got %q %v", stub.dir, stub.files)
	}
	if want := "docs/a.md, docs/b.md: table of contents (mw toc fix, mw-t.1)"; len(stub.messages) != 1 || stub.messages[0] != want {
		t.Errorf("expected one commit with the message %q, got %q", want, stub.messages)
	}
	if want := "fixed the table of contents of docs/a.md, docs/b.md and committed it"; len(report.Notes) != 1 || report.Notes[0] != want {
		t.Errorf("expected the note %q, got %q", want, report.Notes)
	}
}

func TestATOCIsNotFixedByACheckWhichWritesNothingAndIsRefusedAsToday(t *testing.T) {
	stub := aTOCFixingBranch("docs/a.md")
	refusal, refused, report := tocFixOf(t, stub, true)
	if !refused || refusal.Reason != ReasonTOCStale || !strings.Contains(refusal.Said, "Run: mw toc fix docs/a.md, then commit.") {
		t.Fatalf("expected the toc-stale refusal, got %+v, %v", refusal, refused)
	}
	if len(stub.messages) != 0 || len(report.Notes) != 0 {
		t.Errorf("expected nothing written, got %q and notes %q", stub.messages, report.Notes)
	}
}

func TestATOCThatMwTocFixCannotWriteIsRefusedAsToday(t *testing.T) {
	stub := aTOCFixingBranch("docs/a.md")
	stub.err = errors.New("exit status 1")
	refusal, refused, _ := tocFixOf(t, stub, false)
	if !refused || refusal.Reason != ReasonTOCStale {
		t.Fatalf("expected the toc-stale refusal, got %+v, %v", refusal, refused)
	}
	for _, want := range []string{"1 doc(s) with a stale or missing table of contents: docs/a.md", "Run: mw toc fix docs/a.md, then commit.", "Nothing was merged"} {
		if !strings.Contains(refusal.Said, want) {
			t.Errorf("expected the refusal to say %q, got:\n%s", want, refusal.Said)
		}
	}
}

func TestATOCFixThatLeavesTheDocStaleIsRefused(t *testing.T) {
	stub := aTOCFixingBranch("docs/a.md")
	stub.tocStub = &tocStub{branchChangesStub: branchChangesStub{"docs/a.md"}, docs: map[string]string{"docs/a.md": staleToc}}
	frozen := &frozenTOC{tocFixingStub: stub}
	if refusal, refused, _ := tocFixOf(t, frozen, false); !refused || refusal.Reason != ReasonTOCStale {
		t.Fatalf("expected the toc-stale refusal when the doc is still stale, got %+v, %v", refusal, refused)
	}
}

// frozenTOC commits without mending anything.
type frozenTOC struct{ *tocFixingStub }

func (f *frozenTOC) CommitToc(context.Context, string, []string, string) error { return nil }

func TestACommitOfMwsOwnTOCFixIsNotTheNewestCommitForTheClosingComment(t *testing.T) {
	at := time.Now()
	tocFix := tocFixMessage([]string{"docs/a.md"}, "mw-t.1")
	landing := &commitsLanding{commits: []Commit{
		{Message: "Build it", Committed: at},
		{Message: tocFix, Committed: at.Add(2 * time.Minute)},
	}}
	tracker := &readFailTracker{comments: []Comment{{Text: aRealClosingComment, Created: at.Add(time.Minute)}}}
	n := Next{Landing: landing, Tracker: tracker}
	c := &closeOut{id: "mw-t.1", rigDir: "/rig", branch: "mw/mw-t.1", target: "main"}
	c.detail.Molecule.RootID = "mw-mol-1"
	if refusal, refused := n.closingCommentRefusal(context.Background(), c, &NextReport{}, "main"); refused {
		t.Fatalf("expected the comment written before mw's TOC commit to stand, got %+v", refusal)
	}

	// A commit of the Builder's own after the comment is still the newest.
	landing.commits = append(landing.commits, Commit{Message: "One more thing", Committed: at.Add(3 * time.Minute)})
	refusal, refused := n.closingCommentRefusal(context.Background(), c, &NextReport{}, "main")
	if !refused || refusal.Reason != ReasonNoClosingComment {
		t.Fatalf("expected %s for a Builder commit after the comment, got %+v, %v", ReasonNoClosingComment, refusal, refused)
	}

	// A commit that only looks like it, for another story, is a Builder's too.
	landing.commits = []Commit{{Message: "Build it", Committed: at}, {Message: tocFixMessage([]string{"docs/a.md"}, "mw-other.2"), Committed: at.Add(2 * time.Minute)}}
	if _, refused := n.closingCommentRefusal(context.Background(), c, &NextReport{}, "main"); !refused {
		t.Errorf("expected another story's TOC commit to count as the newest commit")
	}
}

// commitsLanding says the branch holds commits.
type commitsLanding struct {
	Landing
	commits []Commit
}

func (l *commitsLanding) Commits(context.Context, string, string, string) ([]Commit, error) {
	return l.commits, nil
}
