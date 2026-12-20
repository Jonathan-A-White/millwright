package steps

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"

	"github.com/cucumber/godog"
)

// digestQuestionsNow is the clock of the digest-questions scenarios: a Monday.
var digestQuestionsNow = time.Date(2026, 12, 21, 11, 0, 0, 0, time.UTC)

const digestQuestionsParent = "mw-6ww.119"

// beadState is what a scenario keeps of a bead to see that nothing changed it.
type beadState struct {
	status   string
	priority int
	comments []string
}

// digestQuestionsContext is the tracker and sender of mw digest send, and what
// it and mw stuck --dampers said.
type digestQuestionsContext struct {
	tracker *apptest.FakeTracker
	sender  *apptest.FakePosternSender
	max     int
	after   int
	// asked are the beads a question was put on, with their state before the digest.
	asked   map[string]beadState
	card    string
	listing string
}

// InitializeDigestQuestionsScenario registers the steps of features/digest_questions.feature.
func InitializeDigestQuestionsScenario(ctx *godog.ScenarioContext) {
	c := &digestQuestionsContext{}
	ctx.Before(func(ctx context.Context, sc *godog.Scenario) (context.Context, error) {
		*c = digestQuestionsContext{
			tracker: apptest.NewFakeTracker(), sender: &apptest.FakePosternSender{}, after: 2, asked: map[string]beadState{},
		}
		c.tracker.AddEpic(digestQuestionsParent, domain.Path{})
		c.tracker.AddEpic("mw-q", domain.Path{})
		c.tracker.AddEpic("mw-demo", domain.Path{})
		return ctx, nil
	})
	ctx.Given(`^a rig "([^"]*)" with (\d+) open bugs? and (\d+) questions held for Monday$`, c.aRigWithBugsAndQuestions)
	ctx.Given(`^\[digest\] max_questions is (\d+)$`, c.maxQuestionsIs)
	ctx.Given(`^\[digest\] provisional_after is (\d+)$`, c.provisionalAfterIs)
	ctx.Given(`^a bead "([^"]*)" a card was sent for on (\d+) digests? with no answer$`, c.aBeadAskedOnDigests)
	ctx.Given(`^an older weekly digest "([^"]*)" of (\S+) whose card has no ANSWER$`, c.anOlderDigestUnanswered)
	ctx.Given(`^an older weekly digest "([^"]*)" of (\S+) whose card was answered$`, c.anOlderDigestAnswered)
	ctx.Given(`^a demo "([^"]*)" the Mayor verified for the digest$`, c.aVerifiedDemo)
	ctx.When(`^the weekly digest is sent$`, c.digestIsSent)
	ctx.When(`^mw stuck --dampers lists the questions$`, c.stuckListsQuestions)
	ctx.Then(`^the card lists (\d+) held questions, one line each$`, c.cardListsQuestions)
	ctx.Then(`^the first (\d+) questions listed are on rig "([^"]*)"$`, c.firstQuestionsOnRig)
	ctx.Then(`^the card's last line is "([^"]*)"$`, c.cardLastLine)
	ctx.Then(`^the card has no "([^"]*)" line$`, c.cardHasNoLine)
	ctx.Then(`^the card lists "([^"]*)" under "([^"]*)"$`, c.cardListsUnder)
	ctx.Then(`^the card does not list "([^"]*)" at all$`, c.cardDoesNotList)
	ctx.Then(`^mw stuck --dampers lists "([^"]*)" under "([^"]*)"$`, c.stuckListsUnder)
	ctx.Then(`^mw stuck --dampers does not list "([^"]*)" at all$`, c.stuckDoesNotList)
	ctx.Then(`^mw stuck --dampers does not print "([^"]*)"$`, c.stuckDoesNotPrint)
	ctx.Then(`^no question bead's status, priority or comments changed$`, c.nothingChanged)
	ctx.Then(`^the digest sends nothing, for it has nothing to say$`, c.digestSentNothing)
	ctx.Then(`^the card of "([^"]*)" is cleared$`, c.cardIsCleared)
	ctx.Then(`^"([^"]*)" has the comment "([^"]*)"$`, c.hasTheComment)
	ctx.Then(`^the card of "([^"]*)" is not touched$`, c.cardNotTouched)
}

func (c *digestQuestionsContext) aRigWithBugsAndQuestions(rig string, bugs, questions int) error {
	ctx := context.Background()
	epic := "mw-" + rig
	c.tracker.AddEpic(epic, domain.Path{Rig: rig})
	for i := 1; i <= bugs; i++ {
		id := fmt.Sprintf("%s.b%d", epic, i)
		c.tracker.AddStory(epic, domain.Story{ID: id, Title: "A bug " + id})
		if err := c.tracker.SetType(id, "bug"); err != nil {
			return err
		}
	}
	for i := 1; i <= questions; i++ {
		id := fmt.Sprintf("%s.q%d", epic, i)
		c.tracker.AddStory(epic, domain.Story{ID: id, Title: "Asks " + id})
		question := fmt.Sprintf("Which way for %s?", id)
		if err := c.tracker.CommentOnStory(ctx, id, application.QuestionForMondayPrefix+" "+question); err != nil {
			return err
		}
	}
	return nil
}

