package application

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Jonathan-A-White/millwright/domain"
)

// LabelDigest marks a demo the Mayor has verified himself, after writing
// VERIFIED on it, to go in the Governor's weekly digest (his Q4 A on
// mw-6ww.119).
const LabelDigest = "digest"

// DigestDefaultParent is the bead a weekly digest is filed under when none is
// named.
const DigestDefaultParent = "mw-6ww.119"

// DigestHoldOption is the digest card's second option: it changes nothing,
// and the Mayor asks which demos to hold.
const DigestHoldOption = "B: Hold, I'll name which"

// DigestVerifiedClip is how many characters of a demo's VERIFIED line the
// digest bead's description quotes.
const DigestVerifiedClip = 120

// DigestLooksGoodOption is the digest card's first, recommended option for n
// demos; with none it only closes the digest.
func DigestLooksGoodOption(n int) string {
	if n == 0 {
		return "A: Looks good"
	}
	return fmt.Sprintf("A: Looks good on all %d", n)
}

// Digest is mw digest send: every open or held, unclaimed demo labelled digest whose
// comments include one beginning VERIFIED goes on a fresh open task bead
// under Parent, and one decision card on that bead asks the Governor to take
// them all with one tap. A labelled demo with no VERIFIED comment is said in
// Out as left out and is in neither the bead nor the card.
type Digest struct {
	Tracker WorkTracker
	// Sender posts the card, as mw postern send --class decision-needed does.
	Sender PosternSender
	// Parent is the bead the digest is filed under; empty is
	// DigestDefaultParent.
	Parent string
	// Loop, when set, is where the card's Factory loop section is read from
	// (mw loop brief's inputs); nil leaves the section out.
	Loop LoopSource
	// Graph, when set, lists every open bead, to be read for the questions held
	// for Monday; nil reads only the stories in hand.
	Graph BeadGraph
	// MaxQuestions is how many held questions the card lists, the hot rigs'
	// first, ending with a '+N more' line; 0 lists them all.
	MaxQuestions int
	// ProvisionalAfter is how many cards a question may go unanswered on before
	// the card lists it under DigestTwiceHeading; 0 prints no such heading.
	ProvisionalAfter int
	// Clear, when set, clears the card of each older weekly digest that has no
	// ANSWER once the new card is sent (mw postern clear); nil clears none.
	Clear DigestClearer
	// DryRun prints the card and files and sends nothing.
	DryRun bool
	// Notes, when set, is where a send that went out marks the UTC day in
	// DigestLastKey, so the follower's weekly pass does not send it again. The
	// hand mw digest send sets it; the follower's own send leaves it nil, for
	// DigestWeekly marks the day before it sends.
	Notes interface {
		SetNote(ctx context.Context, key, value string) error
	}
	// Now dates the digest's title; nil reads the real clock.
	Now func() time.Time
	// Out is where what was done is said; nil says nothing.
	Out io.Writer
}

// DigestEntry is one demo in a digest: its full id, its title and the first
// DigestVerifiedClip characters of its VERIFIED line.
type DigestEntry struct {
	ID       string
	Title    string
	Verified string
}

// DigestReport is what one run of Digest found and did.
type DigestReport struct {
	// Listed are the verified demos the digest names, in the tracker's order.
	Listed []DigestEntry
	// LeftOut are the ids of labelled demos with no VERIFIED comment.
	LeftOut []string
	// Held are the questions held for Monday (HeldQuestion) the card carries, the
	// hot rigs' first when the card is cut at MaxQuestions.
	Held []HeldQuestion
	// Twice are the questions a card was sent for on ProvisionalAfter digests or
	// more, with no ANSWER: listed for the Mayor, who decides; mw changes nothing.
	Twice []HeldQuestion
	// Bead is the digest bead filed, and Txid the card sent on it; both empty
	// on a dry run or when there was nothing to digest.
	Bead string
	Txid string
}

