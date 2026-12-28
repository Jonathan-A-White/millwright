package application_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// mw-gq6.2190: a mw land that ended after its batch closed its stories lost the
// batch's Tester stories and grist smoke, and the mail mw dispatch sent late said
// nothing of the steps that may not have run.

const (
	theCommandName = "the after-landing command"
	theStageName   = "the backend stage"
	theCheckName   = "the live check"
)

// smokesBegun is the SmokeApart that only keeps what it was asked to begin.
type smokesBegun struct{ asked []application.LandedSmoke }

func (s *smokesBegun) Begin(_ context.Context, smoke application.LandedSmoke) error {
	s.asked = append(s.asked, smoke)
	return nil
}

// downMailbox is a mailbox nothing can be sent to.
type downMailbox struct{ *apptest.FakeMailbox }

func (downMailbox) Send(context.Context, application.NewMessage) (string, error) {
	return "", errors.New("the mailbox is down")
}

// currentCheckout is a landing whose rig checkout holds what it landed, without
// which a batch smokes nothing.
type currentCheckout struct{ application.Landing }

func (currentCheckout) Advance(context.Context, string, string, string) (application.Advanced, error) {
	return application.Advanced{Level: true}, nil
}

// newALateBatch is a batch of two stories on a rig in the Tester trial, whose
// stories change grist, and the dispatch of the host that runs it.
func newALateBatch(t *testing.T) (*aBatchThatLands, *smokesBegun) {
	t.Helper()
	s, begun := newABatchThatLands(t), &smokesBegun{}
	for id, finding := range batchFindings {
		mustDo(t, s.batch.tracker.CommentOnStory(context.Background(), id, "Done.\n"+aBatchTesterSteps+
			"Found, not fixed:\n"+finding+". AC: go test ./a passes. Size: S. By design? no\nFor the rig memory: nothing"))
	}
	trial := application.TesterTrial{Rigs: []string{"millwright"}, Until: time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)}
	n := &s.batch.land.Next
	n.Tester, s.tick.Tester = trial, trial
	n.Landing = currentCheckout{n.Landing}
	n.Smoke = application.GristSmokeAfter{Touches: touchedAll{}, Smoke: smokeNeverMade{t},
		Apps: map[string]string{"millwright": "/rigs/millwright"}, Rigs: n.Rigs}
	s.batch.land.Apart, s.tick.Apart = begun, begun
	return s, begun
}

// smokeNeverMade fails the test: every smoke here is begun apart.
type smokeNeverMade struct{ t *testing.T }

func (s smokeNeverMade) Run(context.Context, string, string) (application.GristSmokeReport, error) {
	s.t.Error("expected the grist smoke begun apart, never made here")
	return application.GristSmokeReport{NoGrinds: true}, nil
}

// expectSaid wants each mail to name the steps of named and none of the others.
func expectSaid(t *testing.T, mails []application.Message, named ...string) {
	t.Helper()
	if len(mails) == 0 {
		t.Fatal("expected a late mail to read")
	}
	for _, mail := range mails {
		for _, step := range []string{theCommandName, theStageName, theCheckName} {
			if got, want := strings.Contains(mail.Body, step), slices.Contains(named, step); got != want {
				t.Errorf("expected %q named in the mail to be %v, got:\n%s", step, want, mail.Body)
			}
		}
		if len(named) == 0 && strings.Contains(mail.Body, "may not have run") {
			t.Errorf("expected no step said not to have run, got:\n%s", mail.Body)
		}
	}
}

