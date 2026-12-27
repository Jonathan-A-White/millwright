package application_test

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// nudgeReport runs application.Nudge over the tracker as the VPS, at
// statusNow, with the default limits unless a test overrides them.
func nudgeReport(t *testing.T, tracker *apptest.FakeTracker, nudge application.Nudge) []application.NudgeClause {
	t.Helper()
	nudge.Tracker = tracker
	if nudge.Notes == nil {
		nudge.Notes = tracker
	}
	if nudge.Host == "" {
		nudge.Host = "vps"
	}
	if nudge.Wait == nil {
		nudge.Wait = noPause
	}
	if nudge.Now == nil {
		nudge.Now = func() time.Time { return statusNow }
	}
	clauses, err := nudge.Run(context.Background())
	if err != nil {
		t.Fatalf("reading the quiet alarm: %v", err)
	}
	return clauses
}

func claim(t *testing.T, tracker *apptest.FakeTracker, id string, ago time.Duration) {
	t.Helper()
	if err := tracker.ClaimStory(context.Background(), id); err != nil {
		t.Fatalf("claiming %s: %v", id, err)
	}
	if err := tracker.SetStarted(id, statusNow.Add(-ago)); err != nil {
		t.Fatalf("backdating the claim of %s: %v", id, err)
	}
	// The claim's lease starts with it and is not renewed since (mw-gq6.523).
	if err := tracker.SetLeaseExpires(id, statusNow.Add(-ago).Add(application.ClaimLease)); err != nil {
		t.Fatalf("backdating the lease of %s: %v", id, err)
	}
}

func TestNudgeNamesAStoryClaimedPastTheLimitWithNoMailSince(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.30", "A story that hangs", "vps")
	claim(t, tracker, "mw-gq6.30", 73*time.Minute)

	clauses := nudgeReport(t, tracker, application.Nudge{})

	if len(clauses) != 1 {
		t.Fatalf("expected one clause, got %+v", clauses)
	}
	if clauses[0].Key != "mw-gq6.30" {
		t.Fatalf("expected the clause keyed by the story, got %q", clauses[0].Key)
	}
	if want := "mw-gq6.30 in progress 73 min, no mail"; clauses[0].Text != want {
		t.Fatalf("expected the clause to read %q, got %q", want, clauses[0].Text)
	}
}

func TestNudgeSaysNothingOfAStoryBelowTheLimit(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.30", "A story well within its time", "vps")
	claim(t, tracker, "mw-gq6.30", 30*time.Minute)

	clauses := nudgeReport(t, tracker, application.Nudge{})

	if len(clauses) != 0 {
		t.Fatalf("expected no clause for a story below the limit, got %+v", clauses)
	}
}

func TestNudgeSaysNothingOfAStoryWithBlockedOrRefusedMailSinceItWasClaimed(t *testing.T) {
	for _, run := range []string{application.RunBlocked} {
		t.Run(run, func(t *testing.T) {
			tracker := aTrackerPathedToVPS(t)
			storyOn(t, tracker, "mw-gq6.30", "A story mw next already told the Mayor about", "vps")
			claim(t, tracker, "mw-gq6.30", 90*time.Minute)
			if err := tracker.SetStoryState(context.Background(), "mw-gq6.30", application.RunState, run, "refused"); err != nil {
				t.Fatalf("recording the run state: %v", err)
			}

			clauses := nudgeReport(t, tracker, application.Nudge{})

			if len(clauses) != 0 {
				t.Fatalf("expected no clause once mail (%s) has gone out, got %+v", run, clauses)
			}
		})
	}
}

func TestNudgeSaysNothingOfAStoryThatHasLanded(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.30", "A story mw next already landed", "vps")
	claim(t, tracker, "mw-gq6.30", 90*time.Minute)
	if err := tracker.CloseStory(context.Background(), "mw-gq6.30", "landed"); err != nil {
		t.Fatalf("closing mw-gq6.30 as landed: %v", err)
	}

	clauses := nudgeReport(t, tracker, application.Nudge{})

	if len(clauses) != 0 {
		t.Fatalf("expected no clause for a story that has landed and closed, got %+v", clauses)
	}
}

func TestNudgeRespectsItsOwnConfiguredLimit(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.30", "A story", "vps")
	claim(t, tracker, "mw-gq6.30", 20*time.Minute)

	clauses := nudgeReport(t, tracker, application.Nudge{NudgeAfter: 10 * time.Minute})

	if len(clauses) != 1 {
		t.Fatalf("expected one clause once the story is past a 10-minute limit, got %+v", clauses)
	}
}

func TestNudgeNamesAHostWhoseLastSyncIsStale(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.30", "Something pathed to the laptop", "laptop")
	claim(t, tracker, "mw-gq6.30", 3*time.Hour)
	syncedAt(t, tracker, "laptop", 31*time.Minute)

	clauses := nudgeReport(t, tracker, application.Nudge{})

	if len(clauses) != 1 {
		t.Fatalf("expected one clause, got %+v", clauses)
	}
	if clauses[0].Key != "host:laptop" {
		t.Fatalf("expected the clause keyed by the host, got %q", clauses[0].Key)
	}
	if want := "laptop last synced 31 min ago"; clauses[0].Text != want {
		t.Fatalf("expected the clause to read %q, got %q", want, clauses[0].Text)
	}
}

func TestNudgeSaysNothingOfAHostSyncedWithinItsLimit(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.30", "Something pathed to the laptop", "laptop")
	syncedAt(t, tracker, "laptop", 10*time.Minute)

	clauses := nudgeReport(t, tracker, application.Nudge{})

	if len(clauses) != 0 {
		t.Fatalf("expected no clause for a host synced within its limit, got %+v", clauses)
	}
}

func TestNudgeSaysNothingOfAHostThatHasNeverSynced(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.30", "Something pathed to the laptop", "laptop")

	clauses := nudgeReport(t, tracker, application.Nudge{})

	if len(clauses) != 0 {
		t.Fatalf("expected no clause for a host that has never synced (mw status already says so), got %+v", clauses)
	}
}

