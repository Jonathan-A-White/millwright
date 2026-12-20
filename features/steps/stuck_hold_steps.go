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

// stuckHoldNow is the clock of the stuck-hold scenarios.
var stuckHoldNow = time.Date(2026, 11, 16, 7, 30, 0, 0, time.UTC)

// stuckHoldContext is a fake bead graph and tracker holding the same beads, and
// what mw stuck found.
type stuckHoldContext struct {
	graph    *apptest.FakeBeadGraph
	tracker  *apptest.FakeTracker
	comments map[string][]application.Comment
	held     []application.TriageBead
	report   application.StuckReport
	// dampers is what mw stuck --dampers found, and printed what it prints.
	dampers application.DampersReport
	printed string
}

// stuckHoldBeads is the sleep pass's view of the held beads: application.SleepHolds.
type stuckHoldBeads struct{ c *stuckHoldContext }

func (h stuckHoldBeads) TriageBeads(context.Context) ([]application.TriageBead, error) {
	return h.c.held, nil
}

func (h stuckHoldBeads) StoriesComments(context.Context, []string) (map[string][]application.Comment, error) {
	return h.c.comments, nil
}

// InitializeStuckHoldScenario registers the steps of features/stuck.feature.
func InitializeStuckHoldScenario(ctx *godog.ScenarioContext) {
	c := &stuckHoldContext{}
	ctx.Before(func(ctx context.Context, sc *godog.Scenario) (context.Context, error) {
		*c = stuckHoldContext{graph: &apptest.FakeBeadGraph{}, tracker: apptest.NewFakeTracker(), comments: map[string][]application.Comment{}}
		c.tracker.AddEpic("mw-s", domain.Path{})
		return ctx, nil
	})
	ctx.Given(`^a held bead "([^"]*)" whose only comment is "([^"]*)"$`, c.aHeldBead)
	ctx.Given(`^a live bead "([^"]*)" that waits behind "([^"]*)"$`, c.aLiveBeadBehind)
	ctx.When(`^mw stuck looks$`, c.stuckLooks)
	ctx.Then(`^mw stuck lists no root$`, c.noRoot)
	ctx.Then(`^mw stuck lists the root "([^"]*)"$`, c.theRoot)
	ctx.Given(`^a queued demo "([^"]*)"$`, c.aQueuedDemo)
	ctx.Given(`^a card open on "([^"]*)"$`, c.aCardOpenOn)
	ctx.Given(`^a bead "([^"]*)" with the unrun hands steps "([^"]*)" and "([^"]*)"$`, c.aBeadWithHandsSteps)
	ctx.When(`^mw stuck --dampers looks with a review queue limit of (\d+)$`, c.dampersLook)
	ctx.Then(`^his review queue counts (\d+) beads$`, c.queueCounts)
	ctx.Then(`^mw stuck --dampers lists "([^"]*)" on one line, "([^"]*)"$`, c.listedOnOneLine)
	ctx.Then(`^mw stuck --dampers names "([^"]*)" once$`, c.namedOnce)
	ctx.Then(`^the sleep pass's old-holds line for "([^"]*)" has the reason "([^"]*)"$`, c.theOldHoldReason)
}

func (c *stuckHoldContext) aHeldBead(id, comment string) error {
	c.graph.Add(id, "Bead "+id, "deferred", "task", nil)
	c.tracker.AddStory("mw-s", domain.Story{ID: id, Title: "Bead " + id})
	if err := c.tracker.CommentOnStory(context.Background(), id, comment); err != nil {
		return err
	}
	then := stuckHoldNow.Add(-10 * 24 * time.Hour)
	c.held = append(c.held, application.TriageBead{ID: id, Title: "Bead " + id, Status: "deferred", Created: then, Updated: then})
	c.comments[id] = []application.Comment{{Created: then, Text: comment}}
	return nil
}

func (c *stuckHoldContext) aLiveBeadBehind(id, behind string) error {
	c.graph.Add(id, "Bead "+id, "open", "task", nil, domain.BeadEdge{To: behind, Kind: "blocks"})
	c.tracker.AddStory("mw-s", domain.Story{ID: id, Title: "Bead " + id})
	return nil
}

