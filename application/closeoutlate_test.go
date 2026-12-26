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
	"github.com/Jonathan-A-White/millwright/domain"
)

// mw-gq6.2234: what the late finish of a close-out that ended after its push
// still missed: the backend stage, the chain stamp, another host's deploy, and
// (mw-gq6.2262) a batch's steps not run when another host mailed first.

// aStoryFoundLanded is a story whose close-out ended after its push, ready for
// the tick that finds it landed.
func aStoryFoundLanded(t *testing.T) *aLandedStory {
	t.Helper()
	s := newALandedStory(t)
	s.tick.Landing = &fakeRetryLanding{MergedTip: landedTip}
	s.closeOutEndingAfterThePush(t)
	s.leaseLapsed(t)
	return s
}

// theLateMail ticks once and returns the body of the one Landed mail.
func (s *aLandedStory) theLateMail(t *testing.T) string {
	t.Helper()
	s.dispatch(t)
	mails := s.landedMails(t)
	if len(mails) != 1 {
		t.Fatalf("expected one Landed mail, got %+v", mails)
	}
	return mails[0].Body
}

func TestTheLateMailSaysTheBackendWasNotStaged(t *testing.T) {
	const (
		said    = "nor did it stage the backend of millwright, which its commits change"
		unknown = "the backend stage and the live check may not have run either"
	)
	ways := map[string]struct {
		settings bool
		changes  bool
		err      error
		want     string
	}{
		"its commits changed the backend":     {settings: true, changes: true, want: said},
		"its commits left the backend alone":  {settings: true},
		"this host cannot tell, naming none":  {changes: true, want: unknown},
		"what it changed cannot be read here": {settings: true, err: errors.New("no such branch"), want: "whether its commits changed the backend of millwright could not be read"},
	}
	for name, way := range ways {
		t.Run(name, func(t *testing.T) {
			s := aStoryFoundLanded(t)
			builds := &fakeBuilds{Changes: way.changes, ChangeEr: way.err}
			s.tick.LandedBackend = application.BackendStage{
				Rigs: map[string]string{"millwright": "/rigs/millwright"}, Builds: builds,
				Tracker: s.tracker, Notes: s.tracker, Host: "laptop",
			}
			if way.settings {
				s.tick.LandedBackend.Settings = map[string]application.BackendRig{"millwright": {Dir: "server"}}
			}

			body := s.theLateMail(t)

			if way.want == "" && strings.Contains(body, "backend") {
				t.Errorf("expected nothing said of the backend, got:\n%s", body)
			}
			if way.want != "" && !strings.Contains(body, way.want) {
				t.Errorf("expected the mail to say %q, got:\n%s", way.want, body)
			}
			// Dispatch stages nothing itself.
			kept, err := s.tracker.NotesWithPrefix(context.Background(), application.BackendPendingPrefix)
			mustDo(t, err)
			if len(builds.Built) != 0 || len(kept) != 0 {
				t.Errorf("expected nothing built or left to stage, got %+v and %v", builds.Built, kept)
			}
		})
	}
}

func TestAStoryFoundLandedAlreadyHasItsChainStamp(t *testing.T) {
	// twice ticks with the mail out of reach, then with it back, so that the
	// late finish is run a second time.
	twice := func(t *testing.T, s *aLandedStory) {
		t.Helper()
		s.mailbox.Err = errors.New("the mailbox is out of reach")
		s.dispatch(t)
		s.mailbox.Err = nil
		s.theLateMail(t)
		s.dispatch(t)
	}
	stampOf := func(at time.Time) domain.Stamp {
		return domain.Stamp{Rig: "millwright", Branch: "main", Commit: "0123456789abcdef", Story: "mw-x.1", At: at}
	}

	t.Run("none was queued", func(t *testing.T) {
		s := aStoryFoundLanded(t)
		stamps := apptest.NewFakeStampQueue()
		s.tick.Stamps = stamps

		twice(t, s)

		queued := stamps.Queued()
		if len(queued) != 1 {
			t.Fatalf("expected one stamp queued, got %+v", queued)
		}
		got := queued[0].Stamp
		if got.Rig != "millwright" || got.Branch != "main" || got.Commit != landedTip || got.Story != "mw-x.1" || got.Title != "A story" || got.Host != "laptop" {
			t.Errorf("expected the stamp of the landed commit, got %+v", got)
		}
	})

	t.Run("its close-out had queued one", func(t *testing.T) {
		s := aStoryFoundLanded(t)
		stamps := apptest.NewFakeStampQueue()
		mustDo(t, stamps.Append(context.Background(), stampOf(time.Now())))
		s.tick.Stamps = stamps

		twice(t, s)

		if queued := stamps.Queued(); len(queued) != 1 {
			t.Errorf("expected the close-out's stamp alone, got %+v", queued)
		}
	})

	t.Run("its close-out's stamp had been sent", func(t *testing.T) {
		s := aStoryFoundLanded(t)
		stamps := apptest.NewFakeStampQueue()
		mustDo(t, stamps.Append(context.Background(), stampOf(time.Now())))
		mustDo(t, stamps.MarkSent(context.Background(), stamps.Queued()[0].Stamp, "a-txid", time.Now()))
		s.tick.Stamps = stamps

		twice(t, s)

		if queued := stamps.Queued(); len(queued) != 0 {
			t.Errorf("expected no second stamp, got %+v", queued)
		}
	})
}