// Run lists the labelled demos, files the digest bead and sends its card.
func (d Digest) Run(ctx context.Context) (DigestReport, error) {
	var report DigestReport
	labelled, err := d.labelled(ctx)
	if err != nil {
		return report, err
	}
	var demos []StoryDetail
	var ids []string
	for _, bead := range labelled {
		if bead.IsEpic || bead.Closed() || isClaimed(bead) || !isDemo(bead) {
			continue
		}
		demos = append(demos, bead)
		ids = append(ids, bead.Story.ID)
	}
	comments := map[string][]Comment{}
	if len(ids) > 0 {
		if comments, err = d.Tracker.StoriesComments(ctx, ids); err != nil {
			return report, fmt.Errorf("reading the comments of the demos labelled %s: %w", LabelDigest, err)
		}
	}
	for _, demo := range demos {
		line, ok := verifiedLine(comments[demo.Story.ID])
		if !ok {
			report.LeftOut = append(report.LeftOut, demo.Story.ID)
			continue
		}
		report.Listed = append(report.Listed, DigestEntry{
			ID: demo.Story.ID, Title: strings.TrimSpace(demo.Story.Title), Verified: clipRunes(line, DigestVerifiedClip),
		})
	}
	for _, id := range report.LeftOut {
		d.say("%s: not verified, left out\n", id)
	}
	section := d.loopSection(ctx)
	reading, err := d.heldQuestions(ctx)
	if err != nil {
		return report, err
	}
	report.Held, report.Twice = reading.Held, reading.Twice
	if len(report.Listed) == 0 && !section.hasContent() && len(report.Held) == 0 && len(report.Twice) == 0 {
		d.say("nothing to digest\n")
		return report, nil
	}

	if d.DryRun {
		card, _ := d.card(report.Listed, report.Held, report.Twice, section, "")
		d.say("dry run: would file %q under %s and send:\n%s\noptions: %s (recommended), %s\n",
			d.title(len(report.Listed)), d.parent(), card.Text, card.Options[0], card.Options[1])
		return report, nil
	}
	id, reused, err := d.unsentToday(ctx)
	if err != nil {
		return report, err
	}
	if !reused {
		story := NewStory{
			EpicID: d.parent(), Title: d.title(len(report.Listed)), Description: digestDescription(report.Listed, section.seen),
		}
		// A closed parent drops its open children off the maps (mw-gq6.1982).
		if why := UnderOpenParent(ctx, d.Tracker, &story); why != "" {
			d.say("the digest is filed %s\n", why)
		}
		if id, err = d.Tracker.CreateStory(ctx, story); err != nil {
			return report, fmt.Errorf("filing the weekly digest: %w", err)
		}
		report.Bead = id
		// CreateStory files held; the digest is open the moment it is filed.
		if err := d.Tracker.ReleaseStory(ctx, id); err != nil {
			return report, fmt.Errorf("filed %s but opening it failed: %w", id, err)
		}
		d.say("filed %s: %s\n", id, d.title(len(report.Listed)))
	} else {
		report.Bead = id
		d.say("the card of %s was not sent: sending it on that bead, not filing another\n", id)
	}
	card, cut := d.card(report.Listed, report.Held, report.Twice, section, id)
	if cut {
		// The card holds less of the questions than there are; the bead holds all.
		if err := d.Tracker.CommentOnStory(ctx, id, digestFullHeld(report.Held)); err != nil {
			return report, fmt.Errorf("filed %s but writing the full list of held questions on it failed: %w", id, err)
		}
	}
	txid, err := d.Sender.Run(ctx, card)
	if err != nil {
		// Said on the bead, so a rerun the same day sends the card on it.
		_ = d.Tracker.CommentOnStory(ctx, id, DigestUnsentPrefix+" "+firstLine(err.Error()))
		return report, fmt.Errorf("filed %s but sending its card failed: %w", id, err)
	}
	report.Txid = txid
	d.say("sent the digest card on %s: %s\n", id, txid)
	d.clearOlder(ctx, id)
	if d.Notes != nil {
		// The hand send marks the day the follower marks, so its Monday pass
		// does not send the same digest again (mw-gq6.1798).
		day := d.now().UTC().Format(time.DateOnly)
		if err := d.Notes.SetNote(ctx, DigestLastKey, day); err != nil {
			return report, fmt.Errorf("sent the digest card on %s but marking the day %s failed: %w", id, day, err)
		}
	}
	return report, nil
}