func (c *stuckHoldContext) stuckLooks() error {
	var err error
	c.report, err = application.StuckSurvey{
		Graph: c.graph, Comments: c.tracker, Claims: c.tracker, Now: func() time.Time { return stuckHoldNow },
	}.Find(context.Background())
	return err
}

func (c *stuckHoldContext) noRoot() error {
	if len(c.report.Roots) != 0 {
		return fmt.Errorf("mw stuck lists %+v, want no root", c.report.Roots)
	}
	return nil
}

func (c *stuckHoldContext) theRoot(id string) error {
	for _, r := range c.report.Roots {
		if r.ID == id {
			return nil
		}
	}
	return fmt.Errorf("mw stuck lists %+v, want the root %s", c.report.Roots, id)
}

func (c *stuckHoldContext) theOldHoldReason(id, want string) error {
	holds, err := application.OldHolds(context.Background(), stuckHoldBeads{c}, stuckHoldNow)
	if err != nil {
		return err
	}
	for _, h := range holds {
		if h.ID == id {
			if !strings.Contains(h.Reason, want) {
				return fmt.Errorf("the old-holds line for %s has the reason %q, want %q", id, h.Reason, want)
			}
			return nil
		}
	}
	return fmt.Errorf("the old-holds lines %+v do not name %s", holds, id)
}

func (c *stuckHoldContext) aQueuedDemo(id string) error {
	c.tracker.AddStory("mw-s", domain.Story{ID: id, Title: "Demo " + id})
	return c.tracker.SetLabels(id, application.LabelDemo)
}

func (c *stuckHoldContext) aCardOpenOn(id string) error {
	note, err := json.Marshal(map[string]any{
		"txid": "q-" + id, "options": []string{"A", "B"}, "q": "Which way?",
		"asked": stuckHoldNow.Add(-2 * time.Hour).Format(time.RFC3339),
	})
	if err != nil {
		return err
	}
	return c.tracker.SetNote(context.Background(), application.PosternQuestionKey(id), string(note))
}

func (c *stuckHoldContext) aBeadWithHandsSteps(id, first, second string) error {
	c.tracker.AddStory("mw-s", domain.Story{ID: id, Title: "Needs hands " + id})
	var records []application.HandsStepRecord
	for _, step := range []string{first, second} {
		records = append(records, application.HandsStepRecord{
			HandsStep: domain.HandsStep{ID: step, Host: "laptop", As: "root", Run: "true"},
		})
	}
	raw, err := json.Marshal(records)
	if err != nil {
		return err
	}
	return c.tracker.SetNote(context.Background(), application.HandsStepsKey(id), string(raw))
}

func (c *stuckHoldContext) dampersLook(limit int) error {
	var err error
	c.dampers, err = application.DamperSurvey{
		Tracker: c.tracker, Notes: c.tracker, Graph: c.graph,
		Limits: application.DamperLimits{ReviewQueue: limit}, Now: func() time.Time { return stuckHoldNow },
	}.DamperCounts(context.Background())
	c.printed = c.dampers.FullList() + c.dampers.QueueLines()
	return err
}

func (c *stuckHoldContext) queueCounts(want int) error {
	if got := c.dampers.Counts.ReviewQueue; got != want {
		return fmt.Errorf("his review queue counts %d beads, want %d:\n%s", got, want, c.printed)
	}
	return nil
}

func (c *stuckHoldContext) listedOnOneLine(id, detail string) error {
	want := "  " + id + " (" + detail + ")"
	for _, line := range strings.Split(c.printed, "\n") {
		if line == want {
			return nil
		}
	}
	return fmt.Errorf("mw stuck --dampers has no line %q:\n%s", want, c.printed)
}

func (c *stuckHoldContext) namedOnce(id string) error {
	count := 0
	for _, line := range strings.Split(c.printed, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), id) {
			count++
		}
	}
	if count != 1 {
		return fmt.Errorf("mw stuck --dampers names %s on %d lines, want one:\n%s", id, count, c.printed)
	}
	return nil
}