func TestNudgeCombinesAStaleStoryAndAStaleHostInOneReport(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.30", "A story that hangs here", "vps")
	claim(t, tracker, "mw-gq6.30", 73*time.Minute)
	storyOn(t, tracker, "mw-gq6.31", "Something pathed to the laptop", "laptop")
	claim(t, tracker, "mw-gq6.31", 3*time.Hour)
	syncedAt(t, tracker, "laptop", 31*time.Minute)

	clauses := nudgeReport(t, tracker, application.Nudge{})

	if len(clauses) != 2 {
		t.Fatalf("expected both clauses, got %+v", clauses)
	}
}

// mw-gq6.98: a quiet alarm blamed the laptop's stale sync while the VPS's own
// sync was the one actually halted — the VPS could not pull, so the laptop's
// last-sync note had frozen, and the alarm named the wrong host. Once this
// host's own sync is halted, its other-host "last synced" clauses are not to
// be trusted, so they are replaced by one clause naming this host's own halt.
func TestNudgeNamesThisHostsOwnSyncHaltInPlaceOfOtherHostsAges(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.31", "Something pathed to the laptop", "laptop")
	syncedAt(t, tracker, "laptop", 29*time.Minute)

	marker := apptest.NewFakeSyncHaltMarker()
	at := statusNow.Add(-15 * time.Minute)
	said := "Error: merge conflict — sync halted, nothing pushed."
	if err := marker.Write(context.Background(), application.SyncHaltInfo{At: at, Said: said}); err != nil {
		t.Fatalf("writing the marker: %v", err)
	}

	clauses := nudgeReport(t, tracker, application.Nudge{SyncHalt: marker})

	if len(clauses) != 1 {
		t.Fatalf("expected exactly one clause, got %+v", clauses)
	}
	if clauses[0].Key != "sync:vps" {
		t.Fatalf("expected the clause keyed by this host's own halt, got %q", clauses[0].Key)
	}
	if strings.Contains(clauses[0].Text, "last synced") {
		t.Fatalf("expected the halt clause to replace the last-synced clause, got %q", clauses[0].Text)
	}
	if want := at.UTC().Format(application.LastSyncFormat); !strings.Contains(clauses[0].Text, want) {
		t.Fatalf("expected the clause to name the halt time %q, got %q", want, clauses[0].Text)
	}
	if !strings.Contains(clauses[0].Text, said) {
		t.Fatalf("expected the clause to carry what bd said, got %q", clauses[0].Text)
	}
}

// TestNudgeSaysNothingSpecialWhenTheMarkerHoldsNoHalt confirms the old
// last-synced clause still returns once a SyncHalt marker is wired in but
// holds nothing: the mark, not merely the field being set, is what changes
// the report.
func TestNudgeSaysNothingSpecialWhenTheMarkerHoldsNoHalt(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.31", "Something pathed to the laptop", "laptop")
	claim(t, tracker, "mw-gq6.31", 3*time.Hour)
	syncedAt(t, tracker, "laptop", 29*time.Minute)

	clauses := nudgeReport(t, tracker, application.Nudge{SyncHalt: apptest.NewFakeSyncHaltMarker()})

	if len(clauses) != 1 {
		t.Fatalf("expected the old last-synced clause, got %+v", clauses)
	}
	if clauses[0].Key != "host:laptop" {
		t.Fatalf("expected the clause keyed by the host, got %q", clauses[0].Key)
	}
}

// mw-43v9x.3: a host that is not home stays quiet.
func TestNudgeSaysNothingOnAHostThatIsNotHome(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.30", "A story that hangs", "laptop")
	claim(t, tracker, "mw-gq6.30", 88*time.Minute)
	storyOn(t, tracker, "mw-gq6.31", "Something pathed to the desktop", "desktop")
	claim(t, tracker, "mw-gq6.31", 5*time.Minute)
	syncedAt(t, tracker, "desktop", 90*time.Minute)
	home := &apptest.FakeHomeFile{Text: "desktop 2026-09-29T00:10:00Z mw@desktop"}

	clauses := nudgeReport(t, tracker, application.Nudge{Host: "laptop", Home: home})

	if len(clauses) != 0 {
		t.Fatalf("expected a host that is not home to raise nothing, got %+v", clauses)
	}
}

func TestNudgeSpeaksAsBeforeWhenTheHomeCannotBeTold(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.30", "A story that hangs", "laptop")
	claim(t, tracker, "mw-gq6.30", 88*time.Minute)

	for name, home := range map[string]*apptest.FakeHomeFile{
		"no file":        {Missing: true},
		"not understood": {Text: "somewhere else entirely"},
	} {
		t.Run(name, func(t *testing.T) {
			clauses := nudgeReport(t, tracker, application.Nudge{Host: "laptop", Home: home})
			if len(clauses) != 1 {
				t.Fatalf("expected the story named as before, got %+v", clauses)
			}
		})
	}
}

func TestNudgeSpeaksOnTheHome(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.30", "A story that hangs", "laptop")
	claim(t, tracker, "mw-gq6.30", 88*time.Minute)
	home := &apptest.FakeHomeFile{Text: "laptop 2026-09-29T00:10:00Z mw@laptop"}

	clauses := nudgeReport(t, tracker, application.Nudge{Host: "laptop", Home: home})

	if len(clauses) != 1 || clauses[0].Key != "mw-gq6.30" {
		t.Fatalf("expected the long-running story named on the home, got %+v", clauses)
	}
}

// Tonight's desktop alarm fired every hour for a boost that was simply off: no
// claim of its own, so nothing of the home's is waiting on it.
func TestNudgeSaysNothingOfABoostThatHoldsNoClaim(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.30", "Ready on the desktop, nobody has it", "desktop")
	syncedAt(t, tracker, "desktop", 90*time.Minute)
	home := &apptest.FakeHomeFile{Text: "laptop 2026-09-29T00:10:00Z mw@laptop"}

	clauses := nudgeReport(t, tracker, application.Nudge{Host: "laptop", Home: home})

	if len(clauses) != 0 {
		t.Fatalf("expected no sync alarm for a host holding no claim, got %+v", clauses)
	}
}