func (c *digestQuestionsContext) maxQuestionsIs(n int) error     { c.max = n; return nil }
func (c *digestQuestionsContext) provisionalAfterIs(n int) error { c.after = n; return nil }

// aBeadAskedOnDigests puts a bead with n cards sent and no answer on it, as the
// beads' own comments say a card was asked.
func (c *digestQuestionsContext) aBeadAskedOnDigests(id string, n int) error {
	c.tracker.AddStory("mw-q", domain.Story{ID: id, Title: "Asks " + id})
	for i := 1; i <= n; i++ {
		text := fmt.Sprintf("QUESTION 2026-12-%02dT11:00:00Z asked by postern, txid t-%s-%d: Which way for %s? (recommended A; options A | B)",
			7*i, id, i, id)
		if err := c.tracker.CommentOnStory(context.Background(), id, text); err != nil {
			return err
		}
	}
	return nil
}

func (c *digestQuestionsContext) olderDigest(id, date string, answered bool) error {
	ctx := context.Background()
	c.tracker.AddStory(digestQuestionsParent, domain.Story{ID: id, Title: application.DigestTitlePrefix + " " + date + ": 1 factory demos"})
	txid := "t-" + id
	card := fmt.Sprintf("QUESTION %sT11:00:00Z asked by postern, txid %s: Weekly digest (recommended A; options A | B)", date, txid)
	if err := c.tracker.CommentOnStory(ctx, id, card); err != nil {
		return err
	}
	note, err := json.Marshal(map[string]any{"txid": txid, "options": []string{"A", "B"}, "q": "Weekly digest", "asked": date + "T11:00:00Z"})
	if err != nil {
		return err
	}
	if answered {
		// An answered card's note is cleared with the answer, as the answer's own work does.
		return c.tracker.CommentOnStory(ctx, id, "ANSWER 2026-12-08T09:00:00Z: A")
	}
	return c.tracker.SetNote(ctx, application.PosternQuestionKey(id), string(note))
}

func (c *digestQuestionsContext) anOlderDigestUnanswered(id, date string) error {
	return c.olderDigest(id, date, false)
}

func (c *digestQuestionsContext) anOlderDigestAnswered(id, date string) error {
	return c.olderDigest(id, date, true)
}

func (c *digestQuestionsContext) aVerifiedDemo(id string) error {
	c.tracker.AddStory("mw-demo", domain.Story{ID: id, Title: "Demo " + id})
	if err := c.tracker.SetLabels(id, application.LabelDemo, application.LabelDigest); err != nil {
		return err
	}
	return c.tracker.CommentOnStory(context.Background(), id, "VERIFIED by the Mayor: it works")
}

// snapshot is every question bead's status, priority and comments.
func (c *digestQuestionsContext) snapshot() (map[string]beadState, error) {
	ctx := context.Background()
	work, err := c.tracker.WorkInHand(ctx)
	if err != nil {
		return nil, err
	}
	state := map[string]beadState{}
	for _, d := range append(append([]application.StoryDetail(nil), work.Ready...), work.Running...) {
		comments, err := c.tracker.StoryComments(ctx, d.Story.ID)
		if err != nil {
			return nil, err
		}
		kept := beadState{status: d.Status, priority: d.Priority}
		for _, one := range comments {
			kept.comments = append(kept.comments, one.Text)
		}
		state[d.Story.ID] = kept
	}
	return state, nil
}

func (c *digestQuestionsContext) digestIsSent() error {
	before, err := c.snapshot()
	if err != nil {
		return err
	}
	c.asked = before
	_, err = application.Digest{
		Tracker: c.tracker, Sender: c.sender, Parent: digestQuestionsParent,
		MaxQuestions: c.max, ProvisionalAfter: c.after,
		Clear: application.PosternClear{Beads: c.tracker, Notes: c.tracker, Sender: c.sender, Quiet: true},
		Now:   func() time.Time { return digestQuestionsNow },
	}.Run(context.Background())
	if err != nil {
		return err
	}
	if sent := c.sender.Sent(); len(sent) > 0 {
		c.card = sent[len(sent)-1].Text
	}
	return nil
}

func (c *digestQuestionsContext) stuckListsQuestions() error {
	var err error
	c.listing, err = application.QuestionListing{Reader: application.QuestionReader{
		Tracker: c.tracker, ProvisionalAfter: c.after,
	}}.Text(context.Background())
	return err
}

// questionLines are the lines of text that name a bead, "- <bead>: ...".
func questionLines(text string) []string {
	var lines []string
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "- mw-") {
			lines = append(lines, line)
		}
	}
	return lines
}

// heldBlock is the lines of the card between the held-questions heading and the
// next blank line.
func heldBlock(text string) []string {
	var block []string
	in := false
	for _, line := range strings.Split(text, "\n") {
		switch {
		case strings.HasPrefix(line, "Questions held for Monday"):
			in = true
		case in && line == "":
			return block
		case in:
			block = append(block, line)
		}
	}
	return block
}