// fetchedLate is a checkout that does not have the other host's deployed commit
// until it has fetched.
type fetchedLate struct {
	*fakeRetryLanding
	worktrees *fakeWorktrees
}

func (f fetchedLate) MergedInto(_ context.Context, _, _, base string) (string, bool, error) {
	if base == deployedAt && len(f.worktrees.fetched) == 0 {
		return "", false, errors.New("unknown commit")
	}
	return landedTip, base == "main" || base == "origin/main" || base == deployedAt, nil
}

func TestTheLateMailAsksTheDeployClaimOfAnotherHost(t *testing.T) {
	ways := map[string]struct {
		record    string
		unfetched bool
		deployed  bool
	}{
		"the home deployed a commit that holds it": {record: deployedAt + " desktop", deployed: true},
		"a commit this checkout had not fetched":   {record: deployedAt + " desktop", unfetched: true, deployed: true},
		"the home deployed an older commit":        {record: "0000000000000000 desktop"},
		"no host has recorded a deploy":            {},
	}
	for name, way := range ways {
		t.Run(name, func(t *testing.T) {
			s := newALandedStory(t)
			s.tick.Landing = deployedBranch{&fakeRetryLanding{}}
			if way.unfetched {
				worktrees := &fakeWorktrees{}
				s.tick.Worktrees = worktrees
				s.tick.Landing = fetchedLate{&fakeRetryLanding{}, worktrees}
			}
			s.tick.Deployed = marksInMemory{}
			s.tick.DeployClaim = application.DeployClaim{Notes: s.tracker, Host: "laptop"}
			if way.record != "" {
				mustDo(t, s.tracker.SetNote(context.Background(), application.DeployedAtKey("millwright"), way.record))
			}
			s.closeOutEndingAfterThePush(t)
			s.leaseLapsed(t)

			body := s.theLateMail(t)

			if got := strings.Contains(body, "the after-landing command"); got == way.deployed {
				t.Errorf("expected the mail to name the after-landing command: %v, got:\n%s", !way.deployed, body)
			}
			if way.deployed && !strings.Contains(body, "desktop put millwright live") {
				t.Errorf("expected the mail to say which host deployed it, got:\n%s", body)
			}
		})
	}
}

// notRunMails is the mails to the Mayor that name a batch's steps not run.
func (s *aBatchThatLands) notRunMails(t *testing.T) []application.Message {
	t.Helper()
	inbox, err := s.mailbox.Inbox(context.Background(), application.MayorMailbox)
	mustDo(t, err)
	return slices.DeleteFunc(inbox, func(m application.Message) bool {
		return !strings.HasPrefix(m.Subject, "Steps not run:")
	})
}

// anotherHostMailed writes on each story what a host that sent its Landed mail
// writes.
func (s *aBatchThatLands) anotherHostMailed(t *testing.T) {
	t.Helper()
	for id := range batchFindings {
		mustDo(t, s.batch.tracker.SetStoryMetadata(context.Background(), id, map[string]string{application.LandedMailedField: "1"}))
	}
}

// editOwed rewrites each owed record as change leaves it.
func (s *aBatchThatLands) editOwed(t *testing.T, change func(record map[string]any)) {
	t.Helper()
	ctx := context.Background()
	owed, err := s.marks.Owed(ctx)
	mustDo(t, err)
	for id, text := range owed {
		var record map[string]any
		mustDo(t, json.Unmarshal([]byte(text), &record))
		change(record)
		changed, err := json.Marshal(record)
		mustDo(t, err)
		mustDo(t, s.marks.Owe(ctx, id, string(changed)))
	}
}