func TestALateBatchMailSaysTheAfterLandingCommandMayNotHaveRun(t *testing.T) {
	t.Run("a batch that ends at its after-landing command", func(t *testing.T) {
		s, _ := newALateBatch(t)
		s.endingAt(t, "run the after-landing command")
		s.processGoneNow(t)

		s.dispatch(t)

		expectSaid(t, s.expectEachFiledAndMailedOnce(t), theCommandName, theStageName, theCheckName)
		s.expectNothingLeftOwed(t)
	})

	t.Run("a batch that ends at its mails has only the live check to run", func(t *testing.T) {
		s, _ := newALateBatch(t)
		s.endingBeforeTheMails(t)
		s.processGoneNow(t)

		s.dispatch(t)

		expectSaid(t, s.expectEachFiledAndMailedOnce(t), theCheckName)
	})

	// The mails have gone by then, so there is no late one to say it in.
	t.Run("a batch that ends at its live check says so in the tick's report", func(t *testing.T) {
		s, _ := newALateBatch(t)
		endingAtAnyStep(t, s, "check the live site")
		s.processGoneNow(t)

		report, err := s.tick.Run(context.Background())
		mustDo(t, err)

		said := strings.Join(report.Notes, "\n")
		if !strings.Contains(said, theCheckName) || strings.Contains(said, theStageName) {
			t.Errorf("expected the tick to say the live check alone may not have run, got:\n%s", said)
		}
		s.expectEachFiledAndMailedOnce(t)
		s.expectNothingLeftOwed(t)
	})

	// A story that could not be closed and whose mail could not go is still owed
	// its mail after the live check, the last of the three.
	t.Run("a batch that ends after them", func(t *testing.T) {
		s, begun := newALateBatch(t)
		n := &s.batch.land.Next
		n.Tracker, n.Mailbox = refusesClose{s.batch.tracker}, downMailbox{s.mailbox}
		*n = n.WithTailTrace(func(step string) {
			if strings.HasPrefix(step, "make the grist smoke") {
				panic(processGone)
			}
		})
		func() {
			defer func() {
				if got := recover(); got != processGone {
					panic(got)
				}
			}()
			s.land(t)
			t.Fatal("expected mw land to end at its grist smoke")
		}()
		s.processGoneNow(t)
		for id := range batchFindings {
			mustDo(t, s.batch.tracker.CloseStory(context.Background(), id, "closed by hand"))
		}

		s.dispatch(t)

		expectSaid(t, s.expectEachFiledAndMailedOnce(t))
		if len(begun.asked) != 1 {
			t.Errorf("expected the smoke the batch never made begun once, got %+v", begun.asked)
		}
		s.expectNothingLeftOwed(t)
	})
}

// testersOf counts the Tester stories filed for each landed story of the batch.
func (s *aBatchThatLands) testersOf(t *testing.T) map[string]int {
	t.Helper()
	filed := map[string]int{}
	for _, id := range s.batch.tracker.Stories() {
		detail, err := s.batch.tracker.ShowStory(context.Background(), id)
		mustDo(t, err)
		if !slices.Contains(detail.Labels, application.LabelTester) {
			continue
		}
		for landed := range batchFindings {
			if strings.HasPrefix(detail.Description, application.TesterLandedLine+landed+" ") {
				filed[landed]++
				if !strings.Contains(detail.Description, "at batchcom") {
					t.Errorf("expected the Tester to drive the batch's commit, got %s", detail.Description)
				}
			}
		}
	}
	return filed
}

func TestALateFinishSpringsTheTester(t *testing.T) {
	expectOneEach := func(t *testing.T, s *aBatchThatLands) {
		t.Helper()
		if got := s.testersOf(t); got["mw-e.1"] != 1 || got["mw-e.2"] != 1 || len(got) != 2 {
			t.Errorf("expected one Tester story for each story, got %v", got)
		}
	}
	for name, at := range map[string]string{
		"the batch had filed neither": "spring the Tester mw-e.2",
		"the batch had filed both":    "mail the Mayor",
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := newALateBatch(t)
			s.endingAt(t, at)
			before := s.testersOf(t)
			s.processGoneNow(t)

			s.dispatch(t)
			s.dispatch(t)

			expectOneEach(t, s)
			want := 2
			if at == "spring the Tester mw-e.2" {
				want = 1 // mw-e.1's was filed before the batch ended
			}
			if len(before) != want {
				t.Fatalf("expected %d Tester stories filed by the batch, got %v", want, before)
			}
			for _, mail := range s.landedMails(t) {
				if !strings.Contains(mail.Body, "  tester  ") {
					t.Errorf("expected the late mail to name the Tester story, got:\n%s", mail.Body)
				}
			}
		})
	}

	t.Run("a tick whose mail cannot go does not file a second", func(t *testing.T) {
		s, _ := newALateBatch(t)
		s.endingAt(t, "spring the Tester mw-e.2")
		s.processGoneNow(t)
		s.tick.Mailbox = downMailbox{s.mailbox}
		s.dispatch(t)
		s.tick.Mailbox = s.mailbox

		s.dispatch(t)
		s.dispatch(t)

		expectOneEach(t, s)
		s.expectEachFiledAndMailedOnce(t)
		s.expectNothingLeftOwed(t)
	})
}

