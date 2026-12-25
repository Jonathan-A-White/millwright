package application_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/domain/events"
)

const applyInboxKey = "apply-inbox-pubkey-hex"

// applyFixture is the Mayor's inbox over fakes: an epic with two held
// stories, an open one, a claimed one, and the Governor's key trusted.
type applyFixture struct {
	tracker *apptest.FakeTracker
	backend *apptest.FakePostern
	cipher  *apptest.FakeCipher
	mailbox *apptest.FakeMailbox
	out     bytes.Buffer
}

func newApplyFixture(t *testing.T) *applyFixture {
	t.Helper()
	tracker := apptest.NewFakeTracker()
	tracker.AddEpic("mw-e", domain.Path{})
	for _, id := range []string{"mw-e.1", "mw-e.2", "mw-e.3", "mw-e.4"} {
		tracker.AddStory("mw-e", domain.Story{ID: id, Title: "Story " + id})
	}
	mustDo(t, tracker.SetStatus("mw-e.1", apptest.StatusDeferred))
	mustDo(t, tracker.SetStatus("mw-e.2", apptest.StatusDeferred))
	mustDo(t, tracker.ClaimAs("mw-e.4", "mw@laptop", viewNow))
	cipher := apptest.NewFakeCipher()
	cipher.From = releaseTapGovernorKey
	return &applyFixture{tracker: tracker, backend: apptest.NewFakePostern(), cipher: cipher, mailbox: apptest.NewFakeMailbox()}
}

// message adds a record from `from`, verified as genuinely theirs, whose
// plaintext is text.
func (f *applyFixture) message(t *testing.T, from, txid, text string) {
	t.Helper()
	f.cipher.From = from
	ct, err := f.cipher.Encrypt(applyInboxKey, text)
	mustDo(t, err)
	f.backend.AddRecord(application.PosternRecord{Txid: txid, Class: "message", From: from, To: applyInboxKey, Signer: from, Ciphertext: ct})
	f.cipher.From = releaseTapGovernorKey
}

func (f *applyFixture) action(t *testing.T, txid string, action map[string]any) {
	t.Helper()
	raw, err := json.Marshal(action)
	mustDo(t, err)
	f.message(t, releaseTapGovernorKey, txid, string(raw))
}

func (f *applyFixture) inbox() application.PosternInbox {
	return application.PosternInbox{
		Postern: f.backend, Cipher: f.cipher, Keys: stubPosternKeys{pubKey: applyInboxKey},
		Memory: f.tracker, Tracker: f.tracker, Mailbox: f.mailbox, Host: "desktop",
		GovernorKey: releaseTapGovernorKey, Out: &f.out,
	}
}

func (f *applyFixture) apply(t *testing.T) {
	t.Helper()
	if _, err := f.inbox().Apply(context.Background()); err != nil {
		t.Fatalf("applying: %v", err)
	}
}

func (f *applyFixture) status(t *testing.T, id string) string {
	t.Helper()
	d, err := f.tracker.ShowStory(context.Background(), id)
	mustDo(t, err)
	return d.Status
}

func (f *applyFixture) subjects(t *testing.T) []string {
	t.Helper()
	mail, err := f.mailbox.Inbox(context.Background(), application.MayorMailbox)
	mustDo(t, err)
	var out []string
	for _, m := range mail {
		out = append(out, m.Subject)
	}
	return out
}

// The Governor's release tap on a held story releases it at once, writes
// what was done on the bead, mails the Mayor, and marks the txid applied —
// without moving the inbox's cursor or printing what the message said.
func TestApplyReleasesAHeldStoryOnTheGovernorsTap(t *testing.T) {
	f := newApplyFixture(t)
	f.action(t, "tx-rel", map[string]any{"action": "release", "bead": "mw-e.1"})

	f.apply(t)

	if got := f.status(t, "mw-e.1"); got != apptest.StatusOpen {
		t.Fatalf("expected mw-e.1 released, got %s", got)
	}
	if got := f.tracker.Comments("mw-e.1"); len(got) != 1 || got[0] != "RELEASED by the Governor via postern, txid tx-rel" {
		t.Fatalf("expected the RELEASED comment, got %v", got)
	}
	if got := f.subjects(t); len(got) != 1 || got[0] != "Released: mw-e.1" {
		t.Fatalf("expected one mail to the Mayor, got %v", got)
	}
	if note, _ := f.tracker.Note(context.Background(), application.PosternAppliedKey("tx-rel")); note != "applied release mw-e.1 txid tx-rel" {
		t.Fatalf("expected the txid marked applied, got %q", note)
	}
	if cursor, _ := f.tracker.Note(context.Background(), application.PosternCursorKey); cursor != "" {
		t.Fatalf("expected the cursor left where it was, got %q", cursor)
	}
	if strings.Contains(f.out.String(), `"action"`) {
		t.Fatalf("expected no message text printed, got %q", f.out.String())
	}
}

// A release of an epic releases every held story of it, as mw release does.
func TestApplyReleasesAnEpicsHeldStories(t *testing.T) {
	f := newApplyFixture(t)
	f.action(t, "tx-epic", map[string]any{"action": "release", "bead": "mw-e"})

	f.apply(t)

	for _, id := range []string{"mw-e.1", "mw-e.2"} {
		if got := f.status(t, id); got != apptest.StatusOpen {
			t.Fatalf("expected %s released, got %s", id, got)
		}
	}
	comments, _ := f.tracker.StoryComments(context.Background(), "mw-e")
	if len(comments) != 1 || !strings.HasPrefix(comments[0].Text, "RELEASED by the Governor via postern, txid tx-epic") {
		t.Fatalf("expected the RELEASED comment on the epic, got %+v", comments)
	}
}

// Hold holds an open, unclaimed story; one already claimed is refused, the
// Mayor told why, and the txid marked so it is never tried again.
func TestApplyHoldsAnOpenUnclaimedStoryAndRefusesAClaimedOne(t *testing.T) {
	f := newApplyFixture(t)
	f.action(t, "tx-hold", map[string]any{"action": "hold", "bead": "mw-e.3"})
	f.action(t, "tx-claimed", map[string]any{"action": "hold", "bead": "mw-e.4"})

	f.apply(t)

	if got := f.status(t, "mw-e.3"); got != apptest.StatusDeferred {
		t.Fatalf("expected mw-e.3 held, got %s", got)
	}
	if got := f.tracker.Comments("mw-e.3"); len(got) != 1 || got[0] != "HELD: by the Governor via postern, txid tx-hold" {
		t.Fatalf("expected the HELD comment, got %v", got)
	}
	if got := f.status(t, "mw-e.4"); got != apptest.StatusInProgress {
		t.Fatalf("expected the claimed mw-e.4 left in progress, got %s", got)
	}
	if got := f.tracker.Comments("mw-e.4"); len(got) != 0 {
		t.Fatalf("expected no comment on a refused hold, got %v", got)
	}
	subjects := f.subjects(t)
	if len(subjects) != 2 || subjects[0] != "Held: mw-e.3" || subjects[1] != "Not applied: hold mw-e.4" {
		t.Fatalf("expected a Held mail and a Not applied mail, got %v", subjects)
	}
	if note, _ := f.tracker.Note(context.Background(), application.PosternAppliedKey("tx-claimed")); !strings.HasPrefix(note, "refused hold mw-e.4 txid tx-claimed: ") {
		t.Fatalf("expected the refusal noted, got %q", note)
	}
}

func TestApplySetsAPriorityAndRefusesOneOutOfRange(t *testing.T) {
	f := newApplyFixture(t)
	f.action(t, "tx-p0", map[string]any{"action": "priority", "bead": "mw-e.3", "priority": 0})
	f.action(t, "tx-p9", map[string]any{"action": "priority", "bead": "mw-e.3", "priority": 9})
	f.action(t, "tx-none", map[string]any{"action": "priority", "bead": "mw-e.3"})

	f.apply(t)

	d, err := f.tracker.ShowStory(context.Background(), "mw-e.3")
	mustDo(t, err)
	if d.Priority != 0 {
		t.Fatalf("expected priority 0, got %d", d.Priority)
	}
	if got := f.tracker.Comments("mw-e.3"); len(got) != 1 || got[0] != "PRIORITY 0 set by the Governor via postern, txid tx-p0" {
		t.Fatalf("expected one PRIORITY comment, got %v", got)
	}
	if got := f.subjects(t); len(got) != 3 || got[1] != "Not applied: priority mw-e.3" || got[2] != "Not applied: priority mw-e.3" {
		t.Fatalf("expected the two bad priorities refused, got %v", got)
	}
}

func TestApplyCommentsVerifiedExactlyAsTheProtocolSays(t *testing.T) {
	f := newApplyFixture(t)
	mustDo(t, f.tracker.SetStatus("mw-e.3", apptest.StatusClosed))
	f.action(t, "direct:v1", map[string]any{"action": "verified", "bead": "mw-e.3"})

	f.apply(t)

	if got := f.tracker.Comments("mw-e.3"); len(got) != 1 || got[0] != "VERIFIED by the Governor via postern (direct:v1)" {
		t.Fatalf("expected the VERIFIED comment, got %v", got)
	}
}

// A second Verified tap on a bead already carrying a VERIFIED comment is
// refused, two taps being two transactions: nothing is written, and the
// Mayor is told it was not applied.
func TestApplyRefusesASecondVerified(t *testing.T) {
	f := newApplyFixture(t)
	f.action(t, "tx-first", map[string]any{"action": "verified", "bead": "mw-e.3"})
	f.action(t, "tx-second", map[string]any{"action": "verified", "bead": "mw-e.3"})

	f.apply(t)

	if got := f.tracker.Comments("mw-e.3"); len(got) != 1 || got[0] != "VERIFIED by the Governor via postern (tx-first)" {
		t.Fatalf("expected only the first VERIFIED comment, got %v", got)
	}
	got := f.subjects(t)
	if len(got) != 2 || got[0] != "Verified: mw-e.3" || got[1] != "Not applied: verified mw-e.3" {
		t.Fatalf("expected a Verified mail then a Not applied mail, got %v", got)
	}
	if note, _ := f.tracker.Note(context.Background(), application.PosternAppliedKey("tx-second")); !strings.Contains(note, "it is already verified") {
		t.Fatalf("expected the second txid marked refused because it is already verified, got %q", note)
	}
}