// labelled is every bead labelled digest that is open or held: the ready ones,
// then the held ones the ready read never lists (a landed demo waits held for the
// Governor's "Looks good"), each once.
func (d Digest) labelled(ctx context.Context) ([]StoryDetail, error) {
	ready, err := d.Tracker.ReadyWithLabel(ctx, LabelDigest)
	if err != nil {
		return nil, fmt.Errorf("listing the demos labelled %s: %w", LabelDigest, err)
	}
	reader, ok := d.Tracker.(HeldWithLabel)
	if !ok {
		return ready, nil
	}
	held, err := reader.HeldWithLabel(ctx, LabelDigest)
	if err != nil {
		return nil, fmt.Errorf("listing the held demos labelled %s: %w", LabelDigest, err)
	}
	seen := map[string]bool{}
	for _, bead := range ready {
		seen[bead.Story.ID] = true
	}
	for _, bead := range held {
		if !seen[bead.Story.ID] {
			seen[bead.Story.ID] = true
			ready = append(ready, bead)
		}
	}
	return ready, nil
}

// DigestCardMax is the most bytes the digest card's text may take once it is
// written as JSON, which is how a decision card carries it: a record holds
// PosternPlaintextMax, and the rest is room for the card's options, bead and
// recommendation.
const DigestCardMax = PosternPlaintextMax - 700

// DigestHeldLineClip is how many characters of a held question the card quotes
// when the questions in full would not fit one record.
const DigestHeldLineClip = 160

// DigestUnsentPrefix begins the comment a digest send leaves on its bead when
// the card could not be sent: a rerun the same day sends the card on that bead
// instead of filing a second one.
const DigestUnsentPrefix = "DIGEST CARD NOT SENT:"

// digestMoreLine is the line that ends a list cut short: how many are not
// listed, and where the whole list is.
func digestMoreLine(more int, bead string) string {
	if bead == "" {
		bead = "the digest bead"
	}
	return fmt.Sprintf("and %d more: listed on %s", more, bead)
}

// jsonBytes is how many bytes text takes inside a JSON string, quotes left out.
func jsonBytes(text string) int {
	encoded, err := json.Marshal(text)
	if err != nil {
		return len(text)
	}
	return len(encoded) - 2
}

// fitLines is the lines that fit in room bytes (as JSON) with their separators,
// whole lines from the first, and how many were left out; when some are, the
// last of what is returned is the more line for them, which fits too.
func fitLines(lines []string, room int, bead string) []string {
	return fitLinesMore(lines, room, func(more int) string { return digestMoreLine(more, bead) })
}

// fitLinesMore is fitLines with the more line worded by more, given how many
// lines were left out.
func fitLinesMore(lines []string, room int, more func(int) string) []string {
	size := 0
	for _, l := range lines {
		size += jsonBytes(l) + 2 // the newline between lines, as JSON
	}
	if size <= room {
		return lines
	}
	reserve := jsonBytes(more(len(lines))) + 2
	var kept []string
	used := 0
	for _, l := range lines {
		next := used + jsonBytes(l) + 2
		if next+reserve > room {
			break
		}
		kept = append(kept, l)
		used = next
	}
	return append(kept, more(len(lines)-len(kept)))
}

// heldLines are the held questions, a line each; short is each question cut to
// DigestHeldLineClip characters.
func heldLines(held []HeldQuestion, short bool) []string {
	lines := make([]string, 0, len(held))
	for _, h := range held {
		q := h.Question
		if short {
			if r := []rune(q); len(r) > DigestHeldLineClip {
				q = string(r[:DigestHeldLineClip]) + "…"
			}
		}
		lines = append(lines, fmt.Sprintf("- %s: %s", h.Bead, q))
	}
	return lines
}

// digestFullHeld is the comment that holds every held question in full, for the
// digest bead when its card could not.
func digestFullHeld(held []HeldQuestion) string {
	return fmt.Sprintf("Questions held for Monday (%d), in full:\n%s", len(held), strings.Join(heldLines(held, false), "\n"))
}

