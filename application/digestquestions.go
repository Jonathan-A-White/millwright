package application

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/domain"
)

// DigestTwiceHeading heads the listing of the questions that went unanswered on
// two digests, in the digest card and in mw stuck --dampers. It is a heading for
// the Mayor to read: mw changes no bead and decides nothing under it; the Mayor
// may take the question PROVISIONAL or lower it, never for money, keys, a
// charter, a demo or a priority of his (mw-gq6.2061).
const DigestTwiceHeading = "twice unanswered: the Mayor may take it PROVISIONAL or lower it"

// DigestMoreCommand is the command that lists every held question, named in the
// line that ends a digest's list cut at max_questions.
const DigestMoreCommand = "mw stuck --dampers"

// digestMoreQuestionsLine is the line that ends the held questions a digest cut
// at max_questions: how many are not listed, and the command that lists them.
func digestMoreQuestionsLine(more int) string {
	return fmt.Sprintf("+%d more: %s", more, DigestMoreCommand)
}

// capQuestions is the first max held questions and how many were left out; a max
// of 0 or less keeps them all. It is the one cap: the digest card and the
// listing of mw stuck --dampers both read their questions through it.
func capQuestions(held []HeldQuestion, max int) (shown []HeldQuestion, more int) {
	if max <= 0 || len(held) <= max {
		return held, 0
	}
	return held[:max], len(held) - max
}

// cardsUnanswered is how many cards were sent for a bead since its newest ANSWER
// (all of them when it has none), and the question of the newest. The count is
// read from the bead's own comments: a card sent is a comment "QUESTION <time>
// asked by postern ...", an answer one beginning "ANSWER ".
func cardsUnanswered(comments []Comment) (question string, cards int) {
	for _, c := range comments {
		switch {
		case strings.HasPrefix(c.Text, "ANSWER "):
			cards, question = 0, ""
		case isCardAskedComment(c.Text):
			cards++
			question = cardQuestionOf(c.Text)
		}
	}
	return question, cards
}

// cardQuestionOf is the question a "QUESTION <time> asked by postern, txid <txid>:
// <text> (recommended ...; options ...)" comment asked, on one line and clipped
// to DigestHeldQuestionClip characters; the whole comment when it does not read
// as one.
func cardQuestionOf(text string) string {
	if m := posternQuestionComment.FindStringSubmatch(strings.TrimSpace(text)); m != nil {
		text = m[2]
	}
	return clipRunes(strings.Join(strings.Fields(text), " "), DigestHeldQuestionClip)
}

// QuestionReading is what a QuestionReader found: the questions held for Monday,
// and the questions a card was sent for on ProvisionalAfter digests or more with
// no ANSWER.
type QuestionReading struct {
	Held  []HeldQuestion
	Twice []HeldQuestion
}

// QuestionReader reads the open beads' own comments for the questions the
// Governor has not answered: the digest's and mw stuck --dampers' one reader of
// them, with no store of its own.
type QuestionReader struct {
	Tracker WorkTracker
	// Graph, when set, lists every open bead to be read; nil reads only the
	// stories in hand.
	Graph BeadGraph
	// Max is how many held questions the digest will list; the reader puts the
	// questions of the hot rigs first when more than that are held. 0 ranks none.
	Max int
	// ProvisionalAfter is how many cards a question may have gone unanswered on
	// before it is read as twice unanswered; 0 reads none.
	ProvisionalAfter int
	// Now is the clock the refusals of the week are counted at; nil is the host's.
	Now func() time.Time
}

func (r QuestionReader) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now() //mw:realclock the default of the injected Now, used where none is set
}