// Each message is applied at most once, however many passes see it.
func TestApplyAppliesEachTxidOnce(t *testing.T) {
	f := newApplyFixture(t)
	f.action(t, "tx-once", map[string]any{"action": "verified", "bead": "mw-e.3"})

	f.apply(t)
	f.apply(t)

	if got := f.tracker.Comments("mw-e.3"); len(got) != 1 {
		t.Fatalf("expected one comment after two passes, got %v", got)
	}
	if got := f.subjects(t); len(got) != 1 {
		t.Fatalf("expected one mail after two passes, got %v", got)
	}
}

// Only the Governor's verified word is applied; anything else, and an
// action the host does not know, is left for the Mayor to read.
func TestApplyLeavesAnythingButTheGovernorsKnownActionsAlone(t *testing.T) {
	f := newApplyFixture(t)
	raw, _ := json.Marshal(map[string]any{"action": "release", "bead": "mw-e.1"})
	f.message(t, "someone-else-pubkey-hex", "tx-other", string(raw))
	f.action(t, "tx-dance", map[string]any{"action": "dance", "bead": "mw-e.1"})

	f.apply(t)

	if got := f.status(t, "mw-e.1"); got != apptest.StatusDeferred {
		t.Fatalf("expected mw-e.1 still held, got %s", got)
	}
	for _, txid := range []string{"tx-other", "tx-dance"} {
		if note, _ := f.tracker.Note(context.Background(), application.PosternAppliedKey(txid)); note != "" {
			t.Fatalf("expected %s left unapplied, got %q", txid, note)
		}
	}
	f.out.Reset()
	if _, err := f.inbox().Run(context.Background()); err != nil {
		t.Fatalf("reading: %v", err)
	}
	if !strings.Contains(f.out.String(), `"action":"dance"`) {
		t.Fatalf("expected the unknown action printed as text for the Mayor, got %q", f.out.String())
	}
}

// Apply records a reply and a bead-thread comment too, mailing the Mayor.
func TestApplyRecordsARepliesAndThreadComments(t *testing.T) {
	f := newApplyFixture(t)
	reply, _ := json.Marshal(application.PosternReply{Bead: "mw-e.3", Answer: "B"})
	f.message(t, releaseTapGovernorKey, "tx-answer", string(reply))
	threaded, _ := json.Marshal(application.PosternThreadedMessage{Thread: application.PosternThread{Bead: "mw-e.2"}, Text: "looks good"})
	f.message(t, releaseTapGovernorKey, "tx-comment", string(threaded))

	f.apply(t)

	if got := f.tracker.Comments("mw-e.3"); len(got) != 1 || !strings.HasPrefix(got[0], "ANSWER ") {
		t.Fatalf("expected the ANSWER on mw-e.3, got %v", got)
	}
	if got := f.tracker.Comments("mw-e.2"); len(got) != 1 || !strings.HasSuffix(got[0], ": looks good") {
		t.Fatalf("expected the Governor's comment on mw-e.2, got %v", got)
	}
	subjects := f.subjects(t)
	if len(subjects) != 2 || subjects[0] != "Answer: mw-e.3: B" || !strings.HasPrefix(subjects[1], "Governor on mw-e.2") {
		t.Fatalf("expected an answer mail and a comment mail, got %v", subjects)
	}
}

// An answer record that carries re — the question card's txid — writes an
// ANSWER comment that names the card by its short txid, and the mail to the
// Mayor carries the same words (mw-1cfk7g.2).
func TestApplyNamesTheCardAnAnswerAnswers(t *testing.T) {
	f := newApplyFixture(t)
	reply, _ := json.Marshal(application.PosternReply{Bead: "mw-e.3", Answer: "B", Re: "direct:" + reTxid})
	f.message(t, releaseTapGovernorKey, "tx-answer", string(reply))

	f.apply(t)

	got := f.tracker.Comments("mw-e.3")
	if len(got) != 1 || !strings.HasSuffix(got[0], ", answers card direct:"+reTxid[:12]+", txid tx-answer: B") {
		t.Fatalf("expected the ANSWER to name the card's short txid, got %v", got)
	}
	mail, err := f.mailbox.Inbox(context.Background(), application.MayorMailbox)
	mustDo(t, err)
	if len(mail) != 1 || mail[0].Body != got[0] {
		t.Fatalf("expected the Mayor's mail to carry the comment, got %+v", mail)
	}
}

// An answer record without re writes the ANSWER comment exactly as before.
func TestApplyAnAnswerWithoutReIsCommentedAsBefore(t *testing.T) {
	f := newApplyFixture(t)
	reply, _ := json.Marshal(application.PosternReply{Bead: "mw-e.3", Answer: "B"})
	f.message(t, releaseTapGovernorKey, "tx-answer", string(reply))

	f.apply(t)

	got := f.tracker.Comments("mw-e.3")
	if len(got) != 1 || !strings.HasSuffix(got[0], ", txid tx-answer: B") || strings.Contains(got[0], "answers card") {
		t.Fatalf("expected today's ANSWER comment, got %v", got)
	}
}

// mw postern inbox prints the re of an answer it could not record (a bead the
// tracker does not know), as it does a message's.
func TestInboxPrintsTheReOfAnAnswerItCannotRecord(t *testing.T) {
	out := reInbox(t, `{"bead":"mw-nowhere.1","answer":"B","re":"direct:`+reTxid+`"}`)
	if first := strings.SplitN(out, "\n", 2)[0]; !strings.Contains(first, "re direct:"+reTxid) {
		t.Fatalf("expected re on the answer's own line, got:\n%s", out)
	}
}

// The Mayor's own read shows a message the pass already applied as one line,
// never its text, and never applies it again; it moves the cursor.
func TestInboxShowsAnAppliedMessageAsOneLineAndNeverAppliesItTwice(t *testing.T) {
	f := newApplyFixture(t)
	f.action(t, "tx-rel", map[string]any{"action": "release", "bead": "mw-e.1"})
	f.apply(t)
	f.out.Reset()

	if _, err := f.inbox().Run(context.Background()); err != nil {
		t.Fatalf("reading: %v", err)
	}
	if got := strings.TrimSpace(f.out.String()); got != "nothing new: every message here was already applied earlier\nalready applied earlier: applied release mw-e.1 txid tx-rel" {
		t.Fatalf("expected one line for the applied message, got %q", got)
	}
	if got := f.tracker.Comments("mw-e.1"); len(got) != 1 {
		t.Fatalf("expected the release written once, got %v", got)
	}
	if cursor, _ := f.tracker.Note(context.Background(), application.PosternCursorKey); cursor == "" {
		t.Fatal("expected the Mayor's read to move the cursor")
	}
}

// A comment of the Governor's the pass already applied is shown by the Mayor's
// read as the line and his whole text, every line of it: the line alone hid
// his answer (mw-gq6.675). An action stays its one line.
func TestInboxShowsAnAppliedGovernorCommentWithItsWholeText(t *testing.T) {
	f := newApplyFixture(t)
	text := "Q1 = B, Fable xhigh.\nQ2 = A.\nThis needs tlc across the board."
	threaded, _ := json.Marshal(application.PosternThreadedMessage{Thread: application.PosternThread{Bead: "mw-e.2"}, Text: text})
	f.message(t, releaseTapGovernorKey, "tx-words", string(threaded))
	f.apply(t)
	f.out.Reset()

	if _, err := f.inbox().Run(context.Background()); err != nil {
		t.Fatalf("reading: %v", err)
	}
	want := "nothing new: every message here was already applied earlier\nalready applied earlier: applied comment mw-e.2 txid tx-words\n" + text + "\n"
	if got := f.out.String(); got != want {
		t.Fatalf("expected the line and his three lines whole, got %q", got)
	}
}

// An answer the pass applied is printed by the Mayor's next read once, marked
// as old so it cannot be taken for the newest answer; the read after it does
// not meet it at all (mw-gq6.148).
func TestInboxPrintsAnAppliedAnswerOnceMarkedAsOld(t *testing.T) {
	f := newApplyFixture(t)
	reply, _ := json.Marshal(application.PosternReply{Bead: "mw-e.3", Answer: "B"})
	f.message(t, releaseTapGovernorKey, "tx-answer", string(reply))
	f.apply(t)
	f.out.Reset()

	if _, err := f.inbox().Run(context.Background()); err != nil {
		t.Fatalf("first read: %v", err)
	}
	if got := strings.TrimSpace(f.out.String()); got != "nothing new: every message here was already applied earlier\nalready applied earlier: applied answer mw-e.3 txid tx-answer" {
		t.Fatalf("expected the applied answer marked as old, once, got %q", got)
	}
	f.out.Reset()

	if _, err := f.inbox().Run(context.Background()); err != nil {
		t.Fatalf("second read: %v", err)
	}
	if got := f.out.String(); got != "" {
		t.Fatalf("expected the second read to print nothing, got %q", got)
	}
}