// card is the decision card naming each listed demo by its full id, so each
// shows as a chip, then the Factory loop section; its Bead is set to bead. The
// card is kept under one record (DigestCardMax): when the held questions in
// full would not fit they are cut to one short line each, and when they still
// would not, only as many as fit are listed, ending with how many are not and
// the digest bead that lists them. cut says the card holds less of them than
// the bead should.
func (d Digest) card(listed []DigestEntry, held, twice []HeldQuestion, section digestLoop, bead string) (req PosternSendRequest, cut bool) {
	var text string
	loop := section.text()
	loopCost := 0
	if loop != "" {
		loopCost = jsonBytes("\n\n" + loop)
	}
	if len(listed) == 0 {
		text = "Weekly digest: no factory demos this week.\nA closes this digest; B holds it and I ask."
	} else {
		lines := make([]string, 0, len(listed))
		for _, e := range listed {
			lines = append(lines, fmt.Sprintf("- %s: %s", e.ID, e.Title))
		}
		head := fmt.Sprintf("Weekly digest: %d factory demos I verified myself.\n", len(listed))
		tail := "\nA closes them all; B holds them and I ask which."
		// The demos may take half of what the card has; the bead lists them all.
		lines = fitLines(lines, (DigestCardMax-loopCost)/2-jsonBytes(head+tail), bead)
		text = head + strings.Join(lines, "\n") + tail
	}
	// The twice unanswered are laid out first, in at most half of what is left,
	// so that a long list of held questions cannot push them off the card.
	twiceText := ""
	if len(twice) > 0 {
		head := "\n\n" + DigestTwiceHeading + "\n"
		room := (DigestCardMax-loopCost-jsonBytes(text))/2 - jsonBytes(head)
		lines := twiceLines(twice, true)
		kept := fitLines(lines, room, bead)
		if len(kept) != len(lines) || kept[len(kept)-1] != lines[len(lines)-1] {
			cut = true
		}
		twiceText = head + strings.Join(kept, "\n")
	}
	if len(held) > 0 {
		head := fmt.Sprintf("\n\nQuestions held for Monday (%d):\n", len(held))
		room := DigestCardMax - loopCost - jsonBytes(text) - jsonBytes(twiceText) - jsonBytes(head)
		shown, more := capQuestions(held, d.MaxQuestions)
		moreLine := ""
		if more > 0 {
			cut = true
			moreLine = digestMoreQuestionsLine(more)
			room -= jsonBytes(moreLine) + 2
		}
		lines := heldLines(shown, false)
		if fitLinesSize(lines) > room {
			cut = true
			lines = heldLines(shown, true)
		}
		kept := fitLines(lines, room, bead)
		if len(kept) != len(lines) || kept[len(kept)-1] != lines[len(lines)-1] {
			cut = true
		}
		if moreLine != "" {
			kept = append(kept, moreLine)
		}
		text += head + strings.Join(kept, "\n")
	}
	text += twiceText
	if loop != "" {
		text += "\n\n" + loop
	}
	looksGood := DigestLooksGoodOption(len(listed))
	return PosternSendRequest{
		Class: "decision-needed", Text: text, Recommend: looksGood, Options: []string{looksGood, DigestHoldOption}, Bead: bead,
	}, cut
}

func fitLinesSize(lines []string) int {
	size := 0
	for _, l := range lines {
		size += jsonBytes(l) + 2
	}
	return size
}

// unsentToday is the open digest bead of today under the parent whose card was
// not sent (a DigestUnsentPrefix comment and no card asked after it), when
// there is one: the failed send's bead.
func (d Digest) unsentToday(ctx context.Context) (string, bool, error) {
	page, found, err := d.Tracker.ShowBeadPage(ctx, d.parent())
	if err != nil || !found {
		return "", false, nil
	}
	day := DigestTitlePrefix + " " + d.now().UTC().Format(time.DateOnly) + ":"
	var ids []string
	for _, bead := range page.Children {
		if !bead.IsEpic && !bead.Closed() && strings.HasPrefix(strings.TrimSpace(bead.Story.Title), day) {
			ids = append(ids, bead.Story.ID)
		}
	}
	if len(ids) == 0 {
		return "", false, nil
	}
	comments, err := d.Tracker.StoriesComments(ctx, ids)
	if err != nil {
		return "", false, fmt.Errorf("reading the comments of today's digest beads: %w", err)
	}
	for i := len(ids) - 1; i >= 0; i-- {
		unsent := false
		for _, c := range comments[ids[i]] {
			switch {
			case strings.HasPrefix(c.Text, DigestUnsentPrefix):
				unsent = true
			case isCardAskedComment(c.Text):
				unsent = false
			}
		}
		if unsent {
			return ids[i], true, nil
		}
	}
	return "", false, nil
}