func TestABatchThatEndsBeforeItsSmokeStillHasItMade(t *testing.T) {
	expectOne := func(t *testing.T, begun *smokesBegun) {
		t.Helper()
		if len(begun.asked) != 1 {
			t.Fatalf("expected one grist smoke begun for the batch, got %+v", begun.asked)
		}
		got := begun.asked[0]
		if got.Rig != "millwright" || got.Number != 7 || got.Target != "main" || got.Commit != "batchcommit1" ||
			got.Story != "mw-e.2" || strings.Join(got.Apps, ",") != "millwright" {
			t.Errorf("expected the smoke of batch 7 at its commit, got %+v", got)
		}
	}
	for _, at := range []string{"run the after-landing command", "mail the Mayor", "release the paced lists", "make the grist smoke"} {
		t.Run("a batch that ends at: "+at, func(t *testing.T) {
			s, begun := newALateBatch(t)
			endingAtAnyStep(t, s, at)
			if len(begun.asked) != 0 {
				t.Fatalf("expected no smoke begun by the batch, got %+v", begun.asked)
			}
			s.processGoneNow(t)

			s.dispatch(t)
			s.dispatch(t)

			expectOne(t, begun)
			s.expectEachFiledAndMailedOnce(t)
			s.expectNothingLeftOwed(t)
		})
	}

	t.Run("none when the batch had made it", func(t *testing.T) {
		s, begun := newALateBatch(t)
		s.land(t)
		s.dispatch(t)
		s.dispatch(t)

		expectOne(t, begun)
		s.expectNothingLeftOwed(t)
	})
}

// endingAtAnyStep is endingAt for a step that may come after the mails.
func endingAtAnyStep(t *testing.T, s *aBatchThatLands, at string) {
	t.Helper()
	s.batch.land.Next = s.batch.land.Next.WithTailTrace(func(step string) {
		if strings.HasPrefix(step, at) {
			panic(processGone)
		}
	})
	defer func() {
		if got := recover(); got != processGone {
			panic(got)
		}
	}()
	s.land(t)
	t.Fatal("expected mw land to end at " + at)
}

// mw-gq6.2190: a record an earlier mw wrote says nothing of the steps, so
// nothing is filed or smoked on a guess.
func TestALateFinishOfARecordWithNoStepsSaysTheyAreNotKnown(t *testing.T) {
	ctx := context.Background()
	s, begun := newALateBatch(t)
	s.endingAt(t, "spring the Tester mw-e.2")
	before := s.testersOf(t)
	s.processGoneNow(t)
	owed, err := s.marks.Owed(ctx)
	mustDo(t, err)
	for id, record := range owed {
		var fields map[string]any
		mustDo(t, json.Unmarshal([]byte(record), &fields))
		delete(fields, "after")
		old, err := json.Marshal(fields)
		mustDo(t, err)
		mustDo(t, s.marks.Owe(ctx, id, string(old)))
	}

	s.dispatch(t)
	s.dispatch(t)

	for _, mail := range s.expectEachFiledAndMailedOnce(t) {
		if !strings.Contains(mail.Body, "is not known") {
			t.Errorf("expected the mail to say the steps are not known, got:\n%s", mail.Body)
		}
	}
	if got := s.testersOf(t); len(got) != len(before) || len(begun.asked) != 0 {
		t.Errorf("expected nothing filed or smoked, got Testers %v and smokes %+v", got, begun.asked)
	}
	s.expectNothingLeftOwed(t)
}