// A read that fails after it printed an applied answer does not print the
// answer again in the read that follows: the cursor moved past it before the
// message that failed was tried.
func TestInboxThatFailsMidwayDoesNotPrintAnAppliedAnswerAgain(t *testing.T) {
	f := newApplyFixture(t)
	reply, _ := json.Marshal(application.PosternReply{Bead: "mw-e.3", Answer: "B"})
	f.message(t, releaseTapGovernorKey, "tx-answer", string(reply))
	f.apply(t)
	f.out.Reset()
	threaded, _ := json.Marshal(application.PosternThreadedMessage{Thread: application.PosternThread{Bead: "mw-e.2"}, Text: "looks good"})
	f.message(t, releaseTapGovernorKey, "tx-comment", string(threaded))
	f.mailbox.Err = errors.New("the mail store is locked")

	if _, err := f.inbox().Run(context.Background()); err == nil {
		t.Fatal("expected the first read to fail on the comment's mail")
	}
	if got := f.out.String(); !strings.Contains(got, "already applied earlier: applied answer mw-e.3 txid tx-answer") {
		t.Fatalf("expected the first read to print the answer marked as old, got %q", got)
	}
	f.out.Reset()
	f.mailbox.Err = nil

	if _, err := f.inbox().Run(context.Background()); err != nil {
		t.Fatalf("second read: %v", err)
	}
	if got := f.out.String(); strings.Contains(got, "tx-answer") {
		t.Fatalf("expected the second read not to print the answer again, got %q", got)
	}
}

// With no pass run before it, the Mayor's read applies the action itself —
// once — and says so in one line.
func TestInboxAppliesAnActionThePassHasNotAndSaysSo(t *testing.T) {
	f := newApplyFixture(t)
	f.action(t, "tx-hold", map[string]any{"action": "hold", "bead": "mw-e.3"})

	if _, err := f.inbox().Run(context.Background()); err != nil {
		t.Fatalf("reading: %v", err)
	}
	if got := f.status(t, "mw-e.3"); got != apptest.StatusDeferred {
		t.Fatalf("expected mw-e.3 held, got %s", got)
	}
	if got := strings.TrimSpace(f.out.String()); got != "applied hold mw-e.3 txid tx-hold" {
		t.Fatalf("expected the applied line, got %q", got)
	}
	f.apply(t)
	if got := f.tracker.Comments("mw-e.3"); len(got) != 1 {
		t.Fatalf("expected the hold written once, got %v", got)
	}
}

// BRC-78 carries no replay protection (postern's docs/protocol.md section
// 1): an action is applied as the Governor only when the backend vouched for
// who delivered or signed it. One whose signer is unchecked is left for the
// Mayor to read.
func TestApplyLeavesAnActionWhoseSignerIsUncheckedForTheMayor(t *testing.T) {
	f := newApplyFixture(t)
	raw, _ := json.Marshal(map[string]any{"action": "release", "bead": "mw-e.1"})
	ct, err := f.cipher.Encrypt(applyInboxKey, string(raw))
	mustDo(t, err)
	f.backend.AddRecord(application.PosternRecord{Txid: "tx-unchecked", Class: "message", From: releaseTapGovernorKey, To: applyInboxKey, Ciphertext: ct})

	f.apply(t)

	if got := f.status(t, "mw-e.1"); got != apptest.StatusDeferred {
		t.Fatalf("expected mw-e.1 still held, got %s", got)
	}
	f.out.Reset()
	if _, err := f.inbox().Run(context.Background()); err != nil {
		t.Fatalf("reading: %v", err)
	}
	if got := f.status(t, "mw-e.1"); got != apptest.StatusDeferred || !strings.Contains(f.out.String(), `"action":"release"`) {
		t.Fatalf("expected the action left as text, unapplied, got status %s and %q", got, f.out.String())
	}
}

// A VERIFIED in the middle of a comment (a Builder's "VERIFIED by running")
// is no mark: the tap writes its comment. One beginning with VERIFIED, after
// white space, refuses it (mw-gq6.152).
func TestApplyVerifiedIsRefusedOnlyWhenACommentBeginsWithVERIFIED(t *testing.T) {
	ctx := context.Background()
	f := newApplyFixture(t)
	mustDo(t, f.tracker.CommentOnStory(ctx, "mw-e.3", "Done. VERIFIED by running: make test"))
	mustDo(t, f.tracker.CommentOnStory(ctx, "mw-e.4", " \nVERIFIED by the Mayor's check"))
	f.action(t, "tx-mid", map[string]any{"action": "verified", "bead": "mw-e.3"})
	f.action(t, "tx-begins", map[string]any{"action": "verified", "bead": "mw-e.4"})

	f.apply(t)

	if got := f.tracker.Comments("mw-e.3"); len(got) != 2 || got[1] != "VERIFIED by the Governor via postern (tx-mid)" {
		t.Fatalf("expected the tap's comment after the mid-text VERIFIED, got %v", got)
	}
	if got := f.tracker.Comments("mw-e.4"); len(got) != 1 {
		t.Fatalf("expected no comment written beside one beginning VERIFIED, got %v", got)
	}
	if note, _ := f.tracker.Note(ctx, application.PosternAppliedKey("tx-begins")); !strings.Contains(note, "it is already verified") {
		t.Fatalf("expected the refusal to say it is already verified, got %q", note)
	}
}

// An answer whose option text is far longer than bd's title limit is mailed
// under a clipped subject, the whole answer standing in the body (mw-gq6.188).
func TestApplyClipsALongAnswersMailSubjectAndKeepsItWholeInTheBody(t *testing.T) {
	f := newApplyFixture(t)
	long := strings.Repeat("word ", 153) + "end"
	if len(long) != 768 {
		t.Fatalf("fixture: expected a long answer of 768 characters, got %d", len(long))
	}
	reply, _ := json.Marshal(application.PosternReply{Bead: "mw-e.3", Answer: long})
	f.message(t, releaseTapGovernorKey, "tx-long", string(reply))

	f.apply(t)

	mail, err := f.mailbox.Inbox(context.Background(), application.MayorMailbox)
	mustDo(t, err)
	if len(mail) != 1 {
		t.Fatalf("expected one mail, got %d", len(mail))
	}
	if n := len([]rune(mail[0].Subject)); n >= 500 {
		t.Fatalf("expected a subject under 500 characters, got %d", n)
	}
	if !strings.HasPrefix(mail[0].Subject, "Answer: mw-e.3: word word") || !strings.HasSuffix(mail[0].Subject, "…") {
		t.Fatalf("expected the subject clipped and marked, got %q", mail[0].Subject)
	}
	if !strings.Contains(mail[0].Body, long) {
		t.Fatalf("expected the whole answer in the body, got %q", mail[0].Body)
	}
}

// When the answer's mail cannot be sent, the ANSWER comment stands, the txid
// is marked applied so no later pass retries it, the error is printed and the
// pass succeeds (mw-gq6.188).
func TestApplyMarksAnAnswerAppliedEvenWhenItsMailFails(t *testing.T) {
	f := newApplyFixture(t)
	reply, _ := json.Marshal(application.PosternReply{Bead: "mw-e.3", Answer: "B"})
	f.message(t, releaseTapGovernorKey, "tx-answer", string(reply))
	f.mailbox.Err = errors.New("title must be 500 characters or less")

	f.out.Reset()
	if _, err := f.inbox().Apply(context.Background()); err != nil {
		t.Fatalf("expected the pass to succeed though the mail failed, got %v", err)
	}

	if got := f.tracker.Comments("mw-e.3"); len(got) != 1 || !strings.HasPrefix(got[0], "ANSWER ") {
		t.Fatalf("expected the ANSWER on mw-e.3, got %v", got)
	}
	if note, _ := f.tracker.Note(context.Background(), application.PosternAppliedKey("tx-answer")); note == "" {
		t.Fatal("expected tx-answer marked applied")
	}
	if got := f.out.String(); !strings.Contains(got, "title must be 500 characters or less") {
		t.Fatalf("expected the mail error printed, got %q", got)
	}

	f.mailbox.Err = nil
	f.out.Reset()
	if _, err := f.inbox().Apply(context.Background()); err != nil {
		t.Fatalf("second pass: %v", err)
	}
	if got := f.tracker.Comments("mw-e.3"); len(got) != 1 {
		t.Fatalf("expected the answer recorded once, got %v", got)
	}
}

// digestTapFixture is an applyFixture holding a weekly digest bead mw-d.1
// that lists the open demos mw-e.5 and mw-e.6, its question open and offering
// both of the digest card's options.
func digestTapFixture(t *testing.T, offered ...string) *applyFixture {
	t.Helper()
	f := newApplyFixture(t)
	ctx := context.Background()
	f.tracker.AddEpic("mw-d", domain.Path{})
	for _, id := range []string{"mw-e.5", "mw-e.6"} {
		f.tracker.AddStory("mw-e", domain.Story{ID: id, Title: "Demo: " + id})
		mustDo(t, f.tracker.SetLabels(id, application.LabelDemo, application.LabelDigest))
	}
	f.tracker.AddStory("mw-d", domain.Story{ID: "mw-d.1", Title: "Weekly digest 2026-10-19: 2 factory demos"})
	mustDo(t, f.tracker.SetDescription("mw-d.1", "- mw-e.5: Demo: mw-e.5\n  VERIFIED by the Mayor: one\n- mw-e.6: Demo: mw-e.6\n  VERIFIED by the Mayor: two\n"))
	if len(offered) == 0 {
		offered = []string{application.DigestLooksGoodOption(2), application.DigestHoldOption}
	}
	question, _ := json.Marshal(map[string]any{"txid": "tx-digest", "options": offered})
	mustDo(t, f.tracker.SetNote(ctx, application.PosternQuestionKey("mw-d.1"), string(question)))
	return f
}

func (f *applyFixture) assertOpen(t *testing.T, ids ...string) {
	t.Helper()
	for _, id := range ids {
		if reason := f.tracker.CloseReason(id); reason != "" {
			t.Fatalf("expected %s left open, it was closed: %s", id, reason)
		}
	}
}

