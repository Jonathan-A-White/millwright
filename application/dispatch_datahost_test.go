package application_test

import (
	"context"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/domain"
)

// dataRules is the rig files of the vault, by rig.
type dataRules map[string]domain.EpicRequirements

func (r dataRules) EpicRequirements(_ context.Context, rig string) (domain.EpicRequirements, error) {
	return r[rig], nil
}

// aDataHostFactory is the grist-key factory, whose rig millwright names the lxx
// reports as data only the Laptop and the desktop hold (mw-gq6.1834), with the
// dispatch on host.
func aDataHostFactory(t *testing.T, host, files string) (application.Dispatch, string) {
	t.Helper()
	dispatch, tracker := aGristKeyFactory(t, true)
	dispatch.Host = host
	dispatch.Boot.Host = host
	dispatch.Rules = dataRules{"millwright": {
		DataHosts: []string{"laptop", "desktop"},
		DataFiles: []string{"docs/lxx-report.md", "docs/lxx-align/**", "docs/lxx-grammar-gaps.md", "data/lxx/morpheus/**"},
	}}
	// The story may run on any host, as the Mayor's lxx stories do.
	meta := map[string]string{"host": domain.HostAuto}
	if files != "" {
		meta["files"] = files
	}
	if err := tracker.SetStoryMetadata(context.Background(), "mw-gq6.1", meta); err != nil {
		t.Fatal(err)
	}
	return dispatch, "mw-gq6.1"
}

func TestDispatchPassesOverAStoryOfTheRigsDataFilesOnAHostThatHoldsNoData(t *testing.T) {
	for _, files := range []string{"docs/lxx-report.md", "application/x.go,docs/lxx-align/gen.txt", "data/lxx/morpheus/a/b.json"} {
		dispatch, id := aDataHostFactory(t, "cloud1", files)
		report, err := dispatch.Run(context.Background())
		if err != nil {
			t.Fatalf("files %q: %v", files, err)
		}
		for _, started := range startedIDs(report) {
			if started == id {
				t.Fatalf("files %q: %s was started on cloud1", files, id)
			}
		}
		passed := passedFor(report, id)
		if passed == nil || passed.Gate != "data-host" || !strings.Contains(passed.Why, "needs a data host: laptop, desktop") {
			t.Fatalf("files %q: passed %+v, want gate data-host saying 'needs a data host: laptop, desktop'", files, passed)
		}
		if d, _ := dispatch.Tracker.ShowStory(context.Background(), id); d.Assignee != "" {
			t.Fatalf("files %q: the story was claimed by %q", files, d.Assignee)
		}
	}
}

func TestDispatchStartsAStoryOfTheRigsDataFilesOnAHostThatHoldsTheData(t *testing.T) {
	for _, host := range []string{"laptop", "desktop"} {
		dispatch, id := aDataHostFactory(t, host, "docs/lxx-report.md")
		report, err := dispatch.Run(context.Background())
		if err != nil {
			t.Fatalf("%s: %v", host, err)
		}
		if ids := startedIDs(report); len(ids) != 1 || ids[0] != id {
			t.Fatalf("%s: started %v, want %s", host, ids, id)
		}
	}
}

func TestDispatchDataHostsLeaveAStoryNamingNoDataFileAlone(t *testing.T) {
	for _, files := range []string{"", "application/x.go,docs/y.md", "docs/lxx-report-notes.md", "docs/lxx-align"} {
		dispatch, id := aDataHostFactory(t, "cloud1", files)
		report, err := dispatch.Run(context.Background())
		if err != nil {
			t.Fatalf("files %q: %v", files, err)
		}
		// A directory named whole covers the globs below it, so "docs/lxx-align" is held.
		held := files == "docs/lxx-align"
		if passed := passedFor(report, id); (passed != nil && passed.Gate == "data-host") != held {
			t.Errorf("files %q: passed %+v, want held = %v", files, passed, held)
		}
	}
}

func TestDispatchDataHostsOfARigThatNamesNoneHoldNothing(t *testing.T) {
	dispatch, id := aDataHostFactory(t, "cloud1", "docs/lxx-report.md")
	dispatch.Rules = dataRules{"millwright": domain.EpicRequirements{}}
	report, err := dispatch.Run(context.Background())
	if err != nil || len(startedIDs(report)) != 1 || startedIDs(report)[0] != id {
		t.Fatalf("started %v, %v; want %s", startedIDs(report), err, id)
	}
}