// mw-gq6.2190, the sweep: a story dispatch finds landed already has its stage and
// live check named too.
func TestAStoryFoundLandedAlreadySaysTheStageAndTheLiveCheckMayNotHaveRun(t *testing.T) {
	s := newALandedStory(t)
	s.closeOutEndingAfterThePush(t)
	s.processGoneNow(t)
	s.leaseLapsed(t)

	s.dispatch(t)

	mails := s.landedMails(t)
	if len(mails) != 1 {
		t.Fatalf("expected one Landed mail, got %+v", mails)
	}
	for _, step := range []string{theCommandName, theStageName, theCheckName} {
		if !strings.Contains(mails[0].Body, step) {
			t.Errorf("expected the mail to name %q, got:\n%s", step, mails[0].Body)
		}
	}
}

// deployEnding is an after-landing command whose every run ends as ran says.
type deployEnding struct{ ran application.Ran }

func (d deployEnding) Command(string) string { return d.ran.Command }

func (d deployEnding) Run(context.Context, string, string) (application.Ran, error) {
	return d.ran, nil
}

// mw-gq6.2252: a batch's Landed mails took only the not-run head from the
// report of the steps taken once, so a command that ran and was stopped or
// failed, and a unit left on the old build, read as deployed.
func TestABatchMailSaysItsAfterLandingCommandFailed(t *testing.T) {
	const stuck = "mw-view-follow.service"
	for _, c := range []struct {
		name  string
		ran   application.Ran
		units map[string]error
		// head is what each mail starts with, and says what it holds besides.
		head string
		says []string
	}{
		{name: "stopped at the limit",
			ran:  application.Ran{Command: "make deploy", Status: -1, TimedOut: time.Minute},
			head: application.AfterLandingStoppedLine,
			says: []string{"after landing: make deploy: "}},
		// mw next's own mail has no head for this one: it says it in a note.
		{name: "failed",
			ran:  application.Ran{Command: "make deploy", Status: 2, Output: "no rule to make target"},
			head: "next on laptop: ",
			says: []string{"note    after landing: make deploy: ", "no rule to make target"}},
		{name: "a unit not restarted",
			ran:   application.Ran{Command: "make deploy"},
			units: map[string]error{stuck: errors.New("Job failed")},
			head:  application.UnitRestartFailedLine,
			says:  []string{stuck + " could not be restarted"}},
		{name: "all went well",
			ran:  application.Ran{Command: "make deploy"},
			head: "next on laptop: "},
	} {
		for _, late := range []bool{false, true} {
			name := c.name
			if late {
				name += ", mailed late"
			}
			t.Run(name, func(t *testing.T) {
				s := newABatchThatLands(t)
				n := &s.batch.land.Next
				n.Landing = currentCheckout{n.Landing}
				n.AfterLanding = deployEnding{c.ran}
				n.Units = &apptest.FakeUnitRestarter{Fails: c.units}
				if late {
					s.endingBeforeTheMails(t)
					s.processGoneNow(t)
					s.dispatch(t)
				} else {
					s.land(t)
				}

				for _, mail := range s.expectEachFiledAndMailedOnce(t) {
					if !strings.HasPrefix(mail.Body, c.head) {
						t.Errorf("expected the mail to start %q, got:\n%s", c.head, mail.Body)
					}
					for _, want := range c.says {
						if got := strings.Count(mail.Body, want); got != 1 {
							t.Errorf("expected %q said once, got %d in:\n%s", want, got, mail.Body)
						}
					}
					if c.says == nil && strings.Contains(mail.Body, "after landing: ") {
						t.Errorf("expected nothing said of the command, got:\n%s", mail.Body)
					}
				}
			})
		}
	}
}

