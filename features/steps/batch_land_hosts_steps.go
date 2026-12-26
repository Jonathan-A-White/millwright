package steps

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"

	"github.com/cucumber/godog"
)

// batchHostsContext is a scenario of features/batch_land.feature that watches
// where the follower hands a busy home's batch (mw-gq6.2009): a follower on a
// rig whose file names data_hosts and batch_hosts, over a fake host book.
type batchHostsContext struct {
	tracker   *apptest.FakeTracker
	rules     *apptest.FakeEpicRules
	elsewhere *apptest.FakeBatchElsewhere
	load      *apptest.FakeHostLoad
	local     []string
	out       strings.Builder
	now       time.Time
}

// InitializeBatchLandHostsScenario registers the steps of the scenario that
// hands a busy home's batch to a batch_hosts host.
func InitializeBatchLandHostsScenario(ctx *godog.ScenarioContext) {
	c := &batchHostsContext{}
	ctx.Before(func(ctx context.Context, sc *godog.Scenario) (context.Context, error) {
		*c = batchHostsContext{}
		return ctx, nil
	})
	ctx.Given(`^lampas lands in batches, its file naming data_hosts "([^"]*)" and batch_hosts "([^"]*)", with two stories queued$`, c.lampasNamesHosts)
	ctx.Given(`^the home "laptop" is at a load of (\d+) on (\d+) cores$`, c.theHomeIsBusy)
	ctx.Given(`^these hosts say they have room, each at a load of its own: (.+)$`, c.theseHostsHaveRoom)
	ctx.Given(`^"([^"]*)" says a disk of its own is short: "([^"]*)"$`, c.saysDiskShort)
	ctx.When(`^the batch-land job runs on the busy home$`, c.theJobRuns)
	ctx.Then(`^the follower said once "([^"]*)"$`, c.saidOnce)
	ctx.Then(`^the batch was landed on "([^"]*)", and not on the home$`, c.landedOn)
	ctx.Then(`^no batch was landed on "([^"]*)"$`, c.noBatchOn)
}

func (c *batchHostsContext) lampasNamesHosts(dataHosts, batchHosts string) error {
	c.tracker = apptest.NewFakeTracker()
	c.rules = apptest.NewFakeEpicRules()
	c.elsewhere = &apptest.FakeBatchElsewhere{}
	c.load = &apptest.FakeHostLoad{Reading: application.LoadReading{Load: 3, Cores: 20}}
	c.now = time.Date(2026, 12, 13, 21, 0, 0, 0, time.UTC)
	c.rules.Require("lampas", domain.EpicRequirements{
		Landing:    domain.LandingSettings{Mode: domain.LandingBatch},
		DataHosts:  strings.Split(dataHosts, ","),
		DataFiles:  []string{"docs/lxx-report.md"},
		BatchHosts: strings.Split(batchHosts, ","),
	})
	c.tracker.AddEpic("e-lampas", domain.Path{Rig: "lampas", Branch: "main", Harness: domain.HarnessClaude,
		Model: domain.ModelOpus, Effort: domain.EffortHigh, Host: "laptop"})
	ctx := context.Background()
	for _, id := range []string{"lp-1", "lp-2"} {
		c.tracker.AddStory("e-lampas", domain.Story{ID: id, Title: "The story " + id})
		if err := c.tracker.ClaimStory(ctx, id); err != nil {
			return err
		}
		if err := c.tracker.SetStoryState(ctx, id, application.RunState, application.RunQueued, "queued for batch landing"); err != nil {
			return err
		}
		queuedAt := c.now.Add(-2 * time.Hour).Format(time.RFC3339)
		if err := c.tracker.SetStoryMetadata(ctx, id, map[string]string{application.QueuedAtField: queuedAt}); err != nil {
			return err
		}
	}
	return nil
}

func (c *batchHostsContext) theHomeIsBusy(load, cores int) error {
	c.load.Reading = application.LoadReading{Load: float64(load), Cores: cores}
	return nil
}

// theseHostsHaveRoom reads "cloud1 at 4, desktop at 0.5": each host a room of 8
// cores at that load.
func (c *batchHostsContext) theseHostsHaveRoom(list string) error {
	for _, one := range strings.Split(list, ",") {
		var host string
		var load float64
		if _, err := fmt.Sscanf(strings.TrimSpace(one), "%s at %g", &host, &load); err != nil {
			return fmt.Errorf("expected %q to read `<host> at <load>`: %v", one, err)
		}
		c.elsewhere.Hosts = append(c.elsewhere.Hosts, application.BatchRoom{Host: host, HasRig: true, HasTiming: true,
			Load: application.LoadReading{Load: load, Cores: 8}})
	}
	return nil
}

// saysDiskShort reads host's room back from its own words with a disk line.
func (c *batchHostsContext) saysDiskShort(host, why string) error {
	for i, r := range c.elsewhere.Hosts {
		if r.Host != host {
			continue
		}
		read, err := application.ParseBatchRoom(host, r.String()+"disk: "+why+"\n")
		c.elsewhere.Hosts[i] = read
		return err
	}
	return fmt.Errorf("no host %q has said it has room", host)
}

func (c *batchHostsContext) saidOnce(line string) error {
	if n := strings.Count(c.out.String(), line); n != 1 {
		return fmt.Errorf("expected %q said once, said %d times in %q", line, n, c.out.String())
	}
	return nil
}

func (c *batchHostsContext) theJobRuns() error {
	landings := &application.BatchLandings{
		Rigs:    map[string]string{"lampas": "/rigs/lampas"},
		Rules:   c.rules,
		Tracker: c.tracker,
		Home:    func(context.Context) (bool, error) { return true, nil },
		Land: func(_ context.Context, rig string, _ bool) error {
			c.local = append(c.local, rig)
			return nil
		},
		Notes:     c.tracker,
		Host:      "laptop",
		Now:       func() time.Time { return c.now },
		Elsewhere: c.elsewhere,
		Load:      c.load,
		Out:       &c.out,
	}
	return landings.Job().Run(context.Background())
}

func (c *batchHostsContext) landedOn(host string) error {
	if got, want := c.elsewhere.Landed(), []string{host + " lampas"}; !reflect.DeepEqual(got, want) {
		return fmt.Errorf("expected the batch landed as %q, got %q", want, got)
	}
	if len(c.local) != 0 {
		return fmt.Errorf("expected the home to land nothing itself, got %q", c.local)
	}
	return nil
}

func (c *batchHostsContext) noBatchOn(host string) error {
	for _, landed := range c.elsewhere.Landed() {
		if strings.HasPrefix(landed, host+" ") {
			return fmt.Errorf("expected no batch landed on %s, got %q", host, c.elsewhere.Landed())
		}
	}
	return nil
}