// Read lists the open beads, reads their comments and sorts them. A bead is a
// held question, or twice unanswered, never both: a QUESTION for Monday written
// after its cards is a new question.
func (r QuestionReader) Read(ctx context.Context) (QuestionReading, error) {
	var reading QuestionReading
	seen := map[string]bool{}
	var ids []string
	add := func(id string) {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	work, err := r.Tracker.WorkInHand(ctx)
	if err != nil {
		return reading, fmt.Errorf("reading what is in hand for the questions held for Monday: %w", err)
	}
	for _, story := range liveStories(work) {
		add(story.Story.ID)
	}
	if r.Graph != nil {
		graph, err := r.Graph.BeadGraph(ctx)
		if err != nil {
			return reading, fmt.Errorf("reading the beads for the questions held for Monday: %w", err)
		}
		for _, b := range graph {
			if !strings.EqualFold(b.Status, StatusClosed) {
				add(b.ID)
			}
		}
	}
	if len(ids) == 0 {
		return reading, nil
	}
	sort.Strings(ids)
	comments, err := r.Tracker.StoriesComments(ctx, ids)
	if err != nil {
		return reading, fmt.Errorf("reading the comments for the questions held for Monday: %w", err)
	}
	for _, id := range ids {
		if question, ok := heldQuestionOf(comments[id]); ok {
			reading.Held = append(reading.Held, HeldQuestion{Bead: id, Question: question})
			continue
		}
		if r.ProvisionalAfter > 0 {
			if question, cards := cardsUnanswered(comments[id]); cards >= r.ProvisionalAfter {
				reading.Twice = append(reading.Twice, HeldQuestion{Bead: id, Question: question, Cards: cards})
			}
		}
	}
	if r.Max > 0 && len(reading.Held) > r.Max {
		r.hotFirst(ctx, work, reading.Held)
	}
	return reading, nil
}

// hotFirst puts, in place, the held questions of the hot rigs first: the rigs
// with the most open bugs and refused stories. A question whose rig is not known
// comes after the known rigs of its heat, and the rest stays in id order.
func (r QuestionReader) hotFirst(ctx context.Context, work WorkInHand, held []HeldQuestion) {
	rigOf := map[string]string{}
	heat := map[string]int{}
	for _, list := range [][]StoryDetail{liveStories(work), work.Held} {
		for _, d := range list {
			rig := d.Merged().Rig
			rigOf[d.Story.ID] = rig
			if !d.IsEpic && rig != "" && domain.IsBugStory(d.Type, d.Story.Title) {
				heat[rig]++
			}
		}
	}
	for _, o := range OpenRefusedStories(work, r.now()) {
		if rig := o.Story.Merged().Rig; rig != "" {
			heat[rig]++
		}
	}
	for i := range held {
		rig, known := rigOf[held[i].Bead]
		if !known {
			// A bead not in hand (a held one, an epic) says its rig by being read; one
			// that cannot be read has none.
			if detail, err := r.Tracker.ShowStory(ctx, held[i].Bead); err == nil {
				rig = detail.Merged().Rig
			}
		}
		held[i].Rig = rig
	}
	sort.SliceStable(held, func(a, b int) bool {
		x, y := held[a], held[b]
		if heat[x.Rig] != heat[y.Rig] {
			return heat[x.Rig] > heat[y.Rig]
		}
		if (x.Rig == "") != (y.Rig == "") {
			return y.Rig == ""
		}
		return x.Rig < y.Rig
	})
}

// QuestionListing is the questions as mw stuck --dampers prints them, after the
// alarms: every held question, and under DigestTwiceHeading each question twice
// unanswered. It reads and writes no bead.
type QuestionListing struct {
	Reader QuestionReader
}

// Text is the listing, "" when there is no question to list.
func (l QuestionListing) Text(ctx context.Context) (string, error) {
	reading, err := l.Reader.Read(ctx)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	if len(reading.Held) > 0 {
		fmt.Fprintf(&out, "Questions held for Monday (%d):\n", len(reading.Held))
		for _, line := range heldLines(reading.Held, false) {
			out.WriteString(line + "\n")
		}
	}
	if len(reading.Twice) > 0 {
		out.WriteString(DigestTwiceHeading + "\n")
		for _, line := range twiceLines(reading.Twice, false) {
			out.WriteString(line + "\n")
		}
	}
	return out.String(), nil
}

// twiceLines are the questions twice unanswered, a line each, naming how many
// cards went unanswered; short cuts each question to DigestHeldLineClip.
func twiceLines(twice []HeldQuestion, short bool) []string {
	lines := make([]string, 0, len(twice))
	for _, h := range twice {
		q := h.Question
		if short {
			q = clipRunes(q, DigestHeldLineClip)
		}
		lines = append(lines, fmt.Sprintf("- %s: %s (%d cards, no answer)", h.Bead, q, h.Cards))
	}
	return lines
}

// DigestClearer clears the card of an older digest: mw postern clear.
type DigestClearer interface {
	Run(ctx context.Context, bead, why string) error
}

// DigestReplacedWhy is the reason written on an older weekly digest bead whose
// card the new digest cleared.
func DigestReplacedWhy(date string) string {
	return "replaced by the weekly digest of " + date
}

// clearOlder clears the card of each older weekly digest bead under the parent
// that has a card sent and no ANSWER after it, with DigestReplacedWhy written on
// it; one that was answered is left alone. A card that cannot be cleared is
// said, and the digest just sent stands.
func (d Digest) clearOlder(ctx context.Context, current string) {
	if d.Clear == nil {
		return
	}
	page, found, err := d.Tracker.ShowBeadPage(ctx, d.parent())
	if err != nil || !found {
		return
	}
	var ids []string
	for _, bead := range page.Children {
		if !bead.IsEpic && !bead.Closed() && isDigest(bead) && bead.Story.ID != current {
			ids = append(ids, bead.Story.ID)
		}
	}
	if len(ids) == 0 {
		return
	}
	comments, err := d.Tracker.StoriesComments(ctx, ids)
	if err != nil {
		d.say("the cards of the older weekly digests are left: reading their comments failed: %v\n", err)
		return
	}
	why := DigestReplacedWhy(d.now().UTC().Format(time.DateOnly))
	for _, id := range ids {
		if _, cards := cardsUnanswered(comments[id]); cards == 0 {
			continue
		}
		if err := d.Clear.Run(ctx, id, why); err != nil {
			d.say("the card of %s is left: %v\n", id, err)
			continue
		}
		d.say("cleared the card of %s: %s\n", id, why)
	}
}