// firstStoryChangedBackend is a backend whose build ends as fakeBuilds says and
// which only mw-e.1's branch changed.
type firstStoryChangedBackend struct{ *fakeBuilds }

func (f firstStoryChangedBackend) Changed(_ context.Context, _, _, branch, _ string) (bool, error) {
	return strings.HasSuffix(branch, "mw-e.1"), nil
}

// refusesTesterOf is a tracker that files no Tester story for the story it names.
type refusesTesterOf struct {
	*apptest.FakeTracker
	id string
}

func (r refusesTesterOf) CreateStory(ctx context.Context, story application.NewStory) (string, error) {
	if strings.HasPrefix(story.Description, application.TesterLandedLine+r.id+" ") {
		return "", errors.New("the tracker is locked")
	}
	return r.FakeTracker.CreateStory(ctx, story)
}

// mw-gq6.2277: a batch's Landed mail took nothing of the steps after its close,
// so a backend stage that failed and a Tester story not filed read as done.
func TestABatchMailSaysItsBackendStageFailed(t *testing.T) {
	const (
		stageFailed  = "was not staged (try 1 of "
		testerFailed = "no Tester story was filed for mw-e.2: the tracker is locked"
	)
	for _, failing := range []bool{true, false} {
		for _, late := range []bool{false, true} {
			name := "both went well"
			if failing {
				name = "both failed"
			}
			if late {
				name += ", mailed late"
			}
			t.Run(name, func(t *testing.T) {
				s, _ := newALateBatch(t)
				builds := &fakeBuilds{Changes: true}
				n := &s.batch.land.Next
				n.Backend = application.BackendStage{
					Rigs:     n.Rigs,
					Settings: map[string]application.BackendRig{"millwright": {Dir: "server", Stage: "/stage", Live: "/bin/mw"}},
					Builds:   firstStoryChangedBackend{builds},
					Home:     &apptest.FakeHomeFile{Text: "laptop 2026-10-01T05:00:00Z mayor\n"},
					Host:     "laptop",
					Tracker:  s.batch.tracker,
					Notes:    s.batch.tracker,
					Hands: application.HandsAdd{
						Tracker: s.batch.tracker, Notes: s.batch.tracker, Push: &apptest.FakePosternSender{},
						Now: func() time.Time { return handsNow },
					},
				}
				if failing {
					builds.BuildErr = errors.New("the compiler died")
					n.Tracker = refusesTesterOf{s.batch.tracker, "mw-e.2"}
				}
				if late {
					s.endingBeforeTheMails(t)
					s.processGoneNow(t)
					s.dispatch(t)
				} else {
					s.land(t)
				}

				for _, mail := range s.expectEachFiledAndMailedOnce(t) {
					want := map[string]int{stageFailed: 0, testerFailed: 0}
					if failing && strings.HasSuffix(mail.Subject, "mw-e.1") {
						want[stageFailed] = 1
					}
					if failing && strings.HasSuffix(mail.Subject, "mw-e.2") {
						want[testerFailed] = 1
					}
					for line, times := range want {
						if got := strings.Count(mail.Body, line); got != times {
							t.Errorf("expected %q said %d time(s) in %q, got %d in:\n%s", line, times, mail.Subject, got, mail.Body)
						}
					}
					if !failing && strings.Contains(mail.Body, "backend: ") {
						t.Errorf("expected nothing said of a stage that went well, got:\n%s", mail.Body)
					}
				}
			})
		}
	}
}

// shutLedger is a vault whose ledger takes no line.
type shutLedger struct{ *fakeVault }

func (shutLedger) AppendToLedger(context.Context, string, string) error {
	return errors.New("the disk is full")
}

// noLandedState is a tracker that records no story as landed.
type noLandedState struct{ *apptest.FakeTracker }

func (n noLandedState) SetStoryState(ctx context.Context, id, dimension, value, reason string) error {
	if value == application.RunLanded {
		return errors.New("the state is shut")
	}
	return n.FakeTracker.SetStoryState(ctx, id, dimension, value, reason)
}