// 'A: Looks good on all 2' on the weekly digest comments on each listed demo
// with his answer and txid, closes it, then closes the digest bead.
func TestDigestLooksGoodTapClosesEachListedDemoThenTheDigest(t *testing.T) {
	f := digestTapFixture(t)
	f.answer(t, "tx-tap", "mw-d.1", application.DigestLooksGoodOption(2))

	f.apply(t)

	for _, id := range []string{"mw-e.5", "mw-e.6"} {
		comments := f.tracker.Comments(id)
		if len(comments) != 1 {
			t.Fatalf("expected one comment on %s, got %v", id, comments)
		}
		for _, want := range []string{
			"The Governor by postern", "on the weekly digest mw-d.1", `"A: Looks good on all 2"`, "(txid tx-tap)",
			"Demo accepted on the Governor's Looks good via the weekly digest.",
		} {
			if !strings.Contains(comments[0], want) {
				t.Fatalf("the comment on %s lacks %q: %s", id, want, comments[0])
			}
		}
		if reason := f.tracker.CloseReason(id); reason == "" {
			t.Fatalf("expected %s closed", id)
		}
	}
	if reason := f.tracker.CloseReason("mw-d.1"); reason == "" || !strings.Contains(reason, "tx-tap") {
		t.Fatalf("expected the digest closed on his tap, got %q", reason)
	}
	f.assertOpen(t, "mw-e.3")
	subjects := f.subjects(t)
	if len(subjects) != 2 || subjects[1] != "Closed: the weekly digest mw-d.1 on his Looks good" {
		t.Fatalf("expected the answer's mail and a closed mail, got %v", subjects)
	}
}

// The card with no demos offers 'A: Looks good' (DigestLooksGoodOption(0)):
// that tap closes the digest bead too.
func TestDigestLooksGoodTapWithNoDemosClosesTheDigest(t *testing.T) {
	f := digestTapFixture(t, application.DigestLooksGoodOption(0), application.DigestHoldOption)
	mustDo(t, f.tracker.SetDescription("mw-d.1", "invest_share: 33%\n"))
	f.answer(t, "tx-tap", "mw-d.1", application.DigestLooksGoodOption(0))

	f.apply(t)

	if reason := f.tracker.CloseReason("mw-d.1"); reason == "" || !strings.Contains(reason, "tx-tap") {
		t.Fatalf("expected the digest closed on his tap, got %q", reason)
	}
	f.assertOpen(t, "mw-e.5", "mw-e.6")
}

// A listed demo already closed is skipped, said in the mail, and the others
// are still closed.
func TestDigestLooksGoodTapSkipsAClosedDemoAndNamesIt(t *testing.T) {
	f := digestTapFixture(t)
	mustDo(t, f.tracker.CloseStory(context.Background(), "mw-e.5", "done by hand"))
	f.answer(t, "tx-tap", "mw-d.1", application.DigestLooksGoodOption(2))

	f.apply(t)

	if got := f.tracker.Comments("mw-e.5"); len(got) != 0 {
		t.Fatalf("expected no comment on the closed mw-e.5, got %v", got)
	}
	if reason := f.tracker.CloseReason("mw-e.5"); reason != "done by hand" {
		t.Fatalf("expected mw-e.5 left as it was, got %q", reason)
	}
	if reason := f.tracker.CloseReason("mw-e.6"); reason == "" {
		t.Fatalf("expected mw-e.6 closed")
	}
	if reason := f.tracker.CloseReason("mw-d.1"); reason == "" {
		t.Fatalf("expected the digest closed")
	}
	mail, err := f.mailbox.Inbox(context.Background(), application.MayorMailbox)
	mustDo(t, err)
	if len(mail) != 2 || !strings.Contains(mail[1].Body, "Skipped: mw-e.5 (already closed)") || !strings.Contains(mail[1].Body, "mw-e.5") {
		t.Fatalf("expected the mail to name mw-e.5 as skipped, got %+v", mail)
	}
}

// A close that fails is mailed as not applied, and the digest is left open.
func TestDigestLooksGoodTapLeavesTheDigestOpenWhenACloseFails(t *testing.T) {
	f := digestTapFixture(t)
	f.tracker.RefuseToClose("mw-e.6", "bd is down")
	f.answer(t, "tx-tap", "mw-d.1", application.DigestLooksGoodOption(2))

	f.apply(t)

	if reason := f.tracker.CloseReason("mw-d.1"); reason != "" {
		t.Fatalf("expected the digest left open, it was closed: %s", reason)
	}
	subjects := f.subjects(t)
	// The close that failed is also mailed once as a lost write (mw-gq6.1134),
	// before the not-applied mail.
	if len(subjects) != 3 || !strings.HasPrefix(subjects[1], "lost write: the close of mw-e.6") || subjects[2] != "Not applied: the weekly digest mw-d.1" {
		t.Fatalf("expected the answer's mail, a lost-write mail and a not-applied mail, got %v", subjects)
	}
}

// The B answer changes no demo and no digest, and the Mayor is mailed.
func TestDigestHoldTapChangesNoBeadAndMailsTheMayor(t *testing.T) {
	f := digestTapFixture(t)
	f.answer(t, "tx-tap", "mw-d.1", application.DigestHoldOption)

	f.apply(t)

	f.assertOpen(t, "mw-e.5", "mw-e.6", "mw-d.1")
	for _, id := range []string{"mw-e.5", "mw-e.6"} {
		if got := f.tracker.Comments(id); len(got) != 0 {
			t.Fatalf("expected no comment on %s, got %v", id, got)
		}
	}
	if subjects := f.subjects(t); len(subjects) != 1 || !strings.HasPrefix(subjects[0], "Answer: mw-d.1") {
		t.Fatalf("expected the answer's mail to the Mayor, got %v", subjects)
	}
}

// The words of the digest's A on a card that never offered them, or on a
// bead that is no weekly digest, close nothing.
func TestDigestLooksGoodTapIsRefusedWhenNotOfferedOrNotADigest(t *testing.T) {
	f := digestTapFixture(t, application.DigestHoldOption)
	f.answer(t, "tx-tap", "mw-d.1", application.DigestLooksGoodOption(2))
	f.apply(t)
	f.assertOpen(t, "mw-e.5", "mw-e.6", "mw-d.1")
	if subjects := f.subjects(t); len(subjects) != 2 || subjects[1] != "Not applied: the weekly digest mw-d.1" {
		t.Fatalf("expected a not-applied mail, got %v", subjects)
	}

	g := digestTapFixture(t)
	mustDo(t, g.tracker.SetTitle("mw-d.1", "Something else"))
	g.answer(t, "tx-tap", "mw-d.1", application.DigestLooksGoodOption(2))
	g.apply(t)
	g.assertOpen(t, "mw-e.5", "mw-e.6", "mw-d.1")
	if subjects := g.subjects(t); len(subjects) != 1 {
		t.Fatalf("expected only the answer's mail, got %v", subjects)
	}
}

// followTaps runs the follower for one pass over f, with its taps applied and
// nothing else, as mw-view-follow.service runs it.
func (f *applyFixture) followTaps(t *testing.T, log *apptest.FakeEventLog) {
	t.Helper()
	inbox := f.inbox()
	inbox.Events = log
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	follow := application.EventFollow{
		Head:    &apptest.FakeHead{Heads: []string{"a"}},
		Publish: func(context.Context) error { return nil },
		Tapper:  &application.PosternTaps{Inbox: inbox},
		Every:   time.Second,
		Sleep:   func(context.Context, time.Duration) error { stop(); return ctx.Err() },
	}
	if err := follow.Run(ctx); err != nil {
		t.Fatalf("the follower ended with %v, want a clean stop", err)
	}
}

// A close tap on a To do card is applied by one pass of the follower, with no
// mw postern inbox run: the card closed, the txid marked applied and the
// action_applied event written.
func TestFollowerAppliesACloseTapOnAToDoCardInOnePass(t *testing.T) {
	f := newApplyFixture(t)
	mustDo(t, f.tracker.SetLabels("mw-e.3", application.LabelHitl, application.LabelHitlTodo))
	f.action(t, "tx-done", map[string]any{"action": "close", "bead": "mw-e.3"})
	log := &apptest.FakeEventLog{}

	f.followTaps(t, log)

	if got := f.status(t, "mw-e.3"); got != apptest.StatusClosed {
		t.Fatalf("expected mw-e.3 closed, got %s", got)
	}
	if note, _ := f.tracker.Note(context.Background(), application.PosternAppliedKey("tx-done")); note != "applied close mw-e.3 txid tx-done" {
		t.Fatalf("expected the txid marked applied, got %q", note)
	}
	got := log.All()
	if len(got) != 1 || got[0].Kind != events.KindActionApplied || got[0].Bead != "mw-e.3" || got[0].Detail != "tx-done" {
		t.Fatalf("expected one action_applied event of tx-done, got %+v", got)
	}
}

