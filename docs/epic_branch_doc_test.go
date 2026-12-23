package docs_test

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/domain"
)

// The design is read on a phone (mw-svhwiaj.4): under 150 lines, a section for
// each of the seven questions, and one for the Governor of under 100 words.
func TestTheEpicBranchDesignAnswersTheSevenQuestionsBriefly(t *testing.T) {
	raw, err := os.ReadFile("epic-branch.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)

	if lines := strings.Count(doc, "\n"); lines >= 150 {
		t.Errorf("the design is %d lines, want under 150", lines)
	}
	cited := regexp.MustCompile(`[a-z_/]+\.go:\d+`)
	for n := 1; n <= 7; n++ {
		if docSection(doc, fmt.Sprintf("## %d. ", n)) == "" {
			t.Errorf("the design has no section '## %d. ...'", n)
		}
	}
	// What mw does today is said with the file and line it was read in.
	for n := 1; n <= 5; n++ {
		if !cited.MatchString(docSection(doc, fmt.Sprintf("## %d. ", n))) {
			t.Errorf("section %d names no file and line", n)
		}
	}

	governor := docSection(doc, "## For the Governor")
	if words := len(strings.Fields(governor)); words == 0 || words >= 100 {
		t.Errorf("the section For the Governor is %d words, want some and under 100", words)
	}
	if !strings.Contains(governor, "recommend") {
		t.Error("the section For the Governor gives no recommendation")
	}
}

// Its build stories are each at most size M, and the first waits on none.
func TestTheEpicBranchPlanIsSmallStoriesTheFirstOfWhichStandsAlone(t *testing.T) {
	raw, err := os.ReadFile("epic-branch.plan.json")
	if err != nil {
		t.Fatal(err)
	}
	var plan domain.Plan
	if err := json.Unmarshal(raw, &plan); err != nil {
		t.Fatal(err)
	}
	if len(plan.Stories) == 0 {
		t.Fatal("the plan has no stories")
	}
	if needs := plan.Stories[0].Needs; len(needs) != 0 {
		t.Errorf("the first story, %s, waits on %v, want it to stand alone", plan.Stories[0].Key, needs)
	}
	for _, story := range plan.Stories {
		path, err := story.PathFrom(plan.Epic.Defaults)
		if err != nil {
			t.Errorf("%s: %v", story.Key, err)
			continue
		}
		switch path.Size {
		case "XS", "S", "M":
		default:
			t.Errorf("%s is size %q, want at most M", story.Key, path.Size)
		}
	}
}

// docSection is the text under the first heading of doc that begins with
// heading, up to the next ## heading, without the heading itself.
func docSection(doc, heading string) string {
	_, after, found := strings.Cut(doc, "\n"+heading)
	if !found {
		return ""
	}
	_, body, _ := strings.Cut(after, "\n")
	if next := strings.Index(body, "\n## "); next >= 0 {
		body = body[:next]
	}
	return strings.TrimSpace(body)
}