// noFormulaRead is a tracker whose formulas cannot be read, so none is closed.
type noFormulaRead struct{ *apptest.FakeTracker }

func (noFormulaRead) OpenMolecule(context.Context, string) (application.Molecule, error) {
	return application.Molecule{}, errors.New("the formula is shut")
}

// expectEachMailSaysItsOwnNote lands the batch of s, or ends it before its
// mails and dispatches when late, and wants line, with the id of its story in
// place of {id}, said once in that story's Landed mail and in no other.
func expectEachMailSaysItsOwnNote(t *testing.T, s *aBatchThatLands, late bool, line string) {
	t.Helper()
	if late {
		s.endingBeforeTheMails(t)
		s.processGoneNow(t)
		s.dispatch(t)
	} else {
		s.land(t)
	}
	for _, mail := range s.expectEachFiledAndMailedOnce(t) {
		for id := range batchFindings {
			want := 0
			if strings.HasSuffix(mail.Subject, id) {
				want = 1
			}
			said := strings.ReplaceAll(line, "{id}", id)
			if got := strings.Count(mail.Body, said); got != want {
				t.Errorf("expected %q said %d time(s) in %q, got %d in:\n%s", said, want, mail.Subject, got, mail.Body)
			}
		}
	}
}

// mw-gq6.2314: a batch's Landed mail took none of the notes its story's steps
// added to the batch's report, so a ledger line not appended read as written.
func TestABatchMailSaysALedgerLineNotAppended(t *testing.T) {
	for name, late := range map[string]bool{"mailed by mw land": false, "mailed late": true} {
		t.Run(name, func(t *testing.T) {
			s := newABatchThatLands(t)
			n := &s.batch.land.Next
			n.Vault = shutLedger{n.Vault.(*fakeVault)}

			expectEachMailSaysItsOwnNote(t, s, late, "the line for {id} could not be appended to the builder seat's ledger: the disk is full")
		})
	}
}

// mw-gq6.2314, the sweep: the other notes of a story's steps.
func TestABatchMailSaysItsStepsNotes(t *testing.T) {
	for _, c := range []struct {
		name  string
		fails func(*testing.T, *aBatchThatLands)
		line  string
	}{
		{"a worktree not removed", func(_ *testing.T, s *aBatchThatLands) {
			s.batch.land.Next.Worktrees = &fakeWorktrees{RemoveErr: errors.New("it is busy")}
		}, "/{id} could not be taken away: it is busy"},
		{"a run state not written", func(_ *testing.T, s *aBatchThatLands) {
			s.batch.land.Next.Tracker = noLandedState{s.batch.tracker}
		}, "{id} could not be recorded as run=landed: the state is shut"},
		{"a formula not closed", func(t *testing.T, s *aBatchThatLands) {
			for id := range batchFindings {
				mustDo(t, s.batch.tracker.SetStoryMetadata(context.Background(), id,
					map[string]string{application.MoleculeField: "mw-mol-" + id}))
			}
			s.batch.land.Next.Tracker = noFormulaRead{s.batch.tracker}
		}, "of {id} could not be closed: the formula is shut"},
	} {
		for _, late := range []bool{false, true} {
			name := c.name
			if late {
				name += ", mailed late"
			}
			t.Run(name, func(t *testing.T) {
				s := newABatchThatLands(t)
				c.fails(t, s)

				expectEachMailSaysItsOwnNote(t, s, late, c.line)
			})
		}
	}
}

