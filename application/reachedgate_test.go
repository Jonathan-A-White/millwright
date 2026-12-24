package application

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// mw-svhwiaj.3: a story of a rig the host gates so is gated by the tests its change
// reaches, as one part (features/builder_gate.feature has the whole of it).

type reachedKeyed struct {
	dataKeyed
	line ReachedLine
	err  error
}

func (r reachedKeyed) BuilderGateReached(rig string) bool { return rig == "lampas" }
func (r reachedKeyed) ReachedLine(context.Context, string, string, string) (ReachedLine, error) {
	return r.line, r.err
}

var lampasLine = ReachedLine{
	Line:    "npm ci --no-audit --no-fund && TZ=UTC npm run test:reached -- {files} && npm run typecheck && npm run lint && npm run build",
	Command: "npm ci --no-audit --no-fund && TZ=UTC npm run test:reached -- 'src/app/(tabs)/a.ts' && npm run typecheck && npm run lint && npm run build",
	Files:   1,
}

// The part takes no merge slot, whatever the names of the files in it hold: a landing
// does not stop it.
func TestTheReachedPartOfLampasTakesNoMergeSlot(t *testing.T) {
	if why := PartSlotReason(reachedPart(&lampasLine)); why != "" {
		t.Errorf("the reached part takes the merge slot: %s", why)
	}
	other := lampasLine
	other.Line = "npm run test:reached -- {files}; make deploy"
	if !PartNeedsSlot(reachedPart(&other)) {
		t.Error("a line with a step that is not known to keep to the worktree takes no slot")
	}
}

func TestAStoryThatCannotBeGatedByWhatItReachesIsGatedWholeAndSaysWhy(t *testing.T) {
	for want, gate := range map[string]reachedKeyed{
		"no [related_tests] line": {},
		"leaves no file":          {line: ReachedLine{Line: "x {files}"}},
		"git said no":             {err: errors.New("git said no")},
	} {
		gate.dataKeyed = dataKeyed{partsThatRan: elevenParts()}
		c := aStoryOf(1)
		if got := dataGateOf(context.Background(), gate, nil, "origin/main", c); got != nil || !strings.Contains(c.reachedNot, want) {
			t.Errorf("expected no gate and a note saying %q, got %+v, %q", want, got, c.reachedNot)
		}
	}
}

// Part 1 of the rig's gate and the reached part are both part 1 of the story's run: a
// record of one is never read as the other's, and one of neither word is the rig's or
// the data scope's, as it was before there were two.
func TestARecordIsReadOnlyByTheGateItIsOf(t *testing.T) {
	reached, data := &dataGate{reached: &lampasLine}, &dataGate{scope: lxxData}
	for _, tc := range []struct {
		name  string
		gate  dataState
		reads string
	}{
		{"the reached part", dataState{data: reached}, "reached"},
		{"the data scope", dataState{data: data}, "none"},
		{"the rig's parts", dataState{}, "none whole"},
		{"--whole of a story gated by what it reaches", dataState{aside: reached}, "none whole"},
		{"--whole of a data-scope story", dataState{aside: data}, "whole"},
	} {
		for _, word := range []string{"", "reached", "whole", "other"} {
			said := word
			if word == "" {
				said = "none"
			}
			record := strings.TrimSpace("tip abc "+word) + "\npassed\n"
			records := partRecords{"mw-x.1/" + CheckPartFileName(1, 1): record}
			g := recordedGate{records: records, storyID: "mw-x.1", attempt: 1, tip: "abc", gate: tc.gate}
			want := strings.Contains(" "+tc.reads+" ", " "+said+" ")
			if got := g.stateOf(context.Background(), 1) == partPassed; got != want {
				t.Errorf("%s: a record with the word %q read as a pass: %v, want %v", tc.name, said, got, want)
			}
		}
		if head := tc.gate.recordHead("abc"); !func() bool { _, word, ok := partHead(head); return ok && tc.gate.readsRecord(word) }() {
			t.Errorf("%s does not read the record it writes: %q", tc.name, head)
		}
	}
}

// A last call's log of the reached part is trusted only while the story is gated so:
// not once the key is gone, and not as the data scope's.
func TestACheckLogOfTheReachedPartIsToldFromTheOthers(t *testing.T) {
	log := (&dataGate{rig: "lampas", files: 3, reached: &lampasLine}).line() + "\n"
	if files, ok := CheckedReached(log); !ok || files != 3 {
		t.Errorf("expected a check of the reached part over 3 files, got %d, %v", files, ok)
	}
	if _, ok := CheckedDataScope(log); ok {
		t.Error("a check of the reached part is read as the data scope's")
	}
	if _, ok := CheckedReached((&dataGate{scope: lxxData, rig: "lampas", files: 3}).line() + "\n"); ok {
		t.Error("a check of the data scope is read as the reached part's")
	}
}

// A call that waited for the process of the story's other gate's part 1 does not take
// its pass for its own.
func TestACallDoesNotTakeTheOtherGatesPassForItsOwn(t *testing.T) {
	records := partRecords{"mw-x.1/" + CheckPartFileName(1, 1): "tip abc reached\npassed\n"}
	k := Check{Records: records, Part: 1, Whole: true}
	c := aStoryOf(1)
	c.whole, c.aside = true, &dataGate{reached: &lampasLine}
	err := k.partEnded(context.Background(), CheckReport{Attempt: 1}, c, "part 1 of 11 (install)", "abc", partRun{pid: 1})
	if err == nil || !strings.Contains(err.Error(), "has not run") || !strings.Contains(err.Error(), "--part 1 --whole") {
		t.Errorf("expected the whole's part 1 said not run, with the command to run it, got %v", err)
	}
}

func TestABuilderOfARigCheckedByOnePartIsToldOfOnePart(t *testing.T) {
	said := OnePartGateAdvice(120, "mw-x.1")
	if !strings.Contains(said, "`mw check mw-x.1 --part 1`") || strings.Contains(said, "--part N") {
		t.Errorf("unexpected advice %q", said)
	}
}