func (c *digestQuestionsContext) cardListsQuestions(n int) error {
	if got := len(questionLines(strings.Join(heldBlock(c.card), "\n"))); got != n {
		return fmt.Errorf("the card lists %d held questions, want %d:\n%s", got, n, c.card)
	}
	return nil
}

func (c *digestQuestionsContext) firstQuestionsOnRig(n int, rig string) error {
	lines := questionLines(strings.Join(heldBlock(c.card), "\n"))
	if len(lines) < n {
		return fmt.Errorf("the card lists %d questions, want %d to look at:\n%s", len(lines), n, c.card)
	}
	for _, line := range lines[:n] {
		if !strings.HasPrefix(line, "- mw-"+rig+".") {
			return fmt.Errorf("%q is not on rig %s; the card:\n%s", line, rig, c.card)
		}
	}
	return nil
}

func (c *digestQuestionsContext) cardLastLine(want string) error {
	block := heldBlock(c.card)
	if len(block) == 0 || block[len(block)-1] != want {
		return fmt.Errorf("the held questions do not end with %q:\n%s", want, c.card)
	}
	return nil
}

func (c *digestQuestionsContext) cardHasNoLine(part string) error {
	for _, line := range strings.Split(c.card, "\n") {
		if strings.Contains(line, part) {
			return fmt.Errorf("the card has the line %q:\n%s", line, c.card)
		}
	}
	return nil
}

// under says whether text has a line naming bead after the heading line.
func under(text, heading, bead string) bool {
	in := false
	for _, line := range strings.Split(text, "\n") {
		switch {
		case line == heading:
			in = true
		case in && line == "":
			return false
		case in && strings.HasPrefix(line, "- "+bead+":"):
			return true
		}
	}
	return false
}

func (c *digestQuestionsContext) cardListsUnder(bead, heading string) error {
	if !under(c.card, heading, bead) {
		return fmt.Errorf("the card does not list %s under %q:\n%s", bead, heading, c.card)
	}
	return nil
}

func (c *digestQuestionsContext) cardDoesNotList(bead string) error {
	if strings.Contains(c.card, bead) {
		return fmt.Errorf("the card names %s:\n%s", bead, c.card)
	}
	return nil
}

func (c *digestQuestionsContext) stuckListsUnder(bead, heading string) error {
	if !under(c.listing, heading, bead) {
		return fmt.Errorf("mw stuck --dampers does not list %s under %q:\n%s", bead, heading, c.listing)
	}
	return nil
}

func (c *digestQuestionsContext) stuckDoesNotList(bead string) error {
	if strings.Contains(c.listing, bead+":") {
		return fmt.Errorf("mw stuck --dampers lists %s:\n%s", bead, c.listing)
	}
	return nil
}

func (c *digestQuestionsContext) stuckDoesNotPrint(part string) error {
	if strings.Contains(c.listing, part) || strings.Contains(c.card, part) {
		return fmt.Errorf("%q is printed:\ncard: %s\nlisting: %s", part, c.card, c.listing)
	}
	return nil
}

func (c *digestQuestionsContext) nothingChanged() error {
	after, err := c.snapshot()
	if err != nil {
		return err
	}
	for id, was := range c.asked {
		now, ok := after[id]
		if !ok || now.status != was.status || now.priority != was.priority || strings.Join(now.comments, "\n") != strings.Join(was.comments, "\n") {
			return fmt.Errorf("%s changed: was %+v, is %+v", id, was, now)
		}
	}
	return nil
}

func (c *digestQuestionsContext) digestSentNothing() error {
	if sent := c.sender.Sent(); len(sent) != 0 {
		return fmt.Errorf("the digest sent %d cards, want none:\n%s", len(sent), sent[0].Text)
	}
	return nil
}

func (c *digestQuestionsContext) cardIsCleared(bead string) error {
	note, err := c.tracker.Note(context.Background(), application.PosternQuestionKey(bead))
	if err != nil {
		return err
	}
	if strings.TrimSpace(note) != "" {
		return fmt.Errorf("the card of %s is not cleared: its question note is %q", bead, note)
	}
	return nil
}

func (c *digestQuestionsContext) hasTheComment(bead, want string) error {
	comments, err := c.tracker.StoryComments(context.Background(), bead)
	if err != nil {
		return err
	}
	for _, one := range comments {
		if strings.Contains(one.Text, want) {
			return nil
		}
	}
	return fmt.Errorf("%s has no comment holding %q: %+v", bead, want, comments)
}

// cardNotTouched says the answered digest has no clearing comment.
func (c *digestQuestionsContext) cardNotTouched(bead string) error {
	comments, err := c.tracker.StoryComments(context.Background(), bead)
	if err != nil {
		return err
	}
	for _, one := range comments {
		if strings.Contains(one.Text, application.PosternClearComment) || strings.Contains(one.Text, "replaced by the weekly digest") {
			return fmt.Errorf("%s was touched: %q", bead, one.Text)
		}
	}
	return nil
}