// mw-gq6.2314, the sweep: a batch commits each story's ledger line by itself,
// and notes one it could not on the batch's report.
func TestABatchMailSaysItsLedgerLineNotCommitted(t *testing.T) {
	const shut = "the index is locked"
	for name, late := range map[string]bool{"mailed by mw land": false, "mailed late": true} {
		t.Run(name, func(t *testing.T) {
			s := newABatchThatLands(t)
			s.batch.land.Next.Files = &apptest.FakeVaultFiles{CommitErr: errors.New(shut)}
			if late {
				s.endingBeforeTheMails(t)
				s.processGoneNow(t)
				s.dispatch(t)
			} else {
				s.land(t)
			}

			for _, mail := range s.expectEachFiledAndMailedOnce(t) {
				if got := strings.Count(mail.Body, shut); got != 1 {
					t.Errorf("expected the commit not made said once in %q, got %d in:\n%s", mail.Subject, got, mail.Body)
				}
			}
		})
	}
}

// shutCheckout is a landing whose rig checkout cannot be brought up.
type shutCheckout struct{ application.Landing }

func (shutCheckout) Advance(context.Context, string, string, string) (application.Advanced, error) {
	return application.Advanced{}, errors.New("git is shut")
}

// expectEachMailSaysOnce lands the batch of s, or ends it before its mails and
// dispatches when late, and wants line said once in each story's Landed mail and
// none of never in any.
func expectEachMailSaysOnce(t *testing.T, s *aBatchThatLands, late bool, line string, never ...string) {
	t.Helper()
	if late {
		s.endingBeforeTheMails(t)
		s.processGoneNow(t)
		s.dispatch(t)
	} else {
		s.land(t)
	}
	for _, mail := range s.expectEachFiledAndMailedOnce(t) {
		if got := strings.Count(mail.Body, line); got != 1 {
			t.Errorf("expected %q said once in %q, got %d in:\n%s", line, mail.Subject, got, mail.Body)
		}
		for _, unwanted := range never {
			if strings.Contains(mail.Body, unwanted) {
				t.Errorf("expected %q not said in %q, got:\n%s", unwanted, mail.Subject, mail.Body)
			}
		}
	}
}

// mw-gq6.2351: a batch's Landed mail took only the command's and the unit
// restart's failures from the steps taken once, so a checkout not brought up
// reached the batch's report alone.
func TestABatchMailSaysTheCheckoutWasNotBroughtUp(t *testing.T) {
	for name, late := range map[string]bool{"mailed by mw land": false, "mailed late": true} {
		t.Run(name, func(t *testing.T) {
			s := newABatchThatLands(t)
			n := &s.batch.land.Next
			n.Landing = shutCheckout{n.Landing}

			expectEachMailSaysOnce(t, s, late, "the rig checkout /rigs/millwright could not be brought up to main: git is shut")
		})
	}
}

// shutSlot is an after-landing lock that cannot be given back.
type shutSlot struct{}

func (shutSlot) Take(context.Context, string, string) (application.Holding, error) {
	return shutSlot{}, nil
}
func (shutSlot) Release(context.Context) error { return errors.New("the lock is stuck") }
func (shutSlot) HeldBy() string                { return "" }

// shutDeployed is marks that hold nothing and take nothing.
type shutDeployed struct{ application.BuiltMarks }

func (shutDeployed) Built(context.Context, string) (string, error) { return "", nil }
func (shutDeployed) MarkBuilt(context.Context, string, string) error {
	return errors.New("the mark is shut")
}

// shutNotes is a beads server no deploy claim or record can be written to.
type shutNotes struct{ application.SlotNotes }

func (shutNotes) Note(context.Context, string) (string, error) {
	return "", errors.New("the server is away")
}
func (shutNotes) SetNote(context.Context, string, string) error {
	return errors.New("the server is away")
}

// noAfterLandingLog is a vault that keeps no after-landing log.
type noAfterLandingLog struct{ *fakeVault }

func (v noAfterLandingLog) PutRunFile(ctx context.Context, id, name, contents string) (string, error) {
	if strings.HasPrefix(name, "after-landing") {
		return "", errors.New("the run is shut")
	}
	return v.fakeVault.PutRunFile(ctx, id, name, contents)
}

// noCommentSaying is a tracker that takes no comment holding words.
type noCommentSaying struct {
	*apptest.FakeTracker
	words string
}