func TestNudgeNamesABoostThatHoldsAClaimAndHasGoneQuiet(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.30", "Claimed on the desktop", "desktop")
	claim(t, tracker, "mw-gq6.30", 3*time.Hour)
	syncedAt(t, tracker, "desktop", 90*time.Minute)
	home := &apptest.FakeHomeFile{Text: "laptop 2026-09-29T00:10:00Z mw@laptop"}

	clauses := nudgeReport(t, tracker, application.Nudge{Host: "laptop", Home: home})

	if len(clauses) != 1 || clauses[0].Text != "desktop last synced 90 min ago" {
		t.Fatalf("expected the boost named while it holds a claim, got %+v", clauses)
	}
}

// 2026-09-28: bd keeps started_at from the first claim ever, so a story the
// Laptop re-claimed a minute ago alarmed '88 min'. The claim a dispatch
// recorded is the one measured from.
func TestNudgeCountsAStoryFromItsLatestClaim(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.30", "Claimed 88 minutes ago, again a minute ago", "vps")
	claim(t, tracker, "mw-gq6.30", 88*time.Minute)
	reclaimed := statusNow.Add(-time.Minute).UTC().Format(time.RFC3339)
	if err := tracker.SetStoryMetadata(context.Background(), "mw-gq6.30", map[string]string{application.ClaimedAtField: reclaimed}); err != nil {
		t.Fatalf("recording the latest claim: %v", err)
	}

	clauses := nudgeReport(t, tracker, application.Nudge{})

	if len(clauses) != 0 {
		t.Fatalf("expected a story claimed a minute ago not to alarm, got %+v", clauses)
	}
}

// 2026-10-10: mw-5r3p30.130 alarmed '138 min, no mail' five minutes after its
// Sent back mail, its rebase session running tests. A send-back restarts the
// story's quiet clock: the alarm reads the time mw next recorded on the story
// when it sent it back (SentBackAtField).
func TestNudgeCountsAStoryFromItsLatestSendBack(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.30", "Claimed 140 minutes ago, sent back 5 minutes ago", "vps")
	claim(t, tracker, "mw-gq6.30", 140*time.Minute)
	sent := statusNow.Add(-5 * time.Minute).UTC().Format(time.RFC3339)
	if err := tracker.SetStoryMetadata(context.Background(), "mw-gq6.30", map[string]string{
		application.RebaseSendsField: "2", application.SentBackAtField: sent,
	}); err != nil {
		t.Fatalf("recording the send-back: %v", err)
	}

	clauses := nudgeReport(t, tracker, application.Nudge{})

	if len(clauses) != 0 {
		t.Fatalf("expected a story sent back 5 minutes ago not to alarm, got %+v", clauses)
	}
}

func TestNudgeNamesASentBackStoryOnceTheLimitHasPassedSinceTheSendBack(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.30", "Sent back 65 minutes ago", "vps")
	claim(t, tracker, "mw-gq6.30", 200*time.Minute)
	sent := statusNow.Add(-65 * time.Minute).UTC().Format(time.RFC3339)
	if err := tracker.SetStoryMetadata(context.Background(), "mw-gq6.30", map[string]string{application.SentBackAtField: sent}); err != nil {
		t.Fatalf("recording the send-back: %v", err)
	}

	clauses := nudgeReport(t, tracker, application.Nudge{})

	if len(clauses) != 1 || clauses[0].Text != "mw-gq6.30 in progress 65 min, no mail" {
		t.Fatalf("expected the clause to count from the send-back, got %+v", clauses)
	}
}

func TestNudgeStillNamesAStoryClaimedLongAgoAndNeverSentBack(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.30", "Claimed 140 minutes ago, never sent back", "vps")
	claim(t, tracker, "mw-gq6.30", 140*time.Minute)

	clauses := nudgeReport(t, tracker, application.Nudge{})

	if len(clauses) != 1 || clauses[0].Text != "mw-gq6.30 in progress 140 min, no mail" {
		t.Fatalf("expected one clause for a story never sent back, got %+v", clauses)
	}
}

// aHandsBeadFiledAgo files a bead labelled hitl with no hands step under the
// epic — a need that waits on the Mayor — created ago before statusNow.
func aHandsBeadFiledAgo(t *testing.T, tracker *apptest.FakeTracker, id string, ago time.Duration) {
	t.Helper()
	storyOn(t, tracker, id, "Something only he can do", "vps")
	if err := tracker.SetLabels(id, application.LabelHitl); err != nil {
		t.Fatalf("labelling %s: %v", id, err)
	}
	if err := tracker.SetCreated(id, statusNow.Add(-ago)); err != nil {
		t.Fatalf("dating %s: %v", id, err)
	}
}

func mayorNudge(tracker *apptest.FakeTracker) application.Nudge {
	return application.Nudge{
		Mayor: application.MayorReader{Tracker: tracker, Notes: tracker, Now: func() time.Time { return statusNow }},
	}
}

func TestNudgeNamesAMayorNeedOlderThanThirtyMinutes(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	aHandsBeadFiledAgo(t, tracker, "mw-gq6.50", 31*time.Minute)

	clauses := nudgeReport(t, tracker, mayorNudge(tracker))

	if len(clauses) != 1 {
		t.Fatalf("expected one clause, got %+v", clauses)
	}
	if clauses[0].Key != "mayor.mw-gq6.50" {
		t.Fatalf("expected the clause keyed mayor.mw-gq6.50, got %q", clauses[0].Key)
	}
	if !strings.Contains(clauses[0].Text, "mw-gq6.50") || !strings.Contains(clauses[0].Text, "31 min") {
		t.Fatalf("expected the clause to name the bead and its 31 min, got %q", clauses[0].Text)
	}
}

func TestNudgeSaysNothingOfAMayorNeedYoungerThanThirtyMinutes(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	aHandsBeadFiledAgo(t, tracker, "mw-gq6.50", 29*time.Minute)

	clauses := nudgeReport(t, tracker, mayorNudge(tracker))

	if len(clauses) != 0 {
		t.Fatalf("expected no clause for a mayor need 29 min old, got %+v", clauses)
	}
}