func TestABatchStepNotRunReachesTheMayorWhenAnotherHostSentTheMail(t *testing.T) {
	// dead is a batch that ended after its closes and before its after-landing
	// command.
	dead := func(t *testing.T) *aBatchThatLands {
		t.Helper()
		s := newABatchThatLands(t)
		s.endingAt(t, "advance the rig")
		s.processGoneNow(t)
		return s
	}
	expectNone := func(t *testing.T, s *aBatchThatLands) {
		t.Helper()
		s.dispatch(t)
		s.dispatch(t)
		if mails := s.notRunMails(t); len(mails) != 0 {
			t.Errorf("expected no mail of steps not run, got %+v", mails)
		}
		if mails := s.landedMails(t); len(mails) != 0 {
			t.Errorf("expected no Landed mail sent again, got %+v", mails)
		}
	}
	expectOneEach := func(t *testing.T, s *aBatchThatLands) {
		t.Helper()
		mails := s.notRunMails(t)
		if len(mails) != len(batchFindings) {
			t.Fatalf("expected one mail for each story, got %+v", mails)
		}
		for id := range batchFindings {
			of := slices.DeleteFunc(slices.Clone(mails), func(m application.Message) bool { return m.Subject != "Steps not run: The story "+id })
			if len(of) != 1 || !strings.Contains(of[0].Body, id) || !strings.Contains(of[0].Body, "the after-landing command, the backend stage, the live check") {
				t.Errorf("expected one short mail naming %s and its steps not run, got %+v", id, of)
			}
		}
		if mails := s.landedMails(t); len(mails) != 0 {
			t.Errorf("expected no Landed mail sent again, got %+v", mails)
		}
		s.expectNothingLeftOwed(t)
	}

	t.Run("another host sent the Landed mail", func(t *testing.T) {
		s := dead(t)
		s.anotherHostMailed(t)

		s.dispatch(t)
		s.dispatch(t)

		expectOneEach(t, s)
	})

	t.Run("its own mail cannot go at first", func(t *testing.T) {
		s := dead(t)
		s.anotherHostMailed(t)
		s.mailbox.Err = errors.New("the mailbox is out of reach")
		s.dispatch(t)
		s.mailbox.Err = nil

		s.dispatch(t)
		s.dispatch(t)

		expectOneEach(t, s)
	})

	t.Run("no step was left", func(t *testing.T) {
		s := dead(t)
		s.anotherHostMailed(t)
		s.editOwed(t, func(record map[string]any) {
			record["after"].(map[string]any)["done"] = []string{"run the after-landing command", "stage the backend", "check the live site"}
		})

		expectNone(t, s)
	})

	// This host's own mail said the steps before it, so only the live check,
	// which comes after it, is left to say (mw-gq6.2264).
	t.Run("this host's record was marked sent", func(t *testing.T) {
		s := dead(t)
		s.anotherHostMailed(t)
		s.editOwed(t, func(record map[string]any) { record["sent"] = true })

		s.dispatch(t)
		s.dispatch(t)

		mails := s.notRunMails(t)
		if len(mails) != 1 {
			t.Fatalf("expected one short mail for the batch, got %+v", mails)
		}
		expectSaid(t, mails, theCheckName)
		if mails := s.landedMails(t); len(mails) != 0 {
			t.Errorf("expected no Landed mail sent again, got %+v", mails)
		}
		s.expectNothingLeftOwed(t)
	})
}