func (n noCommentSaying) CommentOnStory(ctx context.Context, id, text string) error {
	if strings.Contains(text, n.words) {
		return errors.New("the comments are shut")
	}
	return n.FakeTracker.CommentOnStory(ctx, id, text)
}

// mw-gq6.2351, the sweep: the other failures the checkout's and the
// after-landing command's steps note.
func TestABatchMailSaysItsAfterLandingStepsFailures(t *testing.T) {
	const stale = "mw-view-follow.service"
	went := application.Ran{Command: "make deploy"}
	failed := application.Ran{Command: "make deploy", Status: 2}
	// Said of a command that went well, which no mail is to hold.
	successes := []string{"make deploy: ok", "note    restarted ", "ran systemctl", "read at "}
	for _, c := range []struct {
		name  string
		ran   application.Ran
		fails func(*testing.T, *aBatchThatLands)
		line  string
	}{
		{"the lock not given back", went, func(_ *testing.T, s *aBatchThatLands) {
			s.batch.land.Next.DeploySlot = shutSlot{}
		}, "the after-landing lock of millwright could not be given back: the lock is stuck"},
		{"the deployed mark not set", went, func(_ *testing.T, s *aBatchThatLands) {
			s.batch.land.Next.Deployed = shutDeployed{}
		}, "the deployed mark of millwright could not be set: the mark is shut"},
		{"the deploy claim skipped", went, func(_ *testing.T, s *aBatchThatLands) {
			s.batch.land.Next.DeployClaim = application.DeployClaim{Notes: shutNotes{}, Host: "laptop"}
		}, "the deploy claim of millwright was skipped"},
		{"the deploy not recorded", went, func(_ *testing.T, s *aBatchThatLands) {
			s.batch.land.Next.DeployClaim = application.DeployClaim{Notes: shutNotes{}, Host: "laptop"}
		}, "could not be recorded as deployed for the other hosts: the server is away"},
		{"the log not kept", went, func(_ *testing.T, s *aBatchThatLands) {
			n := &s.batch.land.Next
			n.Vault = noAfterLandingLog{n.Vault.(*fakeVault)}
		}, "the whole output of the after-landing command could not be kept in the run of mw-e.2: the run is shut"},
		{"the config not read again", application.Ran{Command: "make deploy", ReadFailed: "no such file", ReadAt: time.Unix(0, 0)}, func(*testing.T, *aBatchThatLands) {},
			"could not be read again from the config, so the line the batch began with ran: no such file"},
		{"the failure not commented", failed, func(_ *testing.T, s *aBatchThatLands) {
			s.batch.land.Next.Tracker = noCommentSaying{s.batch.tracker, "the command this host runs"}
		}, "the after-landing command's failure could not be written on the story: the comments are shut"},
		{"a unit file not reloaded", went, func(_ *testing.T, s *aBatchThatLands) {
			s.batch.land.Next.Units = &apptest.FakeUnitRestarter{Stale: []string{stale}, ReloadErr: errors.New("the bus is gone")}
		}, "systemctl --user daemon-reload could not be run, so " + stale},
		{"the unit's failure not commented", went, func(_ *testing.T, s *aBatchThatLands) {
			n := &s.batch.land.Next
			n.Units = &apptest.FakeUnitRestarter{Fails: map[string]error{stale: errors.New("Job failed")}}
			n.Tracker = noCommentSaying{s.batch.tracker, application.UnitRestartFailedLine}
		}, "the unit restart's failure could not be written on the story: the comments are shut"},
	} {
		for _, late := range []bool{false, true} {
			name := c.name
			if late {
				name += ", mailed late"
			}
			t.Run(name, func(t *testing.T) {
				s := newABatchThatLands(t)
				n := &s.batch.land.Next
				n.Landing = currentCheckout{n.Landing}
				n.AfterLanding = deployEnding{c.ran}
				c.fails(t, s)

				expectEachMailSaysOnce(t, s, late, c.line, successes...)
			})
		}
	}
}