func TestNudgeSaysNothingOfAHandsBeadWhoseQuestionCardStands(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	aHandsBeadFiledAgo(t, tracker, "mw-gq6.50", 31*time.Minute)
	if err := tracker.SetNote(context.Background(), application.PosternQuestionKey("mw-gq6.50"), "txid-mw-gq6.50"); err != nil {
		t.Fatalf("asking: %v", err)
	}

	clauses := nudgeReport(t, tracker, mayorNudge(tracker))

	if len(clauses) != 0 {
		t.Fatalf("expected no clause for a hands bead waiting on his answer, got %+v", clauses)
	}
}

func TestNudgeLeavesTheLandedMemoryAloneWhenItReadsMayorNeeds(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	aHandsBeadFiledAgo(t, tracker, "mw-gq6.50", 31*time.Minute)

	nudgeReport(t, tracker, mayorNudge(tracker))

	if note, _ := tracker.Note(context.Background(), application.PosternSnapshotMemoryKey); note != "" {
		t.Fatalf("expected no landed-memory note written, got %q", note)
	}
}

func TestNudgeStillNamesAStaleHostWhenTheMayorNeedsCannotBeRead(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.60", "Held by a host gone quiet", "laptop")
	claim(t, tracker, "mw-gq6.60", 3*time.Hour)
	syncedAt(t, tracker, "laptop", 45*time.Minute)

	clauses := nudgeReport(t, tracker, application.Nudge{Mayor: brokenMayor{}})

	if len(clauses) != 1 || clauses[0].Key != "host:laptop" {
		t.Fatalf("expected the stale host clause alone, got %+v", clauses)
	}
}

type brokenMayor struct{}

func (brokenMayor) MayorNeeds(context.Context, []application.StoryDetail) ([]application.PosternViewNeed, error) {
	return nil, context.DeadlineExceeded
}

// nudgeRigs is where the millwright rig is checked out in the transcript
// tests: the story's worktree, whose transcript is read, is beside it.
var nudgeRigs = map[string]string{"millwright": "/rigs/millwright"}

// transcriptWritten says the harness last wrote its record of the story's
// session ago before statusNow.
func transcriptWritten(transcripts *apptest.FakeTranscriptTail, id string, ago time.Duration) {
	transcripts.Written(application.WorktreeDir(nudgeRigs["millwright"], id), statusNow.Add(-ago))
}

// 2026-10-16: mw-5r3p30.245 alarmed 'in progress 147 min, no mail' while its
// transcript had moved within the minute (a long speech bake-off). A session
// whose transcript was written in the last 15 minutes is working, not quiet.
func TestNudgeSaysNothingOfALongStoryWhoseTranscriptIsLive(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.30", "A long bake-off, still talking", "vps")
	claim(t, tracker, "mw-gq6.30", 147*time.Minute)
	transcripts := apptest.NewFakeTranscriptTail()
	transcriptWritten(transcripts, "mw-gq6.30", time.Minute)

	clauses := nudgeReport(t, tracker, application.Nudge{Transcripts: transcripts, Rigs: nudgeRigs})

	if len(clauses) != 0 {
		t.Fatalf("expected no clause for a story whose transcript moved a minute ago, got %+v", clauses)
	}
}

func TestNudgeNamesALongStoryWhoseTranscriptHasGoneQuietAndSaysHowLong(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.30", "A long story, gone quiet", "vps")
	claim(t, tracker, "mw-gq6.30", 147*time.Minute)
	transcripts := apptest.NewFakeTranscriptTail()
	transcriptWritten(transcripts, "mw-gq6.30", 30*time.Minute)

	clauses := nudgeReport(t, tracker, application.Nudge{Transcripts: transcripts, Rigs: nudgeRigs})

	if len(clauses) != 1 || clauses[0].Key != "mw-gq6.30" {
		t.Fatalf("expected one clause keyed by the story, got %+v", clauses)
	}
	if want := "mw-gq6.30 in progress 147 min, no mail, transcript quiet 30 min"; clauses[0].Text != want {
		t.Fatalf("expected the clause to read %q, got %q", want, clauses[0].Text)
	}
}

func TestNudgeNamesATranscriptJustPastFifteenMinutes(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.30", "Quiet sixteen minutes", "vps")
	claim(t, tracker, "mw-gq6.30", 90*time.Minute)
	transcripts := apptest.NewFakeTranscriptTail()
	transcriptWritten(transcripts, "mw-gq6.30", 16*time.Minute)

	clauses := nudgeReport(t, tracker, application.Nudge{Transcripts: transcripts, Rigs: nudgeRigs})

	if len(clauses) != 1 || clauses[0].Text != "mw-gq6.30 in progress 90 min, no mail, transcript quiet 16 min" {
		t.Fatalf("expected the story named once its transcript is past 15 minutes quiet, got %+v", clauses)
	}
}

func TestNudgeSaysWhenALongStoryHasNoTranscriptAtAll(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.30", "A session the harness never recorded", "vps")
	claim(t, tracker, "mw-gq6.30", 73*time.Minute)

	clauses := nudgeReport(t, tracker, application.Nudge{Transcripts: apptest.NewFakeTranscriptTail(), Rigs: nudgeRigs})

	if len(clauses) != 1 || clauses[0].Text != "mw-gq6.30 in progress 73 min, no mail, no transcript" {
		t.Fatalf("expected the story named with no transcript, got %+v", clauses)
	}
}

func TestNudgeJudgesByMailAloneWhereTheRigIsNotCheckedOutHere(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.30", "A rig this host has no checkout of", "vps")
	claim(t, tracker, "mw-gq6.30", 73*time.Minute)
	transcripts := apptest.NewFakeTranscriptTail()
	transcriptWritten(transcripts, "mw-gq6.30", time.Minute)

	clauses := nudgeReport(t, tracker, application.Nudge{Transcripts: transcripts})

	if len(clauses) != 1 || clauses[0].Text != "mw-gq6.30 in progress 73 min, no mail" {
		t.Fatalf("expected the old clause where no transcript can be found, got %+v", clauses)
	}
}