// His typed words, an answer to a card and his voice stay for the seat: the
// follower marks none read and applies none, and mw postern inbox still shows
// each as it always did.
func TestFollowerLeavesWhatIsNotATapForTheSeat(t *testing.T) {
	f := newApplyFixture(t)
	threaded, _ := json.Marshal(application.PosternThreadedMessage{Thread: application.PosternThread{Bead: "mw-e.2"}, Text: "please look at this"})
	f.message(t, releaseTapGovernorKey, "tx-typed", string(threaded))
	reply, _ := json.Marshal(application.PosternReply{Bead: "mw-e.3", Answer: "B"})
	f.message(t, releaseTapGovernorKey, "tx-answer", string(reply))
	f.message(t, releaseTapGovernorKey, "tx-plain", "a plain word to the Mayor")
	f.action(t, "tx-tap", map[string]any{"action": "hold", "bead": "mw-e.3"})

	f.followTaps(t, &apptest.FakeEventLog{})

	for _, txid := range []string{"tx-typed", "tx-answer", "tx-plain"} {
		if note, _ := f.tracker.Note(context.Background(), application.PosternAppliedKey(txid)); note != "" {
			t.Fatalf("expected %s left unapplied, got %q", txid, note)
		}
	}
	if got := f.tracker.Comments("mw-e.2"); len(got) != 0 {
		t.Fatalf("expected no comment written on mw-e.2, got %v", got)
	}
	if got := f.tracker.Comments("mw-e.3"); len(got) != 1 || strings.HasPrefix(got[0], "ANSWER") {
		t.Fatalf("expected only the hold's comment on mw-e.3, got %v", got)
	}
	if cursor, _ := f.tracker.Note(context.Background(), application.PosternCursorKey); cursor != "" {
		t.Fatalf("expected the cursor left where it was, got %q", cursor)
	}
	f.out.Reset()
	if _, err := f.inbox().Run(context.Background()); err != nil {
		t.Fatalf("reading: %v", err)
	}
	for _, want := range []string{"a plain word to the Mayor", "already applied earlier: applied hold mw-e.3 txid tx-tap"} {
		if !strings.Contains(f.out.String(), want) {
			t.Fatalf("expected the read to show %q, got %q", want, f.out.String())
		}
	}
	if got := f.tracker.Comments("mw-e.2"); len(got) != 1 || !strings.HasSuffix(got[0], ": please look at this") {
		t.Fatalf("expected the seat's read to record his typed words on mw-e.2, got %v", got)
	}
	if got := f.tracker.Comments("mw-e.3"); len(got) != 2 || !strings.HasPrefix(got[1], "ANSWER ") {
		t.Fatalf("expected the seat's read to record his answer on mw-e.3, got %v", got)
	}
}

// A tap the follower applied is applied once: the Mayor's later read says
// 'already applied earlier', and a later pass of either finds it done.
func TestATapSeenByTheFollowerAndThenTheInboxIsAppliedOnce(t *testing.T) {
	f := newApplyFixture(t)
	f.action(t, "tx-rel", map[string]any{"action": "release", "bead": "mw-e.1"})
	log := &apptest.FakeEventLog{}

	f.followTaps(t, log)
	f.out.Reset()
	if _, err := f.inbox().Run(context.Background()); err != nil {
		t.Fatalf("reading: %v", err)
	}
	f.followTaps(t, log)
	f.apply(t)

	if got := strings.TrimSpace(f.out.String()); got != "nothing new: every message here was already applied earlier\nalready applied earlier: applied release mw-e.1 txid tx-rel" {
		t.Fatalf("expected the read to say it was applied earlier, got %q", got)
	}
	if got := f.tracker.Comments("mw-e.1"); len(got) != 1 {
		t.Fatalf("expected the release written once, got %v", got)
	}
	if got := f.subjects(t); len(got) != 1 {
		t.Fatalf("expected one mail, got %v", got)
	}
	if got := log.All(); len(got) != 1 {
		t.Fatalf("expected one action_applied event, got %+v", got)
	}
}

// Every action the inbox applies goes through the follower the same way, and
// one that is refused is refused as the inbox refuses it: the same note, the
// same comment, the same mail. Each case is run twice, once by the inbox's own
// Apply and once by the follower, over the same fixture.
func TestFollowerAppliesAndRefusesEachActionAsTheInboxDoes(t *testing.T) {
	str := func(s string) *string { return &s }
	cases := []struct {
		name   string
		prep   func(*testing.T, *applyFixture)
		action map[string]any
	}{
		{"release", nil, map[string]any{"action": "release", "bead": "mw-e.1"}},
		{"release refused", nil, map[string]any{"action": "release", "bead": "mw-e.3"}},
		{"hold", nil, map[string]any{"action": "hold", "bead": "mw-e.3"}},
		{"hold refused", nil, map[string]any{"action": "hold", "bead": "mw-e.4"}},
		{"priority", nil, map[string]any{"action": "priority", "bead": "mw-e.3", "priority": 1}},
		{"priority refused", nil, map[string]any{"action": "priority", "bead": "mw-e.3", "priority": 9}},
		{"thaw", func(t *testing.T, f *applyFixture) {
			mustDo(t, application.Ice{Tracker: f.tracker, Notes: f.tracker}.Run(context.Background(), "mw-e.1", "later"))
		}, map[string]any{"action": "thaw", "bead": "mw-e.1"}},
		{"thaw refused", nil, map[string]any{"action": "thaw", "bead": "mw-e.2"}},
		{"verified", nil, map[string]any{"action": "verified", "bead": "mw-e.3"}},
		{"keep", nil, map[string]any{"action": "keep", "bead": "mw-e.3", "days": 5}},
		{"close", nil, map[string]any{"action": "close", "bead": "mw-e.2"}},
		{"close refused", nil, map[string]any{"action": "close", "bead": "mw-e.4"}},
		{"chase", nil, map[string]any{"action": "chase", "bead": "mw-e.3"}},
		{"ask_done", nil, map[string]any{"action": "ask_done", "bead": "mw-e.3"}},
		{"keep_waiting", nil, map[string]any{"action": "keep_waiting", "bead": "mw-e.3"}},
		{"todo_add", nil, map[string]any{"action": "todo_add", "list": "mw-e", "title": str("Text Dad")}},
		{"todo_edit", func(t *testing.T, f *applyFixture) {
			mustDo(t, f.tracker.SetLabels("mw-e.3", application.LabelHitl, application.LabelHitlTodo))
		}, map[string]any{"action": "todo_edit", "bead": "mw-e.3", "title": str("Text Mum")}},
		{"todo_move", func(t *testing.T, f *applyFixture) {
			mustDo(t, f.tracker.SetLabels("mw-e.3", application.LabelHitl, application.LabelHitlTodo))
			mustDo(t, f.tracker.SetLabels("mw-e.2", application.LabelHitl, application.LabelHitlTodo))
		}, map[string]any{"action": "todo_move", "bead": "mw-e.3", "before": "mw-e.2"}},
	}
	// what is left of an action in the fixture: every bead's status, comments and
	// labels, the mail, and every applied note.
	left := func(t *testing.T, f *applyFixture) string {
		t.Helper()
		var b strings.Builder
		for _, id := range []string{"mw-e.1", "mw-e.2", "mw-e.3", "mw-e.4"} {
			d, err := f.tracker.ShowStory(context.Background(), id)
			mustDo(t, err)
			fmt.Fprintf(&b, "%s %s p%d %v %v\n", id, d.Status, d.Priority, d.Labels, f.tracker.Comments(id))
		}
		notes, err := f.tracker.NotesWithPrefix(context.Background(), application.PosternAppliedPrefix)
		mustDo(t, err)
		keys := make([]string, 0, len(notes))
		for k := range notes {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			fmt.Fprintf(&b, "%s=%s\n", k, notes[k])
		}
		fmt.Fprintf(&b, "mail %v", f.subjects(t))
		return b.String()
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			viaInbox, viaFollower := newApplyFixture(t), newApplyFixture(t)
			for _, f := range []*applyFixture{viaInbox, viaFollower} {
				if c.prep != nil {
					c.prep(t, f)
				}
				f.action(t, "tx-one", c.action)
			}
			inbox := viaInbox.inbox()
			inbox.Events = &apptest.FakeEventLog{}
			if _, err := inbox.Apply(context.Background()); err != nil {
				t.Fatalf("applying: %v", err)
			}
			viaFollower.followTaps(t, &apptest.FakeEventLog{})

			want, got := left(t, viaInbox), left(t, viaFollower)
			if got != want {
				t.Fatalf("the follower left\n%s\nwhere the inbox left\n%s", got, want)
			}
			if !strings.Contains(got, "postern.applied.tx-one=") {
				t.Fatalf("expected the tap marked applied or refused, got\n%s", got)
			}
		})
	}
}

// The follower reads the backend no oftener than Every, so a pass a second
// long does not ask for his taps a second at a time.
func TestPosternTapsReadsTheBackendNoOftenerThanEvery(t *testing.T) {
	f := newApplyFixture(t)
	now := viewNow
	taps := &application.PosternTaps{Inbox: f.inbox(), Every: 5 * time.Second, Now: func() time.Time { return now }}
	mustDo(t, taps.Tap(context.Background()))
	f.action(t, "tx-late", map[string]any{"action": "release", "bead": "mw-e.1"})

	now = now.Add(2 * time.Second)
	mustDo(t, taps.Tap(context.Background()))
	if got := f.status(t, "mw-e.1"); got != apptest.StatusDeferred {
		t.Fatalf("expected no read inside Every, but mw-e.1 is %s", got)
	}
	now = now.Add(4 * time.Second)
	mustDo(t, taps.Tap(context.Background()))
	if got := f.status(t, "mw-e.1"); got != apptest.StatusOpen {
		t.Fatalf("expected the tap applied once Every had passed, but mw-e.1 is %s", got)
	}
}

// countingNotes counts the reads of every applied note, which the tap pass
// needs only to tell which of the records it reads it applied already.
type countingNotes struct {
	application.PosternNotes
	listed int
}

func (c *countingNotes) NotesWithPrefix(ctx context.Context, prefix string) (map[string]string, error) {
	c.listed++
	return c.PosternNotes.NotesWithPrefix(ctx, prefix)
}

