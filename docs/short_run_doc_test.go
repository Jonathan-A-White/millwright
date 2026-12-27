package docs_test

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/domain"
)

// The design (mw-svhwiaj.7) is under 120 lines and has, for every rig, a row with
// its median test minutes, whether it gets the short run, and why.
func TestTheShortRunDesignDecidesForEveryRig(t *testing.T) {
	raw, err := os.ReadFile("short-run-for-every-app.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	if lines := strings.Count(doc, "\n"); lines >= 120 {
		t.Errorf("the design is %d lines, want under 120", lines)
	}
	rows := docSection(doc, "## 1. ")
	for _, rig := range []string{
		"lampas", "postern", "millwright", "spell-forge", "legend", "trade-tracker", "whisper-hid",
		"voice-kit", "night-stack", "pwa-kit", "sermon-index", "cairn", "bsv-kit", "leaderboard",
		"nac-service-media", "myshape", "msb-audio", "rotator-cuff-pt", "learn-kit", "audible-kit",
		"fellowship", "argus",
	} {
		// | rig (its app's name) | minutes, or none | Yes or No | why |
		row := regexp.MustCompile(`(?m)^\| ` + rig + `( \([^|]+\))? \| ([\d.]+|none) \| (\*\*)?(Yes|No)\b[^|]*\| [^|]{10,} \|$`)
		if !row.MatchString(rows) {
			t.Errorf("section 1 has no row for %s with its minutes, yes or no, and why", rig)
		}
	}
}

// It says what the ten Lampas landings taught, each by its batch, and that one
// whole-run comparison is not proof.
func TestTheShortRunDesignReadsTheTenLampasLandings(t *testing.T) {
	raw, err := os.ReadFile("short-run-for-every-app.md")
	if err != nil {
		t.Fatal(err)
	}
	taught := docSection(string(raw), "## 2. ")
	for _, batch := range []string{"1085", "1086", "1087", "1088", "1089", "1090", "1091", "1092", "1093", "1094"} {
		if !regexp.MustCompile(`(?m)^\| ` + batch + ` \| [\d.]+ \| \d+ of \d+ \|`).MatchString(taught) {
			t.Errorf("section 2 has no row for batch %s with its minutes and test files", batch)
		}
	}
	if !strings.Contains(taught, "not proof") {
		t.Error("section 2 does not say that the comparisons made so far are not proof")
	}
}

// Its build stories are each at most size M, and Postern's come before the rest.
func TestTheShortRunPlanPutsPosternsStoriesFirst(t *testing.T) {
	raw, err := os.ReadFile("short-run-for-every-app.plan.json")
	if err != nil {
		t.Fatal(err)
	}
	plan, err := domain.ParsePlan(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := plan.ValidateUnderParent(); err != nil {
		t.Error(err)
	}
	others := false
	for i, story := range plan.Stories {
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
		switch {
		case path.Rig != "postern":
			others = true
			if i == 0 {
				t.Errorf("the first story, %s, is for %s, want postern", story.Key, path.Rig)
			}
		case others:
			t.Errorf("%s is Postern's and comes after another rig's", story.Key)
		}
	}
}