// boxesDown is application.DownHosts over the names it holds.
type boxesDown []string

func (d boxesDown) Down(_ context.Context, host string) (bool, error) {
	return slices.Contains(d, host), nil
}

// A cloud box that mw cloud (or the pause) brought down still holds the claims
// of its stories until a resume gives them back, and its sync note stops: that
// is no quiet host (mw-gq6.851).
func TestNudgeSkipsABoxThatWasBroughtDownButNamesALiveOne(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.30", "On the box brought down", "cloud1")
	claim(t, tracker, "mw-gq6.30", 3*time.Hour)
	syncedAt(t, tracker, "cloud1", 38*time.Minute)
	storyOn(t, tracker, "mw-gq6.31", "On the box still up", "cloud2")
	claim(t, tracker, "mw-gq6.31", 3*time.Hour)
	syncedAt(t, tracker, "cloud2", 41*time.Minute)

	clauses := nudgeReport(t, tracker, application.Nudge{Down: boxesDown{"cloud1"}})

	if len(clauses) != 1 || clauses[0].Key != "host:cloud2" || clauses[0].Text != "cloud2 last synced 41 min ago" {
		t.Fatalf("expected only the clause for the live box, got %+v", clauses)
	}
}

// mw-6ww.163.1: a retired host holding a claim is gone, not quiet: the alarm
// that mails the Mayor each minute does not name it.
func TestNudgeSaysNothingOfARetiredHostHoldingAClaim(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.30", "Left on the desktop", "desktop")
	claim(t, tracker, "mw-gq6.30", 3*time.Hour)
	syncedAt(t, tracker, "desktop", 3*time.Hour)

	if clauses := nudgeReport(t, tracker, application.Nudge{}); len(clauses) != 1 || clauses[0].Key != "host:desktop" {
		t.Fatalf("expected the desktop named while it is not retired, got %+v", clauses)
	}
	if clauses := nudgeReport(t, tracker, application.Nudge{Retired: []string{"desktop"}}); len(clauses) != 0 {
		t.Fatalf("expected nothing of a retired host, got %+v", clauses)
	}
}

func TestNudgeNamesARigUnderItsFeatureFloor(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)

	clauses := nudgeReport(t, tracker, application.Nudge{FeatureFloor: map[string]int{"lampas": 2}})

	if len(clauses) != 1 || clauses[0].Key != "floor:lampas" {
		t.Fatalf("expected one clause keyed floor:lampas, got %+v", clauses)
	}
	if want := "feature floor: lampas: 0 features ready, floor 2: carve or release before a fix"; clauses[0].Text != want {
		t.Fatalf("expected the clause to read %q, got %q", want, clauses[0].Text)
	}
}

// 2026-11-22: mw-zbgo4ep.13 alarmed 'in progress 342 min, transcript quiet 214
// min' minutes after the desktop's batch landed it, while the laptop that held
// its claim had not yet closed it. A story whose run is recorded landed waits
// for its holder's close-out tick and has no session to be quiet; one still
// running is named.
func TestNudgeSaysNothingOfAStoryWhoseRunLandedAndNamesOneStillRunning(t *testing.T) {
	for _, tc := range []struct {
		run   string
		named bool
	}{
		{application.RunLanded, false},
		{application.RunRunning, true},
	} {
		t.Run(tc.run, func(t *testing.T) {
			tracker := aTrackerPathedToVPS(t)
			storyOn(t, tracker, "mw-gq6.30", "A story whose batch landed it", "vps")
			claim(t, tracker, "mw-gq6.30", 342*time.Minute)
			if err := tracker.SetStoryState(context.Background(), "mw-gq6.30", application.RunState, tc.run, "recorded"); err != nil {
				t.Fatalf("recording the run state: %v", err)
			}
			transcripts := apptest.NewFakeTranscriptTail()
			transcriptWritten(transcripts, "mw-gq6.30", 214*time.Minute)

			clauses := nudgeReport(t, tracker, application.Nudge{Transcripts: transcripts, Rigs: nudgeRigs})

			if tc.named && (len(clauses) != 1 || clauses[0].Key != "mw-gq6.30") {
				t.Fatalf("expected one clause for a story with run=%s, got %+v", tc.run, clauses)
			}
			if !tc.named && len(clauses) != 0 {
				t.Fatalf("expected no clause for a story with run=%s, got %+v", tc.run, clauses)
			}
		})
	}
}

// partRunFiles is the run directory of stories, as Nudge reads a part's run
// record: names and contents by story, and the pids that are alive.
type partRunFiles struct {
	files map[string]map[string]string
	live  map[int]bool
	reads int
}

func newPartRunFiles() *partRunFiles {
	return &partRunFiles{files: map[string]map[string]string{}, live: map[int]bool{}}
}

func (p *partRunFiles) put(story, name, text string) {
	if p.files[story] == nil {
		p.files[story] = map[string]string{}
	}
	p.files[story][name] = text
}

func (p *partRunFiles) RunFiles(_ context.Context, story string) ([]string, error) {
	var names []string
	for name := range p.files[story] {
		names = append(names, name)
	}
	return names, nil
}

func (p *partRunFiles) ReadRunFile(_ context.Context, story, name string) (string, error) {
	p.reads++
	text, ok := p.files[story][name]
	if !ok {
		return "", os.ErrNotExist
	}
	return text, nil
}

func (p *partRunFiles) Alive(pid int) bool { return p.live[pid] }

const partRecordOf4242 = "pid 4242\nstarted 2026-12-22T22:21:00Z\n"