// A tap pass that finds no record newer than its cursor has nothing to tell
// applied from not, so it does not read the applied notes: every read of the
// beads is a connection to their server (mw-gq6.596).
func TestPosternTapsReadsNoAppliedNotesWhenNothingIsNew(t *testing.T) {
	f := newApplyFixture(t)
	notes := &countingNotes{PosternNotes: f.tracker}
	inbox := f.inbox()
	inbox.Memory = notes
	taps := &application.PosternTaps{Inbox: inbox}

	mustDo(t, taps.Tap(context.Background()))
	mustDo(t, taps.Tap(context.Background()))
	if notes.listed != 0 {
		t.Fatalf("expected no read of the applied notes on a pass with no record, got %d", notes.listed)
	}

	f.action(t, "tx-new", map[string]any{"action": "release", "bead": "mw-e.1"})
	mustDo(t, taps.Tap(context.Background()))
	if got := f.status(t, "mw-e.1"); got != apptest.StatusOpen {
		t.Fatalf("expected the tap applied, but mw-e.1 is %s", got)
	}
	if notes.listed == 0 {
		t.Fatal("expected the applied notes read once there was a record to apply")
	}
}

// The Governor's close of an epic whose event has beads held for it names
// those beads, still open, in the comment on the epic and in the mail; the
// close of one whose event holds none says nothing of the kind.
func TestApplyCloseOfAnEpicNamesTheBeadsHeldForItsEvent(t *testing.T) {
	f := newApplyFixture(t)
	mustDo(t, f.tracker.SetStatus("mw-e.3", apptest.StatusClosed))
	mustDo(t, f.tracker.SetStatus("mw-e.4", apptest.StatusClosed))
	graph := &apptest.FakeBeadGraph{}
	graph.Add("mw-k.1", "one", "deferred", "task", []string{"held-for-mw-e"})
	graph.Add("mw-k.2", "two", "deferred", "task", []string{"held-for-mw-e"})
	graph.Add("mw-k.3", "done", "closed", "task", []string{"held-for-mw-e"})
	graph.Add("mw-k.4", "other event", "deferred", "task", []string{"held-for-mw-x"})
	f.action(t, "tx-close", map[string]any{"action": "close", "bead": "mw-e"})
	inbox := f.inbox()
	inbox.Graph = graph

	if _, err := inbox.Apply(context.Background()); err != nil {
		t.Fatalf("applying: %v", err)
	}

	comments, _ := f.tracker.StoryComments(context.Background(), "mw-e")
	if len(comments) != 1 || !strings.Contains(comments[0].Text, "Still held for it, to release: mw-k.1, mw-k.2") || strings.Contains(comments[0].Text, "mw-k.3") || strings.Contains(comments[0].Text, "mw-k.4") {
		t.Fatalf("expected the comment to name mw-k.1 and mw-k.2 only, got %+v", comments)
	}
	mail, _ := f.mailbox.Inbox(context.Background(), application.MayorMailbox)
	if len(mail) != 1 || !strings.Contains(mail[0].Body, "mw-k.1, mw-k.2") {
		t.Fatalf("expected the mail to name them, got %+v", mail)
	}
}

func TestApplyCloseOfAnEpicWithNothingHeldForItLeavesTheCommentAsItWas(t *testing.T) {
	f := newApplyFixture(t)
	mustDo(t, f.tracker.SetStatus("mw-e.3", apptest.StatusClosed))
	mustDo(t, f.tracker.SetStatus("mw-e.4", apptest.StatusClosed))
	graph := &apptest.FakeBeadGraph{}
	graph.Add("mw-k.4", "other event", "deferred", "task", []string{"held-for-mw-x"})
	f.action(t, "tx-close", map[string]any{"action": "close", "bead": "mw-e"})
	inbox := f.inbox()
	inbox.Graph = graph

	if _, err := inbox.Apply(context.Background()); err != nil {
		t.Fatalf("applying: %v", err)
	}

	comments, _ := f.tracker.StoryComments(context.Background(), "mw-e")
	if len(comments) != 1 || comments[0].Text != "Closed by the Governor via postern (tx-close)" {
		t.Fatalf("expected the plain close comment, got %+v", comments)
	}
}

// A pass held off by the inbox lock says so plainly and what to do, without
// the lock adapter's wording or a context error (mw-gq6.809): the plain read
// and the --apply pass alike, both still errors.
func TestInboxHeldOffByTheLockSaysSoPlainly(t *testing.T) {
	for name, run := range map[string]func(application.PosternInbox, context.Context) error{
		"plain read": func(i application.PosternInbox, ctx context.Context) error { _, err := i.Run(ctx); return err },
		"apply":      func(i application.PosternInbox, ctx context.Context) error { _, err := i.Apply(ctx); return err },
	} {
		t.Run(name, func(t *testing.T) {
			f := newApplyFixture(t)
			inbox := f.inbox()
			inbox.Lock = &heldLock{}
			ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
			defer cancel()

			err := run(inbox, ctx)

			if err == nil {
				t.Fatal("expected an error: nothing was read")
			}
			for _, want := range []string{"the postern inbox lock is held by another pass", "nothing was read here"} {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("expected %q in %q", want, err)
				}
			}
			for _, not := range []string{"context canceled", "context deadline exceeded", "sync lock"} {
				if strings.Contains(err.Error(), not) {
					t.Fatalf("expected no %q in %q", not, err)
				}
			}
		})
	}
}

// mailsTo returns the Mayor's mail whose subject starts with prefix.
func (f *applyFixture) mailsTo(t *testing.T, prefix string) []application.Message {
	t.Helper()
	mail, err := f.mailbox.Inbox(context.Background(), application.MayorMailbox)
	mustDo(t, err)
	var out []application.Message
	for _, m := range mail {
		if strings.HasPrefix(m.Subject, prefix) {
			out = append(out, m)
		}
	}
	return out
}

// The Governor typed 'Done s5' for the step s5-receiver-notes
// (mw-qtu3zvz.49, 2026-11-10): the one live step that id starts with is
// retired as done by his hand, quoting his words and txid, and the Mayor gets
// one mail (mw-gq6.1073).
func TestTypedDoneRetiresTheOneLiveStepItNames(t *testing.T) {
	ctx := context.Background()
	for _, text := range []string{"Done echo", "Done e", "done ECHO!", "  DONE e.  ", "Done   echo"} {
		t.Run(text, func(t *testing.T) {
			f := newRunFixture(t)
			mustDo(t, f.tracker.SetLabels("mw-e.3", application.LabelHitl))
			for _, id := range []string{"linger", "far", "nowhere"} {
				mustDo(t, f.tracker.SetNote(ctx, application.HandsRetiredKey("mw-e.3", id), "moot"))
			}
			f.say(t, "tx-done", "mw-e.3", text)
			view := &countingView{}
			inbox := f.inbox()
			inbox.View = view

			if _, err := inbox.Apply(ctx); err != nil {
				t.Fatalf("applying: %v", err)
			}

			note, _ := f.tracker.Note(ctx, application.HandsRetiredKey("mw-e.3", "echo"))
			if !strings.Contains(strings.ToLower(note), "done") || !strings.Contains(note, "tx-done") {
				t.Fatalf("expected the step retired with his words and the txid, got %q", note)
			}
			if view.runs != 1 {
				t.Errorf("expected the live view published once, got %d", view.runs)
			}
			if hasHitl(t, f.tracker, "mw-e.3") {
				t.Error("expected hitl dropped with the last live step")
			}
			mails := f.mailsTo(t, "Retired: echo on mw-e.3 on his Done")
			if len(mails) != 1 || len(f.subjects(t)) != 1 {
				t.Errorf("expected the one Retired mail, got %v", f.subjects(t))
			}
			if jobs := f.runner.Jobs(); len(jobs) != 0 {
				t.Errorf("expected nothing run, got %+v", jobs)
			}
		})
	}
}

// A step that names no live step, or a prefix that fits two, retires nothing,
// and the Mayor is mailed which steps are live (mw-gq6.1073).
func TestTypedDoneThatNamesNoOneLiveStepRetiresNothing(t *testing.T) {
	ctx := context.Background()
	for name, c := range map[string]struct {
		text, subject string
		live          []string
	}{
		"no such step":    {"Done zzz", "Not applied: Done zzz on mw-e.3", []string{"echo", "echo-again", "far", "nowhere"}},
		"prefix of two":   {"Done e", "Not applied: Done e on mw-e.3", []string{"echo", "echo-again"}},
		"retired already": {"Done linger", "Not applied: Done linger on mw-e.3", []string{"echo", "far"}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newRunFixture(t)
			records := []application.HandsStepRecord{}
			for _, id := range []string{"echo", "echo-again", "linger", "far", "nowhere"} {
				step := domain.HandsStep{ID: id, Host: "desktop", As: "user", Run: "true"}
				records = append(records, application.HandsStepRecord{HandsStep: step, AddedAt: "2026-09-28T11:00:00Z"})
			}
			raw, _ := json.Marshal(records)
			mustDo(t, f.tracker.SetNote(ctx, application.HandsStepsKey("mw-e.3"), string(raw)))
			mustDo(t, f.tracker.SetNote(ctx, application.HandsRetiredKey("mw-e.3", "linger"), "moot"))
			f.say(t, "tx-done", "mw-e.3", c.text)

			if _, err := f.inbox().Apply(ctx); err != nil {
				t.Fatalf("applying: %v", err)
			}

			for _, id := range []string{"echo", "echo-again", "far", "nowhere"} {
				if note, _ := f.tracker.Note(ctx, application.HandsRetiredKey("mw-e.3", id)); note != "" {
					t.Errorf("expected step %s left alone, retired as %q", id, note)
				}
			}
			mails := f.mailsTo(t, c.subject)
			if len(mails) != 1 || len(f.subjects(t)) != 1 {
				t.Fatalf("expected the one mail %q, got %v", c.subject, f.subjects(t))
			}
			for _, live := range c.live {
				if !strings.Contains(mails[0].Body, live) {
					t.Errorf("expected the live step %s named, got %q", live, mails[0].Body)
				}
			}
			if got := f.tracker.Comments("mw-e.3"); len(got) != 1 || !strings.Contains(got[0], c.text) {
				t.Errorf("expected his word kept on the bead as a comment, got %q", got)
			}
		})
	}
}