// mw-gq6.2277: when another host had sent the Landed mail, the late finish of a
// batch that took all its steps said nothing of one that had failed.
func TestALateFinishSaysTheFailureAnotherHostsMailDidNotKnow(t *testing.T) {
	const stuck = "mw-view-follow.service"
	// dead is a batch that ended before its mails, whose live check is kept as
	// done, and whose Landed mails another host has sent. Its grist smoke cannot
	// be begun, so its records outlast each late finish.
	dead := func(t *testing.T, ran application.Ran, units map[string]error) *aBatchThatLands {
		t.Helper()
		s, _ := newALateBatch(t)
		n := &s.batch.land.Next
		n.AfterLanding = deployEnding{ran}
		n.Units = &apptest.FakeUnitRestarter{Fails: units}
		s.endingBeforeTheMails(t)
		s.processGoneNow(t)
		s.anotherHostMailed(t)
		s.editOwed(t, func(record map[string]any) {
			after := record["after"].(map[string]any)
			after["done"] = append(after["done"].([]any), "check the live site")
		})
		s.tick.Apart = nil
		return s
	}
	expectOneEach := func(t *testing.T, s *aBatchThatLands, says ...string) {
		t.Helper()
		mails := s.notRunMails(t)
		if len(mails) != len(batchFindings) {
			t.Fatalf("expected one short mail for each story, got %+v", mails)
		}
		for _, mail := range mails {
			for _, want := range says {
				if got := strings.Count(mail.Body, want); got != 1 {
					t.Errorf("expected %q said once, got %d in:\n%s", want, got, mail.Body)
				}
			}
		}
		if mails := s.landedMails(t); len(mails) != 0 {
			t.Errorf("expected no Landed mail sent again, got %+v", mails)
		}
	}
	for _, c := range []struct {
		name  string
		ran   application.Ran
		units map[string]error
		says  []string
	}{
		{name: "stopped at the limit",
			ran:  application.Ran{Command: "make deploy", Status: -1, TimedOut: time.Minute},
			says: []string{application.AfterLandingStoppedLine, "after landing: make deploy: "}},
		{name: "failed",
			ran:  application.Ran{Command: "make deploy", Status: 2, Output: "no rule to make target"},
			says: []string{"after landing: make deploy: ", "no rule to make target"}},
		{name: "a unit not restarted",
			ran:   application.Ran{Command: "make deploy"},
			units: map[string]error{stuck: errors.New("Job failed")},
			says:  []string{stuck + " could not be restarted"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := dead(t, c.ran, c.units)

			s.dispatch(t)
			s.dispatch(t)

			expectOneEach(t, s, c.says...)
		})
	}

	t.Run("its short mail cannot go at first", func(t *testing.T) {
		s := dead(t, application.Ran{Command: "make deploy", Status: 2}, nil)
		s.tick.Mailbox = downMailbox{s.mailbox}
		s.dispatch(t)
		s.tick.Mailbox = s.mailbox

		s.dispatch(t)
		s.dispatch(t)

		expectOneEach(t, s, "after landing: make deploy: ")
	})

	t.Run("a Tester story the late finish cannot file, whose short mail cannot go at first", func(t *testing.T) {
		s, _ := newALateBatch(t)
		s.endingAt(t, "spring the Tester mw-e.2")
		s.processGoneNow(t)
		s.anotherHostMailed(t)
		s.tick.Tracker = refusesTesterOf{s.batch.tracker, "mw-e.2"}
		s.tick.Apart = nil
		s.tick.Mailbox = downMailbox{s.mailbox}
		s.dispatch(t)
		s.tick.Mailbox = s.mailbox

		s.dispatch(t)
		s.dispatch(t)

		mails := slices.DeleteFunc(s.notRunMails(t), func(m application.Message) bool { return !strings.HasSuffix(m.Subject, "mw-e.2") })
		if len(mails) != 1 {
			t.Fatalf("expected one short mail for mw-e.2, got %+v", mails)
		}
		for _, want := range []string{"no Tester story was filed for mw-e.2: the tracker is locked", theCommandName} {
			if got := strings.Count(mails[0].Body, want); got != 1 {
				t.Errorf("expected %q said once, got %d in:\n%s", want, got, mails[0].Body)
			}
		}
	})

	t.Run("a Tester story the late finish files, whose short mail cannot go at first", func(t *testing.T) {
		s, _ := newALateBatch(t)
		s.endingAt(t, "spring the Tester mw-e.2")
		s.processGoneNow(t)
		s.anotherHostMailed(t)
		s.tick.Apart = nil
		s.tick.Mailbox = downMailbox{s.mailbox}
		s.dispatch(t)
		s.tick.Mailbox = s.mailbox

		s.dispatch(t)
		s.dispatch(t)

		mails := s.notRunMails(t)
		if len(mails) != len(batchFindings) {
			t.Fatalf("expected one short mail for each story, got %+v", mails)
		}
		expectSaid(t, mails, theCommandName, theStageName, theCheckName)
	})

	t.Run("none when all went well", func(t *testing.T) {
		s := dead(t, application.Ran{Command: "make deploy"}, nil)

		s.dispatch(t)
		s.dispatch(t)

		if mails := s.notRunMails(t); len(mails) != 0 {
			t.Errorf("expected no short mail, got %+v", mails)
		}
		if mails := s.landedMails(t); len(mails) != 0 {
			t.Errorf("expected no Landed mail sent again, got %+v", mails)
		}
	})
}