// 2026-12-22: mw-u2w5klk.349.314 was called 'transcript quiet 16 min' while its
// session waited inside mw check --part 5, a call that writes nothing to the
// transcript for as long as the part runs.
func TestNudgeSaysNothingOfAStoryWhoseCheckPartIsRunning(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.30", "Waiting in a long part", "vps")
	claim(t, tracker, "mw-gq6.30", 68*time.Minute)
	transcripts := apptest.NewFakeTranscriptTail()
	transcriptWritten(transcripts, "mw-gq6.30", 16*time.Minute)
	runs := newPartRunFiles()
	runs.put("mw-gq6.30", application.CheckPartRunFileName(1, 5), partRecordOf4242)
	runs.live[4242] = true

	clauses := nudgeReport(t, tracker, application.Nudge{Transcripts: transcripts, Rigs: nudgeRigs, PartRuns: runs, PartAlive: runs.Alive})

	if len(clauses) != 0 {
		t.Fatalf("expected no clause for a story whose check part runs, got %+v", clauses)
	}
}

func TestNudgeNamesAStoryWhoseCheckPartRecordNamesADeadProcessOrNone(t *testing.T) {
	for name, record := range map[string]string{
		"a dead process": partRecordOf4242,
		"a told record":  "told\n",
		"no record":      "",
	} {
		t.Run(name, func(t *testing.T) {
			tracker := aTrackerPathedToVPS(t)
			storyOn(t, tracker, "mw-gq6.30", "Quiet after a part", "vps")
			claim(t, tracker, "mw-gq6.30", 68*time.Minute)
			transcripts := apptest.NewFakeTranscriptTail()
			transcriptWritten(transcripts, "mw-gq6.30", 16*time.Minute)
			runs := newPartRunFiles()
			if record != "" {
				runs.put("mw-gq6.30", application.CheckPartRunFileName(1, 5), record)
			}

			clauses := nudgeReport(t, tracker, application.Nudge{Transcripts: transcripts, Rigs: nudgeRigs, PartRuns: runs, PartAlive: runs.Alive})

			if len(clauses) != 1 || clauses[0].Text != "mw-gq6.30 in progress 68 min, no mail, transcript quiet 16 min" {
				t.Fatalf("expected the story named as quiet, got %+v", clauses)
			}
		})
	}
}

func TestNudgeNamesAStoryWhoseLiveCheckPartIsOfAnEarlierAttempt(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.30", "On its second attempt", "vps")
	claim(t, tracker, "mw-gq6.30", 68*time.Minute)
	if err := tracker.SetStoryMetadata(context.Background(), "mw-gq6.30", map[string]string{application.AttemptsField: "2"}); err != nil {
		t.Fatalf("recording the attempts: %v", err)
	}
	transcripts := apptest.NewFakeTranscriptTail()
	transcriptWritten(transcripts, "mw-gq6.30", 16*time.Minute)
	runs := newPartRunFiles()
	runs.put("mw-gq6.30", application.CheckPartRunFileName(1, 5), partRecordOf4242)
	runs.live[4242] = true

	clauses := nudgeReport(t, tracker, application.Nudge{Transcripts: transcripts, Rigs: nudgeRigs, PartRuns: runs, PartAlive: runs.Alive})

	if len(clauses) != 1 || clauses[0].Text != "mw-gq6.30 in progress 68 min, no mail, transcript quiet 16 min" {
		t.Fatalf("expected an earlier attempt's part to hide nothing, got %+v", clauses)
	}
}

// countingTracker counts the reads the alarm makes of the tracker per story.
type countingTracker struct {
	application.WorkTracker
	workInHand, storyStates int
}

func (c *countingTracker) WorkInHand(ctx context.Context) (application.WorkInHand, error) {
	c.workInHand++
	return c.WorkTracker.WorkInHand(ctx)
}

func (c *countingTracker) StoryState(ctx context.Context, id, dimension string) (string, error) {
	c.storyStates++
	return c.WorkTracker.StoryState(ctx, id, dimension)
}

// A part's record is a file read: the alarm makes no bd call more for it than
// without one (mw-gq6.613).
func TestNudgeReadsAPartRecordWithoutAnotherBdCall(t *testing.T) {
	calls := func(runs *partRunFiles) (int, int) {
		tracker := aTrackerPathedToVPS(t)
		storyOn(t, tracker, "mw-gq6.30", "Waiting in a long part", "vps")
		claim(t, tracker, "mw-gq6.30", 68*time.Minute)
		transcripts := apptest.NewFakeTranscriptTail()
		transcriptWritten(transcripts, "mw-gq6.30", 16*time.Minute)
		counted := &countingTracker{WorkTracker: tracker}
		n := application.Nudge{Tracker: counted, Notes: tracker, Host: "vps", Transcripts: transcripts, Rigs: nudgeRigs, PartRuns: runs, PartAlive: runs.Alive,
			Wait: noPause, Now: func() time.Time { return statusNow }}
		if _, err := n.Run(context.Background()); err != nil {
			t.Fatalf("reading the quiet alarm: %v", err)
		}
		return counted.workInHand, counted.storyStates
	}
	none := newPartRunFiles()
	dead := newPartRunFiles()
	dead.put("mw-gq6.30", application.CheckPartRunFileName(1, 5), partRecordOf4242)
	live := newPartRunFiles()
	live.put("mw-gq6.30", application.CheckPartRunFileName(1, 5), partRecordOf4242)
	live.live[4242] = true
	baseW, baseS := calls(none)
	if w, s := calls(dead); w != baseW || s != baseS {
		t.Fatalf("expected a dead part's record to cost no call, got %d and %d against %d and %d", w, s, baseW, baseS)
	}
	if w, s := calls(live); w > baseW || s > baseS {
		t.Fatalf("expected a live part's record to cost no call, got %d and %d against %d and %d", w, s, baseW, baseS)
	}
}

// specsRecordAt is a specs .run record of pid 4242 begun ago before statusNow.
func specsRecordAt(ago time.Duration) string {
	return "pid 4242\nstarted " + statusNow.Add(-ago).UTC().Format(time.RFC3339) + "\n"
}

// inSpecs is a story claimed 503 min ago whose transcript has been quiet 19 min.
func inSpecs(t *testing.T) (*apptest.FakeTracker, *apptest.FakeTranscriptTail) {
	t.Helper()
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.30", "Waiting in the changed specs", "vps")
	claim(t, tracker, "mw-gq6.30", 503*time.Minute)
	transcripts := apptest.NewFakeTranscriptTail()
	transcriptWritten(transcripts, "mw-gq6.30", 19*time.Minute)
	return tracker, transcripts
}

