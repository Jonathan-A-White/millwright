package application_test

import (
	"context"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

func aBookWith(boxes ...application.CloudBox) *apptest.FakeCloudBook {
	return &apptest.FakeCloudBook{State: application.CloudState{Boxes: boxes}}
}

func TestCloudRunForwards(t *testing.T) {
	runner := &apptest.FakeBoxRunner{Output: "mw-gq6.1973\n", Status: 3}
	run := application.CloudRun{Book: aBookWith(application.CloudBox{Name: "cloud1"}, application.CloudBox{Name: "cloud2"}), Runner: runner}
	got, err := run.Run(context.Background(), "cloud1", []string{"ls", "-l"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Output != "mw-gq6.1973\n" || got.Status != 3 {
		t.Fatalf("got %+v, want the box's output and its exit status 3", got)
	}
	calls := runner.Calls()
	if len(calls) != 1 || calls[0].Box != "cloud1" || strings.Join(calls[0].Argv, " ") != "ls -l" {
		t.Fatalf("the box was asked %+v, want ls -l on cloud1 alone", calls)
	}
}

func TestCloudRunUnknownBox(t *testing.T) {
	runner := &apptest.FakeBoxRunner{}
	run := application.CloudRun{Book: aBookWith(application.CloudBox{Name: "cloud1"}, application.CloudBox{Name: "cloud2"}), Runner: runner}
	_, err := run.Run(context.Background(), "cloud9", []string{"ls"})
	if err == nil || !strings.Contains(err.Error(), "cloud9") || !strings.Contains(err.Error(), "cloud1, cloud2") {
		t.Fatalf("expected a refusal naming cloud9 and the boxes cloud1, cloud2, got %v", err)
	}
	if len(runner.Calls()) != 0 {
		t.Fatalf("nothing should be run, got %+v", runner.Calls())
	}
}

func TestCloudRunRefusesABoxStillBeingMade(t *testing.T) {
	runner := &apptest.FakeBoxRunner{}
	run := application.CloudRun{Book: aBookWith(application.CloudBox{Name: "cloud1", Making: true}), Runner: runner}
	if _, err := run.Run(context.Background(), "cloud1", []string{"ls"}); err == nil || len(runner.Calls()) != 0 {
		t.Fatalf("expected a refusal and nothing run, got %v, %+v", err, runner.Calls())
	}
}

func TestCloudRunRefusesNoCommand(t *testing.T) {
	runner := &apptest.FakeBoxRunner{}
	run := application.CloudRun{Book: aBookWith(application.CloudBox{Name: "cloud1"}), Runner: runner}
	if _, err := run.Run(context.Background(), "cloud1", nil); err == nil || len(runner.Calls()) != 0 {
		t.Fatalf("expected a refusal and nothing run, got %v", err)
	}
}