// branchOfTheseFiles is a story branch that has changed the files it holds
// until it is on its target branch, where its diff from the target says none.
type branchOfTheseFiles struct{ files []string }

func (b *branchOfTheseFiles) ChangedFiles(context.Context, string, string, string) ([]string, error) {
	return b.files, nil
}

func (b *branchOfTheseFiles) AddedFiles(context.Context, string, string, string) ([]application.AddedFile, error) {
	return nil, nil
}

func (b *branchOfTheseFiles) DiffLines(context.Context, string, string, string, string) ([]application.DiffLine, error) {
	return nil, nil
}

// commentsNaming counts the comments on mw-x.1 that open with opening.
func (s *aLandedStory) commentsNaming(opening string) (found []string) {
	for _, comment := range s.tracker.Comments("mw-x.1") {
		if strings.HasPrefix(comment, opening) {
			found = append(found, comment)
		}
	}
	return found
}

// mw-gq6.2264: the late finish neither commented nor mailed the files a story
// changed outside its files key.
func TestAStoryFoundLandedAlreadyHasItsFilesOutsideTheKeySaid(t *testing.T) {
	const said = application.FilesOutsideTheKey + " application/x.go, cmd/y.go"
	// found is a story of the files key given, found landed by a tick whose mail
	// cannot go at first, so that the late finish runs a second time.
	found := func(t *testing.T, key string) (*aLandedStory, string) {
		t.Helper()
		s := newALandedStory(t)
		mustDo(t, s.tracker.SetStoryMetadata(context.Background(), "mw-x.1", map[string]string{"files": key}))
		branch := &branchOfTheseFiles{files: []string{"application/x.go", "cmd/y.go", "docs/a.md"}}
		s.next.Changes = branch
		s.tick.Landing = &fakeRetryLanding{MergedTip: landedTip}
		s.closeOutEndingAfterThePush(t)
		s.leaseLapsed(t)
		// Landed, the branch is part of its target and changes nothing.
		branch.files = nil

		s.mailbox.Err = errors.New("the mailbox is out of reach")
		s.dispatch(t)
		s.mailbox.Err = nil
		body := s.theLateMail(t)
		s.dispatch(t)
		return s, body
	}

	t.Run("files outside the key", func(t *testing.T) {
		s, body := found(t, "docs/*.md")

		if got := s.commentsNaming(application.FilesOutsideTheKey); len(got) != 1 || got[0] != said {
			t.Errorf("expected one comment %q, got %q", said, got)
		}
		if got := strings.Count(body, said); got != 1 {
			t.Errorf("expected the mail to name them once, got %d in:\n%s", got, body)
		}
	})

	t.Run("none", func(t *testing.T) {
		s, body := found(t, "docs/*.md,application/x.go,cmd/y.go")

		if got := s.commentsNaming(application.FilesOutsideTheKey); len(got) != 0 {
			t.Errorf("expected no comment, got %q", got)
		}
		if strings.Contains(body, application.FilesOutsideTheKey) {
			t.Errorf("expected the mail to say nothing of the files, got:\n%s", body)
		}
	})

	t.Run("its close-out had commented them", func(t *testing.T) {
		s := newALandedStory(t)
		ctx := context.Background()
		mustDo(t, s.tracker.SetStoryMetadata(ctx, "mw-x.1", map[string]string{"files": "docs/*.md", application.FilesChangedField: "application/x.go,cmd/y.go"}))
		s.tick.Landing = &fakeRetryLanding{MergedTip: landedTip}
		s.closeOutEndingAfterThePush(t)
		mustDo(t, s.tracker.CommentOnStory(ctx, "mw-x.1", said))
		s.leaseLapsed(t)

		body := s.theLateMail(t)

		if got := s.commentsNaming(application.FilesOutsideTheKey); len(got) != 1 {
			t.Errorf("expected no second comment, got %q", got)
		}
		if !strings.Contains(body, said) {
			t.Errorf("expected the mail to name them, got:\n%s", body)
		}
	})
}