// heldQuestions are what the QuestionReader finds in the open beads: the beads
// whose newest QUESTION for Monday comment has no ANSWER, no card sent and no
// WITHDRAWN QUESTION for Monday after it, one for each, and the twice
// unanswered. The open beads are the graph's when it is set, with the stories
// in hand.
func (d Digest) heldQuestions(ctx context.Context) (QuestionReading, error) {
	return QuestionReader{
		Tracker: d.Tracker, Graph: d.Graph, Max: d.MaxQuestions, ProvisionalAfter: d.ProvisionalAfter, Now: d.Now,
	}.Read(ctx)
}

// DigestLoopClip is how many characters of a pick's title and of an outcome's
// lesson the Factory loop section quotes.
const DigestLoopClip = 80

// DigestShareKey begins the line of a digest bead's description that records
// the investment target the digest saw, in percent: "invest_share: 33%".
const DigestShareKey = "invest_share: "

// digestLoop is the card's Factory loop section, laid out from the loop's
// inputs. The zero value is a section not read.
type digestLoop struct {
	read                   bool
	picks, verdicts, share []string
	// seen is the target in percent as the digest bead's description records
	// it; empty when the report carried no share.
	seen string
}

// hasContent says the section has a pick or a verdict: the share alone does not
// make a week worth a card.
func (s digestLoop) hasContent() bool { return len(s.picks) > 0 || len(s.verdicts) > 0 }

// text is the section under the heading "Factory loop"; empty when not read.
func (s digestLoop) text() string {
	if !s.read {
		return ""
	}
	var b strings.Builder
	b.WriteString("Factory loop\n")
	part := func(heading string, lines []string, none string) {
		b.WriteString(heading + "\n")
		if len(lines) == 0 {
			lines = []string{"  " + none}
		}
		for _, l := range lines {
			b.WriteString(l + "\n")
		}
	}
	part("PICKS", s.picks, "none filed this week")
	part("VERDICTS", s.verdicts, "none reached 14 days or recorded this week")
	part("SHARE", s.share, "no share read")
	return strings.TrimRight(b.String(), "\n")
}

// loopSection reads the Factory loop section from d.Loop. A loop that cannot be
// read is said in Out and leaves the section out, so that the demos' card still
// goes out.
func (d Digest) loopSection(ctx context.Context) digestLoop {
	if d.Loop == nil {
		return digestLoop{}
	}
	in, err := d.Loop.Gather(ctx)
	if err != nil {
		d.say("the factory loop section is left out: %v\n", err)
		return digestLoop{}
	}
	brief := ReadLoopBrief(in)
	r := in.Result
	s := digestLoop{read: true}

	picks := append([]StoryDetail(nil), in.Picks...)
	sort.SliceStable(picks, func(i, j int) bool { return picks[i].Created.Before(picks[j].Created) })
	for _, p := range picks {
		if !r.inWindowDay(p.Created.UTC().Format(LedgerDate)) {
			continue
		}
		expect := "no Expect line"
		if lines := domain.LinesBeginning(p.Acceptance, "Expect"); len(lines) > 0 {
			expect = "Expect: " + strings.TrimSpace(lines[0])
		}
		s.picks = append(s.picks, fmt.Sprintf("- %s: %s — %s", p.Story.ID, clipRunes(strings.TrimSpace(p.Story.Title), DigestLoopClip), expect))
	}

	for _, c := range brief.Verdicts.Changes {
		if c.Verdict == ChangeKept || c.Verdict == ChangeWorse {
			s.verdicts = append(s.verdicts, fmt.Sprintf("- %s %s (%s)", c.Verdict, clipRunes(strings.TrimSpace(c.Title), DigestLoopClip), c.Story))
		}
	}
	for _, swing := range brief.Verdicts.Swings {
		s.verdicts = append(s.verdicts, "- "+swing.Brief())
	}
	for _, inv := range in.Investments {
		for _, o := range inv.Outcomes {
			if r.inWindowDay(o.At.UTC().Format(LedgerDate)) {
				s.verdicts = append(s.verdicts, fmt.Sprintf("- %s %s: %s", o.Bead, o.Result,
					clipRunes(strings.Join(strings.Fields(o.Lesson), " "), DigestLoopClip)))
			}
		}
	}

	for _, line := range brief.Share.Lines {
		s.share = append(s.share, "  "+strings.TrimSpace(line))
	}
	if brief.Share.Bound != "" {
		s.share = append(s.share, "  "+brief.Share.Bound)
	}
	if r.InvestShare != nil {
		s.seen = percentText(r.InvestShare.Target)
		if was, recorded := d.previousShare(ctx); recorded && math.Abs(was-r.InvestShare.Target) > 0.05 {
			s.share = append(s.share, fmt.Sprintf("  moved to %s on %s", s.seen, d.now().UTC().Format(time.DateOnly)))
		}
	}
	return s
}

