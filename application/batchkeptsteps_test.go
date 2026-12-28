package application_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// mw-gq6.2359: a batch's owed record written again while the records could not
// be read lost its list of the steps done, and a step whose own read failed was
// lost for good.

// faultyOwed is close-out marks whose next read of the owed records, or next
// write of one, fails once when armed.
type faultyOwed struct {
	*apptest.FakeCloseOutMarks
	failRead, failWrite bool
}

func (f *faultyOwed) Owed(ctx context.Context) (map[string]string, error) {
	if f.failRead {
		f.failRead = false
		return nil, errors.New("the records are out of reach")
	}
	return f.FakeCloseOutMarks.Owed(ctx)
}

func (f *faultyOwed) Owe(ctx context.Context, story, record string) error {
	if f.failWrite {
		f.failWrite = false
		return errors.New("the disk is full")
	}
	return f.FakeCloseOutMarks.Owe(ctx, story, record)
}

// keptRecord is what the tests read of an owed record.
type keptRecord struct {
	Sent   bool `json:"sent"`
	Report struct {
		TesterFiled string
		Notes       []string
	} `json:"report"`
	After *struct {
		Done []string `json:"done"`
	} `json:"after"`
}

// landArmed lands the batch of s with fault armed as the tail reaches the step
// armAt, up to the step endAt, where mw land's process ends.
func (s *aBatchThatLands) landArmed(t *testing.T, fault func(*faultyOwed), armAt, endAt string) {
	t.Helper()
	marks := &faultyOwed{FakeCloseOutMarks: s.marks}
	s.batch.land.Next.CloseOuts = marks
	s.batch.land.Next = s.batch.land.Next.WithTailTrace(func(step string) {
		if strings.HasPrefix(step, endAt) {
			panic(processGone)
		}
		if strings.HasPrefix(step, armAt) {
			fault(marks)
		}
	})
	func() {
		defer func() {
			if got := recover(); got != processGone {
				panic(got)
			}
		}()
		s.land(t)
		t.Fatal("expected mw land to end at " + endAt)
	}()
}

func (s *aBatchThatLands) keptRecord(t *testing.T, id string) keptRecord {
	t.Helper()
	owed, err := s.marks.Owed(context.Background())
	mustDo(t, err)
	var record keptRecord
	mustDo(t, json.Unmarshal([]byte(owed[id]), &record))
	if record.After == nil {
		t.Fatalf("expected the record of %s to keep the steps of its batch, got %s", id, owed[id])
	}
	return record
}

func (r keptRecord) expectDone(t *testing.T, steps ...string) {
	t.Helper()
	for _, step := range steps {
		if n := len(slices.DeleteFunc(slices.Clone(r.After.Done), func(done string) bool { return done != step })); n != 1 {
			t.Errorf("expected %q done once on the record, got %v", step, r.After.Done)
		}
	}
}

func unreadable(f *faultyOwed) { f.failRead = true }
func unwritable(f *faultyOwed) { f.failWrite = true }

func TestABatchRecordRewrittenWithUnreadableRecordsKeepsItsStepsDone(t *testing.T) {
	s, _ := newALateBatch(t)

	// The one read of the records in this step is that of the rewrite after the mail.
	s.landArmed(t, unreadable, "mail the Mayor mw-e.1", "release the paced lists")

	record := s.keptRecord(t, "mw-e.1")
	if !record.Sent {
		t.Error("expected the record to say the mail has gone")
	}
	record.expectDone(t, "spring the Tester", "run the after-landing command", "stage the backend")
}

func TestABatchStepDoneWithUnreadableRecordsIsOnTheNextWrite(t *testing.T) {
	for name, fault := range map[string]func(*faultyOwed){
		"its own read fails":  unreadable,
		"its own write fails": unwritable,
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := newALateBatch(t)

			s.landArmed(t, fault, "spring the Tester mw-e.2", "mail the Mayor")

			record := s.keptRecord(t, "mw-e.2")
			record.expectDone(t, "spring the Tester", "run the after-landing command")
			if record.Report.TesterFiled == "" {
				t.Error("expected the record to name the Tester story the step filed")
			}
			s.processGoneNow(t)
			s.dispatch(t)
			if got := s.testersOf(t); got["mw-e.1"] != 1 || got["mw-e.2"] != 1 {
				t.Errorf("expected one Tester story for each story, got %v", got)
			}
		})
	}
}

// The sweep: a story's note whose own read of the records failed.
func TestABatchStorysNoteWithUnreadableRecordsIsOnTheNextWrite(t *testing.T) {
	s := newABatchThatLands(t)
	for id := range batchFindings {
		mustDo(t, s.batch.tracker.SetStoryMetadata(context.Background(), id,
			map[string]string{"molecule": "mw-mol-" + id}))
	}
	s.batch.land.Next.Tracker = noFormulaRead{s.batch.tracker}

	s.landArmed(t, unreadable, "close the formula mw-e.1", "mail the Mayor")

	said := strings.Join(s.keptRecord(t, "mw-e.1").Report.Notes, "\n")
	if got := strings.Count(said, "of mw-e.1 could not be closed: the formula is shut"); got != 1 {
		t.Errorf("expected the note on the record once, got %d in:\n%s", got, said)
	}
}