// 2026-12-23 09:37Z: mw-u2w5klk.974 was called 'transcript quiet 19 min' while its
// session waited inside mw check, whose changed-specs worker was alive and waiting
// for the merge slot.
func TestNudgeSaysNothingOfAStoryWhoseCheckSpecsAreRunning(t *testing.T) {
	tracker, transcripts := inSpecs(t)
	runs := newPartRunFiles()
	runs.put("mw-gq6.30", application.CheckSpecsRunFileName(1), specsRecordAt(19*time.Minute))
	runs.live[4242] = true

	clauses := nudgeReport(t, tracker, application.Nudge{Transcripts: transcripts, Rigs: nudgeRigs, PartRuns: runs, PartAlive: runs.Alive})

	if len(clauses) != 0 {
		t.Fatalf("expected no clause for a story whose changed specs run, got %+v", clauses)
	}
}

func TestNudgeNamesAStoryWhoseCheckSpecsRecordHidesNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		attempt int
		record  string
		alive   bool
	}{
		"a dead process":              {1, specsRecordAt(19 * time.Minute), false},
		"an earlier attempt's":        {2, specsRecordAt(19 * time.Minute), true},
		"begun over 2 hours ago":      {1, specsRecordAt(2*time.Hour + time.Minute), true},
		"begun 2 hours ago exactly":   {1, specsRecordAt(2 * time.Hour), true},
		"a start that cannot be read": {1, "pid 4242\nstarted yesterday\n", true},
		"no start":                    {1, "pid 4242\n", true},
		"a told record":               {1, "told\n", true},
	} {
		t.Run(name, func(t *testing.T) {
			tracker, transcripts := inSpecs(t)
			if tc.attempt > 1 {
				if err := tracker.SetStoryMetadata(context.Background(), "mw-gq6.30", map[string]string{application.AttemptsField: "2"}); err != nil {
					t.Fatalf("recording the attempts: %v", err)
				}
			}
			runs := newPartRunFiles()
			runs.put("mw-gq6.30", application.CheckSpecsRunFileName(1), tc.record)
			runs.live[4242] = tc.alive

			clauses := nudgeReport(t, tracker, application.Nudge{Transcripts: transcripts, Rigs: nudgeRigs, PartRuns: runs, PartAlive: runs.Alive})

			if len(clauses) != 1 || clauses[0].Text != "mw-gq6.30 in progress 503 min, no mail, transcript quiet 19 min" {
				t.Fatalf("expected the story named as quiet, got %+v", clauses)
			}
		})
	}
}

// The specs' record is a file read too: no bd call more for it (mw-gq6.2130).
func TestNudgeReadsASpecsRecordWithoutAnotherBdCall(t *testing.T) {
	calls := func(runs *partRunFiles) (int, int, int) {
		tracker, transcripts := inSpecs(t)
		counted := &countingTracker{WorkTracker: tracker}
		n := application.Nudge{Tracker: counted, Notes: tracker, Host: "vps", Transcripts: transcripts, Rigs: nudgeRigs, PartRuns: runs, PartAlive: runs.Alive,
			Wait: noPause, Now: func() time.Time { return statusNow }}
		if _, err := n.Run(context.Background()); err != nil {
			t.Fatalf("reading the quiet alarm: %v", err)
		}
		return counted.workInHand, counted.storyStates, runs.reads
	}
	baseW, baseS, _ := calls(newPartRunFiles())
	for name, alive := range map[string]bool{"dead": false, "live": true} {
		runs := newPartRunFiles()
		runs.put("mw-gq6.30", application.CheckSpecsRunFileName(1), specsRecordAt(19*time.Minute))
		runs.live[4242] = alive
		w, s, reads := calls(runs)
		if reads == 0 {
			t.Fatalf("expected the %s specs record to be read", name)
		}
		if w > baseW || s > baseS {
			t.Fatalf("expected a %s specs record to cost no call, got %d and %d against %d and %d", name, w, s, baseW, baseS)
		}
	}
}

// mw-gq6.2140: a session waiting inside mw check on the whole check's gate worker
// writes nothing to its transcript, and was called quiet.
func TestNudgeSaysNothingOfAStoryWhoseCheckGateIsRunning(t *testing.T) {
	tracker, transcripts := inSpecs(t)
	runs := newPartRunFiles()
	runs.put("mw-gq6.30", application.CheckGateRunFileName(1), specsRecordAt(19*time.Minute))
	runs.live[4242] = true

	clauses := nudgeReport(t, tracker, application.Nudge{Transcripts: transcripts, Rigs: nudgeRigs, PartRuns: runs, PartAlive: runs.Alive})

	if len(clauses) != 0 {
		t.Fatalf("expected no clause for a story whose check gate runs, got %+v", clauses)
	}
}

func TestNudgeNamesAStoryWhoseCheckGateRecordHidesNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		attempt int
		record  string
		alive   bool
	}{
		"a dead process":         {1, specsRecordAt(19 * time.Minute), false},
		"an earlier attempt's":   {2, specsRecordAt(19 * time.Minute), true},
		"begun over 2 hours ago": {1, specsRecordAt(2*time.Hour + time.Minute), true},
		"no start":               {1, "pid 4242\n", true},
		"a told record":          {1, "told\n", true},
	} {
		t.Run(name, func(t *testing.T) {
			tracker, transcripts := inSpecs(t)
			if tc.attempt > 1 {
				if err := tracker.SetStoryMetadata(context.Background(), "mw-gq6.30", map[string]string{application.AttemptsField: "2"}); err != nil {
					t.Fatalf("recording the attempts: %v", err)
				}
			}
			runs := newPartRunFiles()
			runs.put("mw-gq6.30", application.CheckGateRunFileName(1), tc.record)
			runs.live[4242] = tc.alive

			clauses := nudgeReport(t, tracker, application.Nudge{Transcripts: transcripts, Rigs: nudgeRigs, PartRuns: runs, PartAlive: runs.Alive})

			if len(clauses) != 1 || clauses[0].Text != "mw-gq6.30 in progress 503 min, no mail, transcript quiet 19 min" {
				t.Fatalf("expected the story named as quiet, got %+v", clauses)
			}
		})
	}
}