// 'done' among other words, 'Done.' alone, and a bead with no hands steps take
// the ordinary path: a comment and the usual mail, no step touched.
func TestTypedDoneAmongOtherWordsTakesTheOrdinaryPath(t *testing.T) {
	ctx := context.Background()
	f := newRunFixture(t)
	f.say(t, "tx-1", "mw-e.3", "done echo but it errored")
	f.say(t, "tx-2", "mw-e.3", "Done.")
	f.say(t, "tx-3", "mw-e.3", "Done with echo")
	f.say(t, "tx-4", "mw-e.2", "Done echo")

	if _, err := f.inbox().Apply(ctx); err != nil {
		t.Fatalf("applying: %v", err)
	}

	for _, id := range []string{"echo", "linger", "far", "nowhere"} {
		if note, _ := f.tracker.Note(ctx, application.HandsRetiredKey("mw-e.3", id)); note != "" {
			t.Errorf("expected step %s left alone, retired as %q", id, note)
		}
	}
	if got := f.tracker.Comments("mw-e.3"); len(got) != 3 {
		t.Errorf("expected his three messages as comments, got %q", got)
	}
	if got := f.tracker.Comments("mw-e.2"); len(got) != 1 {
		t.Errorf("expected the word on a bead with no steps a comment, got %q", got)
	}
	for _, subject := range f.subjects(t) {
		if !strings.HasPrefix(subject, "Governor on ") {
			t.Errorf("expected only the ordinary mails, got %q", subject)
		}
	}
	if len(f.subjects(t)) != 4 {
		t.Errorf("expected four ordinary mails, got %v", f.subjects(t))
	}
}

// mw-gq6.1134: the five closes the Governor's taps make (his Looks good on a
// demo, a close tap, the Let go card's Drop, the weekly digest's demos and the
// digest itself) go through CloseRetry, as Next's closes do: a passing fault is
// waited out and tried again, and a close lost every try is mailed once with
// the try count.

// tapCloseFaults is a tracker whose closes of the bead target fault as faulter
// says; every other close goes through.
type tapCloseFaults struct {
	*apptest.FakeTracker
	target  string
	faulter *closeFaulter
}

func (f *tapCloseFaults) CloseStory(ctx context.Context, id, reason string) error {
	if id != f.target {
		return f.FakeTracker.CloseStory(ctx, id, reason)
	}
	return f.faulter.close(func() error { return f.FakeTracker.CloseStory(ctx, id, reason) })
}

// aTapCloseSite is one of the five closes: set up the fixture, send the tap,
// and name the bead whose close is faulted.
type aTapCloseSite struct {
	name string
	set  func(t *testing.T) (f *applyFixture, target string)
}

func theTapCloseSites() []aTapCloseSite {
	return []aTapCloseSite{
		{"Looks good on a demo", func(t *testing.T) (*applyFixture, string) {
			f := newApplyFixture(t)
			f.tracker.AddStory("mw-e", domain.Story{ID: "mw-e.5", Title: "Demo: mw-e.5"})
			mustDo(t, f.tracker.SetLabels("mw-e.5", application.LabelDemo))
			threaded, _ := json.Marshal(application.PosternThreadedMessage{Thread: application.PosternThread{Bead: "mw-e.5"}, Text: "Looks good"})
			f.message(t, releaseTapGovernorKey, "tx-lg", string(threaded))
			return f, "mw-e.5"
		}},
		{"close tap", func(t *testing.T) (*applyFixture, string) {
			f := newApplyFixture(t)
			f.action(t, "tx-close", map[string]any{"action": "close", "bead": "mw-e.3"})
			return f, "mw-e.3"
		}},
		{"Let go Drop", func(t *testing.T) (*applyFixture, string) {
			f := letGoFixture(t, []string{"A: Keep them all", "B: Drop them all"})
			f.answer(t, "tx-drop", "mw-e", "B: Drop them all")
			return f, "mw-e.1"
		}},
		{"digest demo", func(t *testing.T) (*applyFixture, string) {
			f := digestTapFixture(t)
			f.answer(t, "tx-tap", "mw-d.1", application.DigestLooksGoodOption(2))
			return f, "mw-e.5"
		}},
		{"digest itself", func(t *testing.T) (*applyFixture, string) {
			f := digestTapFixture(t)
			f.answer(t, "tx-tap", "mw-d.1", application.DigestLooksGoodOption(2))
			return f, "mw-d.1"
		}},
	}
}

// runTapClose applies the site's tap with the target's close faulting as
// faulter says, and reads the target after.
func runTapClose(t *testing.T, site aTapCloseSite, faulter *closeFaulter) (detail application.StoryDetail, mail *apptest.FakeMailbox, waits []time.Duration) {
	t.Helper()
	f, target := site.set(t)
	inbox := f.inbox()
	inbox.Tracker = &tapCloseFaults{FakeTracker: f.tracker, target: target, faulter: faulter}
	inbox.PushWait = 400 * time.Millisecond
	inbox.RetryWait = func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil }
	if _, err := inbox.Apply(context.Background()); err != nil {
		t.Fatalf("applying: %v", err)
	}
	detail, err := f.tracker.ShowStory(context.Background(), target)
	if err != nil {
		t.Fatalf("showing %s: %v", target, err)
	}
	return detail, f.mailbox, waits
}

func TestATapCloseThatMeetsAPassingFaultWaitsIsTriedAgainAndMailsNothing(t *testing.T) {
	for _, site := range theTapCloseSites() {
		t.Run(site.name, func(t *testing.T) {
			faulter := &closeFaulter{fails: 1, err: formulaTimeout()}
			detail, mail, waits := runTapClose(t, site, faulter)
			if !detail.Closed() {
				t.Errorf("expected %s closed, got %q", detail.Story.ID, detail.Status)
			}
			if faulter.asked != 2 {
				t.Errorf("expected the close asked twice, got %d", faulter.asked)
			}
			if len(waits) != 1 {
				t.Errorf("expected one wait before the second try, got %v", waits)
			}
			if mails := lostWrites(t, mail); len(mails) != 0 {
				t.Errorf("expected no lost-write mail, got %+v", mails)
			}
		})
	}
}

func TestATapCloseThatFailsEveryTryMailsOnceWithTheTryCount(t *testing.T) {
	for _, site := range theTapCloseSites() {
		t.Run(site.name, func(t *testing.T) {
			faulter := &closeFaulter{fails: 1000, err: formulaTimeout()}
			detail, mail, _ := runTapClose(t, site, faulter)
			if detail.Closed() {
				t.Errorf("expected %s still open", detail.Story.ID)
			}
			if faulter.asked != application.ReadRetries+1 {
				t.Errorf("expected the close asked %d times, got %d", application.ReadRetries+1, faulter.asked)
			}
			mails := lostWrites(t, mail)
			if len(mails) != 1 {
				t.Fatalf("expected one lost-write mail, got %+v", mails)
			}
			if want := "tried 5 times"; !strings.Contains(mails[0].Body, want) || !strings.Contains(mails[0].Body, detail.Story.ID) {
				t.Errorf("expected the mail to name %s and say %q, got:\n%s", detail.Story.ID, want, mails[0].Body)
			}
		})
	}
}

// The Governor's release tap is held to the same laptop-only check as mw release
// (mw-gq6.1880): a story on host=auto whose acceptance names one of its rig's
// laptop_only_terms stays held, for a story and for an epic, and the Mayor is told
// why (mw-gq6.1884).
func TestPosternReleaseTapRefusesALaptopOnlyStoryOnHostAuto(t *testing.T) {
	ctx := context.Background()
	rig := func(t *testing.T, tap map[string]any) *applyFixture {
		t.Helper()
		f := newApplyFixture(t)
		// A story takes its epic's defaults as it is filed, so the two held ones are filed again.
		f.tracker.AddEpic("mw-e", domain.Path{Rig: "millwright", Branch: "main", Host: domain.HostAuto})
		for _, id := range []string{"mw-e.1", "mw-e.2"} {
			f.tracker.AddStory("mw-e", domain.Story{ID: id, Title: "Story " + id})
			mustDo(t, f.tracker.SetStatus(id, apptest.StatusDeferred))
		}
		mustDo(t, f.tracker.SetAcceptance("mw-e.1", "1. npm run lxx:rechoose -- --book gen prints the table"))
		f.action(t, "tx-rel", tap)
		return f
	}
	apply := func(t *testing.T, f *applyFixture) {
		t.Helper()
		rules := apptest.NewFakeEpicRules()
		rules.Require("millwright", domain.EpicRequirements{LaptopOnlyTerms: []string{"lxx:rechoose", "data/raw"}})
		inbox := f.inbox()
		inbox.Rules = rules
		if _, err := inbox.Apply(ctx); err != nil {
			t.Fatalf("applying: %v", err)
		}
	}

	t.Run("a story tap leaves it held and says why", func(t *testing.T) {
		f := rig(t, map[string]any{"action": "release", "bead": "mw-e.1"})
		apply(t, f)
		if got := f.status(t, "mw-e.1"); got != apptest.StatusDeferred {
			t.Fatalf("a laptop-only story on host=auto was released by the tap: %s", got)
		}
		if got := f.subjects(t); len(got) != 1 || got[0] != "Not applied: release mw-e.1" {
			t.Fatalf("expected the Mayor told of the refusal, got %v", got)
		}
		mail, _ := f.mailbox.Inbox(ctx, application.MayorMailbox)
		if !strings.Contains(mail[0].Body, "lxx:rechoose") || !strings.Contains(mail[0].Body, "host=laptop host_why=") {
			t.Errorf("the mail lacks the term and the remedy: %q", mail[0].Body)
		}
	})

	t.Run("an epic tap leaves every story held", func(t *testing.T) {
		f := rig(t, map[string]any{"action": "release", "bead": "mw-e"})
		apply(t, f)
		for _, id := range []string{"mw-e.1", "mw-e.2"} {
			if got := f.status(t, id); got != apptest.StatusDeferred {
				t.Fatalf("%s was released by an epic tap over a laptop-only story: %s", id, got)
			}
		}
	})

	t.Run("a story pinned to the laptop with its why is released", func(t *testing.T) {
		f := rig(t, map[string]any{"action": "release", "bead": "mw-e.1"})
		_, err := application.PathSet{Tracker: f.tracker}.Run(ctx, "mw-e.1", "", []string{"host=laptop", "host_why=data/raw"})
		mustDo(t, err)
		apply(t, f)
		if got := f.status(t, "mw-e.1"); got != apptest.StatusOpen {
			t.Fatalf("expected the pinned story released, got %s", got)
		}
	})
}