// previousShare is the investment target the newest weekly digest bead under
// the parent recorded in its description, and whether it recorded one.
func (d Digest) previousShare(ctx context.Context) (float64, bool) {
	// The parent is read as a bead and not as an epic: the default parent is a
	// task, which ShowEpic refuses.
	page, found, err := d.Tracker.ShowBeadPage(ctx, d.parent())
	if err != nil || !found {
		if err == nil {
			err = fmt.Errorf("no bead %s", d.parent())
		}
		d.say("the share the previous digest saw is not known: %v\n", err)
		return 0, false
	}
	var newest *StoryDetail
	for i, bead := range page.Children {
		if bead.IsEpic || !isDigest(bead) {
			continue
		}
		if newest == nil || !bead.Created.Before(newest.Created) {
			newest = &page.Children[i]
		}
	}
	if newest == nil {
		return 0, false
	}
	for _, line := range strings.Split(newest.Description, "\n") {
		if rest, ok := strings.CutPrefix(line, DigestShareKey); ok {
			v, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(rest), "%"), 64)
			return v, err == nil
		}
	}
	return 0, false
}

func (d Digest) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	//mw:realclock the default clock, when no Now is injected: the host's time
	return time.Now()
}

func (d Digest) title(n int) string {
	return fmt.Sprintf("Weekly digest %s: %d factory demos", d.now().UTC().Format(time.DateOnly), n)
}

func (d Digest) parent() string {
	if p := strings.TrimSpace(d.Parent); p != "" {
		return p
	}
	return DigestDefaultParent
}

func (d Digest) say(format string, args ...any) {
	if d.Out != nil {
		fmt.Fprintf(d.Out, format, args...)
	}
}

// digestDescription is the digest bead's description: each demo's full id,
// title and VERIFIED line, then the investment target the digest saw (seen, in
// percent) when there is one, for the next digest to compare. The line is not
// a listed demo (digestListed).
func digestDescription(listed []DigestEntry, seen string) string {
	var b strings.Builder
	for _, e := range listed {
		fmt.Fprintf(&b, "- %s: %s\n  %s\n", e.ID, e.Title, e.Verified)
	}
	if seen != "" {
		b.WriteString(DigestShareKey + seen + "\n")
	}
	return b.String()
}

// verifiedLine is the first line of the first comment beginning VERIFIED.
func verifiedLine(comments []Comment) (string, bool) {
	for _, c := range comments {
		if commentMarksVerified(c.Text) {
			line, _, _ := strings.Cut(strings.TrimSpace(c.Text), "\n")
			return strings.TrimSpace(line), true
		}
	}
	return "", false
}

// DigestTitlePrefix begins the title of every weekly digest bead.
const DigestTitlePrefix = "Weekly digest"

// isDigest reports whether bead is a weekly digest bead, as Digest files it.
func isDigest(bead StoryDetail) bool {
	return strings.HasPrefix(strings.TrimSpace(bead.Story.Title), DigestTitlePrefix)
}

// digestListed is the ids of the demos a digest bead's description lists, in
// order: the first word after the "- " that begins a line, as digestDescription
// writes it.
func digestListed(description string) []string {
	var ids []string
	for _, line := range strings.Split(description, "\n") {
		rest, ok := strings.CutPrefix(line, "- ")
		if !ok {
			continue
		}
		if id, _, found := strings.Cut(rest, ":"); found && strings.TrimSpace(id) != "" && !strings.ContainsAny(id, " \t") {
			ids = append(ids, id)
		}
	}
	return ids
}