// noPause is Nudge.Wait for a test with nothing to happen between the two looks.
func noPause(context.Context, time.Duration) error { return nil }

// aBetweenLooks is a Nudge.Wait that does what happens between the alarm's two
// looks, and counts how often the alarm waited and for how long.
type aBetweenLooks struct {
	happens func()
	waits   []time.Duration
	err     error
}

func (b *aBetweenLooks) wait(_ context.Context, d time.Duration) error {
	b.waits = append(b.waits, d)
	if b.happens != nil {
		b.happens()
	}
	return b.err
}

// 2026-12-26 16:16Z: mw-u2w5klk.349.475 was called 'in progress 79 min, no mail,
// transcript quiet 16 min' in the second between the end of its mw check --part 5,
// which ran over 16 minutes, and the next line of its transcript: the part's
// process was gone and the transcript not yet written.
func TestNudgeSaysNothingOfAStoryWhoseTranscriptIsWrittenBeforeTheSecondLook(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.30", "A part just ended", "vps")
	claim(t, tracker, "mw-gq6.30", 79*time.Minute)
	transcripts := apptest.NewFakeTranscriptTail()
	transcriptWritten(transcripts, "mw-gq6.30", 16*time.Minute)
	runs := newPartRunFiles()
	runs.put("mw-gq6.30", application.CheckPartRunFileName(1, 5), partRecordOf4242)
	between := &aBetweenLooks{happens: func() { transcriptWritten(transcripts, "mw-gq6.30", 0) }}

	clauses := nudgeReport(t, tracker, application.Nudge{Transcripts: transcripts, Rigs: nudgeRigs, PartRuns: runs, PartAlive: runs.Alive, Wait: between.wait})

	if len(clauses) != 0 {
		t.Fatalf("expected no clause for a story whose transcript is written by the second look, got %+v", clauses)
	}
}

func TestNudgeSaysNothingOfAStoryWithALiveProcessAtTheSecondLook(t *testing.T) {
	for name, tc := range map[string]struct{ file, record string }{
		"a check part":      {application.CheckPartRunFileName(1, 5), partRecordOf4242},
		"the changed specs": {application.CheckSpecsRunFileName(1), specsRecordAt(0)},
		"the gate":          {application.CheckGateRunFileName(1), specsRecordAt(0)},
	} {
		t.Run(name, func(t *testing.T) {
			tracker, transcripts := inSpecs(t)
			runs := newPartRunFiles()
			between := &aBetweenLooks{happens: func() {
				runs.put("mw-gq6.30", tc.file, tc.record)
				runs.live[4242] = true
			}}

			clauses := nudgeReport(t, tracker, application.Nudge{Transcripts: transcripts, Rigs: nudgeRigs, PartRuns: runs, PartAlive: runs.Alive, Wait: between.wait})

			if len(clauses) != 0 {
				t.Fatalf("expected no clause for a story with %s live at the second look, got %+v", name, clauses)
			}
		})
	}
}

func TestNudgeNamesStoriesQuietAtBothLooksAfterOneWait(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	transcripts := apptest.NewFakeTranscriptTail()
	for _, id := range []string{"mw-gq6.30", "mw-gq6.31"} {
		storyOn(t, tracker, id, "Quiet at both looks", "vps")
		claim(t, tracker, id, 79*time.Minute)
		transcriptWritten(transcripts, id, 16*time.Minute)
	}
	between := &aBetweenLooks{}

	clauses := nudgeReport(t, tracker, application.Nudge{Transcripts: transcripts, Rigs: nudgeRigs, Wait: between.wait})

	got := map[string]string{}
	for _, c := range clauses {
		got[c.Key] = c.Text
	}
	for _, id := range []string{"mw-gq6.30", "mw-gq6.31"} {
		if want := id + " in progress 79 min, no mail, transcript quiet 16 min"; len(clauses) != 2 || got[id] != want {
			t.Fatalf("expected both stories named, one reading %q, got %+v", want, clauses)
		}
	}
	if len(between.waits) != 1 || between.waits[0] != application.SecondLookAfter {
		t.Fatalf("expected one wait of %s, got %v", application.SecondLookAfter, between.waits)
	}
}

func TestNudgeDoesNotWaitWhenNoStoryIsAboutToBeNamed(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.30", "Talking", "vps")
	claim(t, tracker, "mw-gq6.30", 79*time.Minute)
	transcripts := apptest.NewFakeTranscriptTail()
	transcriptWritten(transcripts, "mw-gq6.30", time.Minute)
	between := &aBetweenLooks{}

	nudgeReport(t, tracker, application.Nudge{Transcripts: transcripts, Rigs: nudgeRigs, Wait: between.wait})

	if len(between.waits) != 0 {
		t.Fatalf("expected no wait, got %v", between.waits)
	}
}

// A wait cut short by the context has given the session no time to write: what
// the first look saw is what the alarm says.
func TestNudgeKeepsTheFirstLookWhenTheWaitEndsEarly(t *testing.T) {
	tracker := aTrackerPathedToVPS(t)
	storyOn(t, tracker, "mw-gq6.30", "Quiet", "vps")
	claim(t, tracker, "mw-gq6.30", 79*time.Minute)
	transcripts := apptest.NewFakeTranscriptTail()
	transcriptWritten(transcripts, "mw-gq6.30", 16*time.Minute)
	between := &aBetweenLooks{err: context.Canceled, happens: func() { transcriptWritten(transcripts, "mw-gq6.30", 0) }}

	clauses := nudgeReport(t, tracker, application.Nudge{Transcripts: transcripts, Rigs: nudgeRigs, Wait: between.wait})

	if len(clauses) != 1 || clauses[0].Text != "mw-gq6.30 in progress 79 min, no mail, transcript quiet 16 min" {
		t.Fatalf("expected the first look to stand, got %+v", clauses)
	}
}