// mw-gq6.2264: on an epic branch the late mail named the after-landing command,
// the smoke and the live check, which a landing there never runs.
func TestTheLateMailOfAnEpicStepNamesNoDeploy(t *testing.T) {
	const ended = "its close-out ended before its ledger line: "
	t.Run("on an epic branch", func(t *testing.T) {
		s := newALandedStory(t)
		mustDo(t, s.tracker.SetStoryMetadata(context.Background(), "mw-x.1", map[string]string{"branch": "epic/mw-x"}))
		s.tick.Landing = &fakeRetryLanding{MergedTip: landedTip}
		s.tick.LandedBackend = application.BackendStage{
			Rigs: map[string]string{"millwright": "/rigs/millwright"}, Builds: &fakeBuilds{Changes: true},
			Settings: map[string]application.BackendRig{"millwright": {Dir: "server"}},
			Tracker:  s.tracker, Notes: s.tracker, Host: "laptop",
		}
		s.closeOutEndingAfterThePush(t)
		s.leaseLapsed(t)

		body := s.theLateMail(t)

		if !strings.Contains(body, ended+"the Tester story was not run by its close-out\n") {
			t.Errorf("expected the line to name the Tester story alone, got:\n%s", body)
		}
		for _, never := range []string{theCommandName, "the smoke", theStageName, "stage the backend", theCheckName} {
			if strings.Contains(body, never) {
				t.Errorf("expected nothing said of %q, got:\n%s", never, body)
			}
		}
	})

	t.Run("on main", func(t *testing.T) {
		s := aStoryFoundLanded(t)

		body := s.theLateMail(t)

		want := ended + "the after-landing command, the smoke and the Tester story were not run by its close-out; the backend stage and the live check may not have run either\n"
		if !strings.Contains(body, want) {
			t.Errorf("expected the line %q, got:\n%s", want, body)
		}
	})
}

// mw-gq6.2264: a batch's Landed mails go before its live check, so a batch that
// ended between them had the live check said to nobody.
func TestABatchThatEndsBeforeItsLiveCheckTellsTheMayor(t *testing.T) {
	expectOne := func(t *testing.T, s *aBatchThatLands) {
		t.Helper()
		mails := s.notRunMails(t)
		if len(mails) != 1 {
			t.Fatalf("expected one short mail for the batch, got %+v", mails)
		}
		expectSaid(t, mails, theCheckName)
		if strings.Contains(mails[0].Body, "another host") {
			t.Errorf("expected nothing said of another host, got:\n%s", mails[0].Body)
		}
		s.expectEachFiledAndMailedOnce(t)
	}
	for _, at := range []string{"release the paced lists", "let the merge slot go", "check the live site"} {
		t.Run("a batch that ends at: "+at, func(t *testing.T) {
			s, _ := newALateBatch(t)
			endingAtAnyStep(t, s, at)
			s.processGoneNow(t)

			s.dispatch(t)
			s.dispatch(t)

			expectOne(t, s)
			s.expectNothingLeftOwed(t)
		})
	}

	t.Run("its records outlast the first late finish", func(t *testing.T) {
		s, _ := newALateBatch(t)
		endingAtAnyStep(t, s, "check the live site")
		s.processGoneNow(t)
		// A smoke that cannot be begun keeps the records for the next tick.
		s.tick.Apart = nil

		s.dispatch(t)
		s.dispatch(t)

		expectOne(t, s)
	})

	t.Run("its short mail cannot go at first", func(t *testing.T) {
		s, _ := newALateBatch(t)
		endingAtAnyStep(t, s, "check the live site")
		s.processGoneNow(t)
		s.tick.Mailbox = downMailbox{s.mailbox}
		s.dispatch(t)
		s.tick.Mailbox = s.mailbox

		s.dispatch(t)
		s.dispatch(t)

		expectOne(t, s)
		s.expectNothingLeftOwed(t)
	})

	t.Run("none when the live check was done", func(t *testing.T) {
		s, _ := newALateBatch(t)
		endingAtAnyStep(t, s, "make the grist smoke")
		s.processGoneNow(t)

		s.dispatch(t)
		s.dispatch(t)

		if mails := s.notRunMails(t); len(mails) != 0 {
			t.Errorf("expected no short mail, got %+v", mails)
		}
		s.expectEachFiledAndMailedOnce(t)
	})

	t.Run("none after a late Landed mail that said it", func(t *testing.T) {
		s, _ := newALateBatch(t)
		s.endingBeforeTheMails(t)
		s.processGoneNow(t)
		s.tick.Apart = nil

		s.dispatch(t)
		s.dispatch(t)

		if mails := s.notRunMails(t); len(mails) != 0 {
			t.Errorf("expected no short mail after the Landed mails, got %+v", mails)
		}
		expectSaid(t, s.expectEachFiledAndMailedOnce(t), theCheckName)
	})
}