// DigestJobName is the follower job that sends the weekly digest: its events'
// actor is digest@<host>, and only the home sends.
const DigestJobName = "digest"

// DigestWeekday and DigestHour are when, in UTC, the weekly digest is due:
// Monday from 11:00. PROVISIONAL, until the Governor names the hour.
const (
	DigestWeekday = time.Monday
	DigestHour    = 11
)

// DigestLastKey is the note the follower keeps the UTC day it last sent the
// digest on, so a restart on the same Monday does not send it twice.
const DigestLastKey = "digest.weekly.last"

// DigestWeekly is the follower's digest job: on DigestWeekday, from
// DigestHour UTC, once for each day, on the home only, it runs Send (mw digest
// send). The day is marked before Send runs, so a pass that dies half-way
// never files two digests.
type DigestWeekly struct {
	// Notes keeps the day of the last send.
	Notes TodoNightlyNotes
	// Home says whether this host is the home: only the home sends.
	Home func(ctx context.Context) (bool, error)
	// Send is mw digest send.
	Send func(ctx context.Context) error
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	// Err is where a pass passed over is said. A nil Err says nothing.
	Err io.Writer

	mu    sync.Mutex
	tried string // the UTC day the digest was last begun
}

func (w *DigestWeekly) now() time.Time {
	if w.Now != nil {
		return w.Now().UTC()
	}
	//mw:realclock the default clock, when no Now is injected: the host's time
	return time.Now().UTC()
}

// Job is the follower's job: no event springs it; every pass asks whether the
// digest is due.
func (w *DigestWeekly) Job() SpringJob {
	return SpringJob{
		Name: DigestJobName,
		// A failed week's digest is told to the Mayor (mw-gq6.531).
		TellFailure: true,
		Probe: func(ctx context.Context) (string, bool) {
			if w.due(ctx) {
				return ClockReason, true
			}
			return "", false
		},
		Run: w.run,
	}
}

// due reports whether the digest is to be sent now: it is DigestWeekday from
// DigestHour, none has been sent today, and this is the home. The home is
// asked last, for it reads a file in the vault.
func (w *DigestWeekly) due(ctx context.Context) bool {
	return w.whyNotDue(ctx) == ""
}

// whyNotDue says in a few words why the digest is not to be sent now, "" when
// it is.
func (w *DigestWeekly) whyNotDue(ctx context.Context) string {
	now := w.now()
	if now.Weekday() != DigestWeekday || now.Hour() < DigestHour {
		return fmt.Sprintf("not sent: it is not yet %s %02d:00Z", DigestWeekday, DigestHour)
	}
	day := now.Format(time.DateOnly)
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.tried == day {
		return "not sent: the digest of " + day + " was already begun"
	}
	last, err := w.Notes.Note(ctx, DigestLastKey)
	if err != nil {
		w.say("mw events follow: reading the day of the last weekly digest: %v\n", err)
		return "not sent: reading the day of the last digest failed: " + firstLine(err.Error())
	}
	if strings.TrimSpace(last) == day {
		w.tried = day
		return "not sent: the digest of " + day + " was already begun"
	}
	at, err := w.Home(ctx)
	if err != nil {
		return "not sent: asking whether this is the home failed: " + firstLine(err.Error())
	}
	if !at {
		return "not sent: this host is not the home"
	}
	return ""
}

// run sends the digest if it is due, marking the day first.
func (w *DigestWeekly) run(ctx context.Context) error {
	if why := w.whyNotDue(ctx); why != "" {
		return SkippedPass(why)
	}
	day := w.now().Format(time.DateOnly)
	w.mu.Lock()
	w.tried = day
	w.mu.Unlock()
	if err := w.Notes.SetNote(ctx, DigestLastKey, day); err != nil {
		return fmt.Errorf("marking the day of the weekly digest: %w", err)
	}
	return unmarkDayIfCutShort(ctx, w.Notes, DigestLastKey, w.Send(ctx), func() {
		w.mu.Lock()
		w.tried = ""
		w.mu.Unlock()
	})
}

func (w *DigestWeekly) say(format string, args ...any) {
	if w.Err != nil {
		fmt.Fprintf(w.Err, format, args...)
	}
}