// mw-gq6.2039: the Governor's Hold of a story a running batch has taken would
// give the batch a state it does not expect, and the batch lands it all the same.
func TestPosternHoldLeavesAStoryARunningBatchHolds(t *testing.T) {
	ctx := context.Background()
	f := newApplyFixture(t)
	mustDo(t, f.tracker.SetStoryState(ctx, "mw-e.3", application.RunState, application.RunQueued, "queued for batch landing"))
	takenByBatch730(t, f.tracker, "mw-e.3", batchTakenAt.Add(4*time.Minute))
	f.action(t, "tx-hold", map[string]any{"action": "hold", "bead": "mw-e.3"})

	in := f.inbox()
	in.Now = func() time.Time { return batchTakenAt }
	if _, err := in.Run(ctx); err != nil {
		t.Fatalf("running the inbox: %v", err)
	}

	if got := f.status(t, "mw-e.3"); got != apptest.StatusOpen {
		t.Errorf("expected mw-e.3 left open, got %s", got)
	}
	if got := f.tracker.Comments("mw-e.3"); len(got) != 0 {
		t.Errorf("expected no comment on a refused hold, got %v", got)
	}
	note, _ := f.tracker.Note(ctx, application.PosternAppliedKey("tx-hold"))
	if !strings.HasPrefix(note, "refused hold mw-e.3 txid tx-hold: ") || !strings.Contains(note, "batch 730") {
		t.Errorf("expected the refusal noted and naming the batch, got %q", note)
	}
	mail, err := f.mailbox.Inbox(ctx, application.MayorMailbox)
	mustDo(t, err)
	if len(mail) != 1 || mail[0].Subject != "Not applied: hold mw-e.3" || !strings.Contains(mail[0].Body, "batch 730") || !strings.Contains(mail[0].Body, "laptop") {
		t.Errorf("expected one Not applied mail naming the batch, got %+v", mail)
	}
}

// A mark whose lease has lapsed is a batch that died: the story is held as before.
func TestPosternHoldLeavesAStoryARunningBatchHoldsButNotOneWhoseMarkHasLapsed(t *testing.T) {
	ctx := context.Background()
	f := newApplyFixture(t)
	mustDo(t, f.tracker.SetStoryState(ctx, "mw-e.3", application.RunState, application.RunQueued, "queued for batch landing"))
	takenByBatch730(t, f.tracker, "mw-e.3", batchTakenAt.Add(-time.Second))
	f.action(t, "tx-hold", map[string]any{"action": "hold", "bead": "mw-e.3"})

	in := f.inbox()
	in.Now = func() time.Time { return batchTakenAt }
	if _, err := in.Run(ctx); err != nil {
		t.Fatalf("running the inbox: %v", err)
	}

	if got := f.status(t, "mw-e.3"); got != apptest.StatusDeferred {
		t.Errorf("expected mw-e.3 held, got %s", got)
	}
	if got := f.tracker.Comments("mw-e.3"); len(got) != 1 || got[0] != "HELD: by the Governor via postern, txid tx-hold" {
		t.Errorf("expected the HELD comment, got %v", got)
	}
}

// brokenPacedLists is a vault whose paced lists cannot be read.
type brokenPacedLists struct{}

func (brokenPacedLists) PacedLists(context.Context) ([]application.PacedList, error) {
	return nil, errors.New("the lists are unreadable")
}

// A demo waiting for the Governor counts against its list's 3, and his word is
// what ends that: the close runs the paced lists, as a landing does
// (mw-gq6.2186).
func TestLooksGoodReleasesThePacedLists(t *testing.T) {
	// demo adds mw-e.5, a landed demo waiting for him, to the fixture.
	demo := func(t *testing.T, f *applyFixture) {
		t.Helper()
		f.tracker.AddStory("mw-e", domain.Story{ID: "mw-e.5", Title: "Demo: the thing working"})
		mustDo(t, f.tracker.AddLabel(context.Background(), "mw-e.5", application.LabelHitl))
	}
	said := func(t *testing.T, f *applyFixture, txid, bead, text string) {
		t.Helper()
		threaded, err := json.Marshal(application.PosternThreadedMessage{Thread: application.PosternThread{Bead: bead}, Text: text})
		mustDo(t, err)
		f.message(t, releaseTapGovernorKey, txid, string(threaded))
	}
	applyWith := func(t *testing.T, f *applyFixture, paced application.PacedReleaser) {
		t.Helper()
		inbox := f.inbox()
		inbox.Paced = paced
		if _, err := inbox.Apply(context.Background()); err != nil {
			t.Fatalf("applying: %v", err)
		}
	}
	asked := func(rec *pacedRecorder) string {
		var runs []string
		for _, ids := range rec.asked {
			runs = append(runs, strings.Join(ids, ","))
		}
		return strings.Join(runs, ";")
	}

	t.Run("his Looks good runs the list once for the demo and says what it did", func(t *testing.T) {
		f, rec := newApplyFixture(t), &pacedRecorder{}
		demo(t, f)
		said(t, f, "tx-lg", "mw-e.5", "Looks good")
		applyWith(t, f, rec)
		if got := f.status(t, "mw-e.5"); got != "closed" {
			t.Fatalf("the demo is %s, want closed", got)
		}
		if got := asked(rec); got != "mw-e.5" {
			t.Errorf("the paced lists were run for %q, want once for mw-e.5", got)
		}
		if !strings.Contains(f.out.String(), "released 1: p-2") {
			t.Errorf("the pass did not say what the list did: %q", f.out.String())
		}
	})

	t.Run("the next held story of the demo's list is released", func(t *testing.T) {
		f := newApplyFixture(t)
		open, held := application.StatusOpen, application.StatusHeld
		tracker, ids := pacedList(t, 30, open, open, open, held)
		f.tracker = tracker
		mustDo(t, tracker.AddLabel(context.Background(), "p-1", application.LabelDemo))
		said(t, f, "tx-lg", "p-1", "Looks good")
		applyWith(t, f, pacedAfter(tracker, application.PacedList{Name: "plans/p/p-order.txt", IDs: ids}))
		if got := f.status(t, "p-4"); got == application.StatusHeld {
			t.Errorf("p-4 is still held after the demo p-1 was closed: %s", f.out.String())
		}
	})

	t.Run("a message that closes nothing runs no list", func(t *testing.T) {
		f, rec := newApplyFixture(t), &pacedRecorder{}
		demo(t, f)
		said(t, f, "tx-words", "mw-e.5", "not quite yet")
		said(t, f, "tx-plain", "mw-e.3", "Looks good")
		f.tracker.RefuseToClose("mw-e.5", "it is blocked")
		said(t, f, "tx-refused", "mw-e.5", "Looks good")
		applyWith(t, f, rec)
		if len(rec.asked) != 0 {
			t.Errorf("the paced lists were run for %q, want not at all", asked(rec))
		}
	})

	t.Run("a list that fails leaves the demo closed and the answer sent", func(t *testing.T) {
		f := newApplyFixture(t)
		demo(t, f)
		said(t, f, "tx-lg", "mw-e.5", "Looks good")
		broken := pacedAfter(f.tracker)
		broken.Lists = brokenPacedLists{}
		applyWith(t, f, broken)
		if got := f.status(t, "mw-e.5"); got != "closed" {
			t.Fatalf("the demo is %s, want closed", got)
		}
		if got := f.subjects(t); !slices.Contains(got, "Closed: mw-e.5 on his Looks good") {
			t.Errorf("his Looks good was not answered: %v", got)
		}
		if note, err := f.tracker.Note(context.Background(), application.PosternAppliedKey("tx-lg")); err != nil || note == "" {
			t.Errorf("tx-lg is not marked applied: %q, %v", note, err)
		}
		if !strings.Contains(f.out.String(), "the lists are unreadable") {
			t.Errorf("the fault was not said: %q", f.out.String())
		}
	})

	t.Run("his close tap runs the list for what it closed", func(t *testing.T) {
		f, rec := newApplyFixture(t), &pacedRecorder{}
		f.action(t, "tx-close", map[string]any{"action": application.PosternActionClose, "bead": "mw-e.3"})
		applyWith(t, f, rec)
		if got := asked(rec); got != "mw-e.3" {
			t.Errorf("the paced lists were run for %q, want once for mw-e.3", got)
		}
	})

	t.Run("his Looks good on the weekly digest runs the list once for the demos", func(t *testing.T) {
		f, rec := digestTapFixture(t, "A: Looks good on all 2", "B: Hold, I'll name which"), &pacedRecorder{}
		f.answer(t, "tx-tap", "mw-d.1", application.DigestLooksGoodOption(2))
		applyWith(t, f, rec)
		if got := asked(rec); got != "mw-e.5,mw-e.6" {
			t.Errorf("the paced lists were run for %q, want once for mw-e.5,mw-e.6", got)
		}
	})
}
