package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/domain/events"
)

// talkRecordClass is the clear class of a talk turn, postern's
// docs/protocol.md section 20.
const talkRecordClass = "talk"

// PosternTalkClass is talkRecordClass for a caller outside application, such
// as the contract test of infrastructure/postern.
const PosternTalkClass = talkRecordClass

// TalkWaitCursorKey is the note key TalkWait keeps its cursor under: the
// highest sequence number of every record it has paged past. It is its own, so
// that the postern inbox's cursor and this one never move each other.
const TalkWaitCursorKey = "postern.talk.cursor"

// TalkWaitChannelKey is the note key holding how the Governor's newest talk or
// call record came: PosternChannelChain when its txid is bare, and
// PosternChannelDirect when it is "direct:<id>". mw talk call reads it, to
// answer a record that came by chain on chain too.
const TalkWaitChannelKey = "postern.talk.channel"

// TalkWaitMailKey is the note key holding the ids of the Deputy's mail to the
// Mayor already reported, one to a line, so a message is reported once.
const TalkWaitMailKey = "postern.talk.mail"

// DefaultTalkWaitLimit is how long mw talk wait waits when nothing sets its
// limit: contrib/mail-wait's own.
const DefaultTalkWaitLimit = 3000 * time.Second

// DefaultTalkWaitMinBackoff and DefaultTalkWaitMaxBackoff bound the pause
// before TalkWait opens a stream again: it doubles from the first to the second.
const (
	DefaultTalkWaitMinBackoff = 500 * time.Millisecond
	DefaultTalkWaitMaxBackoff = 15 * time.Second
)

// PosternEvent is one event of the postern backend's event stream, GET
// /api/events (postern's docs/api.md): a hello, sent once on connect, with the
// index's latest sequence number as Seq; a message, a record was indexed, with
// its sequence number as Seq; an ideas-only, a key's Ideas only turned on or
// off or its end moved, with the Key, whether it is On and, if so, the Unix
// second it runs Until. The adapter reports no other kind.
type PosternEvent struct {
	Kind string
	Seq  int64

	Key   string
	On    bool
	Until int64
}

// The kinds of PosternEvent.
const (
	PosternEventHello     = "hello"
	PosternEventMessage   = "message"
	PosternEventIdeasOnly = "ideas-only"
)

// PosternStream is the port to the postern backend's event stream. The real
// adapter is infrastructure/postern's HTTP; there is no fake, the feature runs
// the real adapter against a backend that speaks server-sent events.
type PosternStream interface {
	// Events holds the stream open and calls onEvent for each event, in order,
	// until onEvent returns an error (which Events returns as it is), the
	// connection ends or fails (an error saying so), or ctx is done (ctx's
	// error). It never reports a clean end: a stream that closes is an error,
	// for the caller to open again.
	Events(ctx context.Context, onEvent func(PosternEvent) error) error
}

// TalkTurn is the plaintext of a talk record, postern's docs/protocol.md
// section 20.
type TalkTurn struct {
	Talk struct {
		ID   string `json:"id"`
		Turn int    `json:"turn"`
	} `json:"talk"`
	Text  string `json:"text"`
	Role  string `json:"role"`
	Model string `json:"model"`
	Cut   bool   `json:"cut"`
	// Part and Parts say that this record is part Part of Parts of one turn,
	// sent in parts because the whole is over what one record holds; both are
	// zero for a turn sent whole.
	Part  int `json:"part,omitempty"`
	Parts int `json:"parts,omitempty"`
	// Links are bead ids the Governor may want to open from the answer, sent
	// beside the text and never in it. Absent when there are none.
	Links []string `json:"links,omitempty"`
	// About is what the talk was opened from, a card, a thread or a prompt:
	// the Mayor's first answer is about it. Nil when the record carries none.
	About *TalkAbout `json:"about,omitempty"`
	// Attachment is a picture the Governor sent with the turn, a blob of the
	// same shape as a message's file (section 8). Nil when there is none.
	Attachment *PosternAttachment `json:"attachment,omitempty"`
	// Attachments are the files of a turn that carries two or more: Postern
	// writes one file as Attachment and several as Attachments (mw-gq6.802).
	Attachments []*PosternAttachment `json:"attachments,omitempty"`
}

// files is every file t carries: Attachments when present, else the single
// Attachment.
func (t TalkTurn) files() []*PosternAttachment {
	if len(t.Attachments) > 0 {
		return t.Attachments
	}
	if t.Attachment != nil {
		return []*PosternAttachment{t.Attachment}
	}
	return nil
}

// TalkAbout is the optional about field of a talk record: the kind of thing the
// talk was opened from ("bead"), its id and its title.
type TalkAbout struct {
	Kind  string `json:"kind"`
	ID    string `json:"id"`
	Title string `json:"title"`
}

// The roles of a talk record.
const (
	TalkRoleTurn = "turn"
	TalkRoleEnd  = "end"
)

// TalkWait is a zero-token wait for the Governor's next word in a talk, for
// the Mayor's harness to run in the background. It holds the event stream open
// and, on a message event, pages the records since its own cursor. It ends at
// the first talk record the Governor sent the Mayor's key — a turn, or the end
// of the talk — or the first call record he sent it — a request, or a later on
// a ring — printing it, the time from the event to the print, and any new
// mail the Deputy sent the Mayor. It ends on Limit with nothing to say. It
// spends no model: it is the Mayor's harness that wakes on its exit.
type TalkWait struct {
	Stream  PosternStream
	Postern Postern
	Cipher  Cipher
	Keys    PosternKeyFile
	// Memory keeps the cursor and the Deputy mail already reported.
	Memory PosternNotes
	// Mailbox is read for the Deputy's mail to the Mayor; it marks nothing
	// read. Nil reports none.
	Mailbox Mailbox

	// Transcriber, when set, hears a voice note before its notice is printed
	// (bounded by TalkWaitHearLimit), so that the notice carries the words
	// (mw-gq6.301). AttachmentDir is where the decrypted audio is written.
	// Nil prints "words to follow" for a note whose transcript is not known.
	Transcriber   PosternTranscriber
	AttachmentDir string

	// Threads, when set, is told the channel of each message the wait prints
	// and of the post it answers, so that the answer line printed under it,
	// mw postern send --re, finds the root's channel (mw-gq6.435). Nil
	// remembers none.
	Threads PosternThreadIndex

	// Log, when set, is the home's event log, which the wait looks at once a
	// second, spending no token, for the Mayor's handover (mw-jrx0s.11). A
	// handover to another window than Self ends the wait at once with
	// "handed over at N": the old Mayor answers nothing after N, so a turn
	// the wait had not yet handed on is left unprinted and the talk cursor
	// unmoved, for the successor to read from. Nil is no look.
	Log EventLog
	// Self is the name of the window the wait runs in, empty when it is not
	// known: a wait that does not know its window is the old Mayor's.
	Self string
	// HandoverEvery is the wait between two looks at the log; zero is
	// DefaultEventWaitEvery.
	HandoverEvery time.Duration

	// GovernorKey is the Governor's compressed public key, hex — config
	// postern_governor_key. Only a verified record from it ends the wait.
	GovernorKey string

	// Ideas, when set, is the Governor's Ideas only: while it is on, a turn, a
	// call request or a message of his is kept in the held file and answered
	// 'Recorded for after <time>' at zero tokens, and the wait goes on. The wait
	// says it is on as it starts and as it ends on its limit, and keeps the
	// mode's note level from the stream's ideas-only events. Nil is no such mode.
	Ideas *IdeasOnlyMode
	// Tracker, when set, tells the wait which beads are the Governor's to-dos:
	// what he sends about one is not kept as an idea, and so ends the wait as
	// it would outside Ideas only. Nil keeps every message of his.
	Tracker WorkTracker
	// Graph, when set, lets the Tracker's to-dos include the ones that wait on
	// an unfinished story (openTodoCards).
	Graph BeadGraph
	// Release, when set, gives the Governor's ideas back when Ideas only ends,
	// by the stream's event or by the clock: the wait then ends printing them.
	// Nil leaves them held, and the wait on.
	Release *IdeasOnlyRelease
	// Lock, when set, is taken around keeping one record, so that the wait and
	// the postern inbox's hook never keep, or answer, the same one together.
	Lock HostLock

	// PartsWait is how long after the first part of a turn sent in parts the
	// wait holds for the rest before it prints what came; zero is
	// DefaultTalkWaitPartsWait.
	PartsWait time.Duration

	// PartsTimer, when set, starts the timer PartsWait is for: it is given the
	// wait and what to do when it is over, and returns what stops it. Nil is
	// the real clock's time.AfterFunc. A test of a part that never comes sets
	// it, and lets the timer go once the parts it sent are held, so that how
	// fast the host delivers them cannot end the wait early.
	PartsTimer func(wait time.Duration, fire func()) (stop func())

	// Limit is how long to wait; zero is DefaultTalkWaitLimit. MinBackoff and
	// MaxBackoff bound the pause before the stream is opened again; zero is
	// each one's default.
	Limit      time.Duration
	MinBackoff time.Duration
	MaxBackoff time.Duration

	// LimitTimer, when set, starts the timer Limit is for: it is given the
	// limit and what to do when it is over, and returns what stops it. Nil is
	// the real clock's context.WithTimeout. A test of a wait that must come to
	// its limit sets it, and lets the limit go once the wait has heard what was
	// sent, so that how fast the host delivers it cannot end the wait first.
	LimitTimer func(limit time.Duration, fire func()) (stop func())

	// Now is the clock; the zero value reads the real one.
	Now func() time.Time

	// Out gets what the wait ends on. Err gets what went wrong on the way and
	// was waited out: a stream that dropped, a record that would not decrypt.
	Out io.Writer
	Err io.Writer
}

// TalkWaitReport is how a wait ended: Turn and Call are both nil when it ended
// on its limit.
type TalkWaitReport struct {
	Turn *TalkTurn
	// Call is the Governor's call record the wait ended on, a request or a
	// later; CallTxid is its txid.
	Call     *CallRecord
	CallTxid string
	// IndexToPrint is the time from the event that told the wait of the turn
	// to the moment it printed it.
	IndexToPrint time.Duration
	// HandedOver is the handover that ended the wait, nil when it ended on
	// anything else.
	HandedOver *events.Handover
	// Mail is the Deputy's new mail to the Mayor.
	Mail []Message
	// Postern is the new postern messages for the Mayor's key the wait ended
	// on, or that came with the turn it ended on.
	Postern []PosternInboxMessage
	// Released is the Governor's ideas the wait gave back when Ideas only
	// ended, nil when it ended on anything else.
	Released *IdeasOnlyReleased
}

// errIdeasEnded ends the stream, or is the cause the wait's context is ended
// with, once Ideas only has ended and its ideas have been given back.
var errIdeasEnded = errors.New("Ideas only ended and its ideas were given back")

// errTalkHeard ends the stream once there is something to report: the
// Governor's turn, or a new postern message.
var errTalkHeard = errors.New("the Governor's turn or a new postern message was heard")

// withLimit is ctx ended by the limit: by the real clock's deadline, or when
// LimitTimer is set, when it fires. Either way context.Cause says it was the
// limit (limitCame).
func (w TalkWait) withLimit(ctx context.Context, limit time.Duration) (context.Context, context.CancelFunc) {
	if w.LimitTimer == nil {
		return context.WithTimeout(ctx, limit)
	}
	ctx, end := context.WithCancelCause(ctx)
	stop := w.LimitTimer(limit, func() { end(context.DeadlineExceeded) })
	return ctx, func() {
		stop()
		end(context.Canceled)
	}
}

// limitCame reports whether ctx ended on the wait's limit.
func limitCame(ctx context.Context) bool {
	return ctx.Err() != nil && errors.Is(context.Cause(ctx), context.DeadlineExceeded)
}

// Run waits for the Governor's next talk record, or the limit.
func (w TalkWait) Run(ctx context.Context) (TalkWaitReport, error) {
	if err := w.wired(); err != nil {
		return TalkWaitReport{}, err
	}
	limit := w.Limit
	if limit <= 0 {
		limit = DefaultTalkWaitLimit
	}
	minBackoff, maxBackoff := w.MinBackoff, w.MaxBackoff
	if minBackoff <= 0 {
		minBackoff = DefaultTalkWaitMinBackoff
	}
	if maxBackoff < minBackoff {
		maxBackoff = max(minBackoff, DefaultTalkWaitMaxBackoff)
	}
	started := w.now()
	ctx, cancel := w.withLimit(ctx, limit)
	defer cancel()
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)

	watch := HandoverWatch{Log: w.Log, Seat: MayorSeat, Self: w.Self}
	var logStart uint64
	if w.Log != nil {
		head, err := w.Log.Head(ctx)
		if err != nil {
			return TalkWaitReport{}, err
		}
		logStart = head
		go watchHandover(ctx, watch, head, w.HandoverEvery, stop)
	}

	cursor, known, err := w.readCursor(ctx)
	if err != nil {
		return TalkWaitReport{}, err
	}
	run := &talkWaitRun{TalkWait: w, ctx: ctx, cursor: cursor, known: known, saved: -1, watch: watch, logStart: logStart}
	if known {
		run.saved = cursor
	}
	defer func() {
		if run.partsTimer != nil {
			run.partsTimer()
		}
		if run.postTimer != nil {
			run.postTimer()
		}
	}()
	run.ideasStart(ctx)
	if run.ideasDue(ctx) && run.giveBackIdeas(false) {
		return run.ideasEnded(ctx)
	}
	if run.Release != nil && run.Ideas != nil {
		go run.watchIdeasEnd(ctx, stop)
	}

	backoff := minBackoff
	for {
		if run.partsLate() && run.hearParts(w.now()) {
			return run.finish(ctx)
		}
		if run.postsLate() && run.releasePosts() {
			return run.finish(ctx)
		}
		streamCtx, endStream := context.WithCancelCause(ctx)
		run.watchStream(endStream)
		err := w.Stream.Events(streamCtx, run.onEvent)
		endStream(nil)
		if ctx.Err() == nil && !errors.Is(err, errTalkHeard) && !errors.Is(err, errIdeasEnded) && run.partsLate() {
			// The rest of a turn sent in parts did not come in time.
			if run.hearParts(w.now()) {
				return run.finish(ctx)
			}
			continue
		}
		if ctx.Err() == nil && !errors.Is(err, errTalkHeard) && !errors.Is(err, errIdeasEnded) && run.postsLate() {
			// The rest of a postern message sent in parts did not come in time.
			if run.releasePosts() {
				return run.finish(ctx)
			}
			continue
		}
		switch {
		case errors.Is(err, errTalkHeard):
			return run.finish(ctx)
		case errors.Is(err, errIdeasEnded):
			return run.ideasEnded(ctx)
		case ctx.Err() != nil:
			if errors.Is(context.Cause(ctx), errIdeasEnded) {
				return run.ideasEnded(ctx)
			}
			var handed *talkHandedOver
			if errors.As(context.Cause(ctx), &handed) {
				return run.handedOver(handed.h), nil
			}
			if limitCame(ctx) && run.parts != nil && run.Ideas == nil {
				// The limit came with a turn half heard: say what came.
				if run.hearParts(w.now()) {
					return run.finish(ctx)
				}
			}
			if limitCame(ctx) && len(run.postParts) > 0 && run.Ideas == nil {
				// The limit came with a message half heard: say what came.
				if run.releasePosts() {
					return run.finish(ctx)
				}
			}
			if err := run.save(context.WithoutCancel(ctx)); err != nil {
				return TalkWaitReport{}, err
			}
			if !limitCame(ctx) {
				return TalkWaitReport{}, ctx.Err()
			}
			run.settleRing(context.WithoutCancel(ctx), false)
			w.printf(w.Out, "No talk turn by %s; the wait ended on its time limit (%s). Arm it again.\n",
				w.now().UTC().Format(time.RFC3339), w.now().Sub(started).Round(time.Second))
			run.ideasEnd(ctx)
			return TalkWaitReport{}, nil
		}
		w.printf(w.Err, "mw talk wait: %v; opening the stream again in %s\n", err, backoff)
		select {
		case <-ctx.Done():
		case <-time.After(backoff):
		}
		if run.connected {
			backoff = minBackoff
		} else {
			backoff = min(backoff*2, maxBackoff)
		}
		run.connected = false
	}
}

// talkHandedOver is why a wait's context was ended: the seat was handed over.
type talkHandedOver struct{ h events.Handover }

func (e *talkHandedOver) Error() string { return HandedOverLine(e.h) }

// watchHandover looks at the log every `every` for a handover that ends this
// window's session, and ends ctx with it as the cause when it finds one. It
// reads the head only, until the head has moved.
func watchHandover(ctx context.Context, watch HandoverWatch, since uint64, every time.Duration, stop context.CancelCauseFunc) {
	if every <= 0 {
		every = DefaultEventWaitEvery
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
		head, err := watch.Log.Head(ctx)
		if err != nil || head <= since {
			continue
		}
		evs, err := watch.Log.Since(ctx, since)
		if err != nil {
			continue
		}
		if len(evs) > 0 {
			since = evs[len(evs)-1].Seq
		}
		if _, h, ok := watch.Ends(evs); ok {
			stop(&talkHandedOver{h})
			return
		}
	}
}

// talkWaitRun is what one Run carries from stream to stream.
type talkWaitRun struct {
	TalkWait
	// watch and logStart are the look at the log for a handover, and the
	// head it began at.
	watch    HandoverWatch
	logStart uint64
	ctx      context.Context
	cursor   int64
	// known is whether the cursor has ever been set, here or on an earlier
	// run; a first run takes the stream's head as its cursor.
	known bool
	// saved is the cursor as it stands in Memory, -1 when it holds none.
	saved     int64
	connected bool

	// ideaState is the Governor's Ideas only as the wait last knew it; the
	// stream's events and the clock's watch both read and write it, under ideaMu.
	ideaMu    sync.Mutex
	ideaState IdeasOnlyState
	// gaveBack is the release that ended the wait, set before it is ended.
	gaveBack *IdeasOnlyReleased

	// turn is the Governor's turn the wait ends on, nil when it ends on new
	// postern messages alone; posts are those messages, the ones the wait
	// paged past before it reached the turn included.
	turn    *TalkTurn
	turnSeq int64
	// missing is the lines saying which parts of the turn did not come, ""
	// when it came whole.
	missing  string
	turnTxid string
	call     *CallRecord
	callTxid string
	// channel is how the Governor's record the wait ends on came, empty when
	// it ends on none.
	channel   string
	posts     []PosternInboxMessage
	heardAt   time.Time
	printedAt time.Time

	// parts is the turn sent in parts that the wait is still hearing, nil
	// when it is hearing none; partsTimer is the PartsWait that ends it, and
	// partsDue and endStream, under partsMu, are what the timer sets and ends.
	parts      *talkParts
	partsTimer func()
	partsMu    sync.Mutex
	partsDue   bool
	endStream  context.CancelCauseFunc

	// postParts are the postern messages sent in parts whose rest the wait is
	// still hearing, by sender and split, in the order their first part came;
	// postTimer is the PartsWait that ends it, and postDue, under partsMu, is
	// what it sets.
	postParts map[string][]PosternInboxMessage
	postOrder []string
	postTimer func()
	postDue   bool
}

// errTalkPartsDue ends the stream when the rest of a turn sent in parts did
// not come within PartsWait.
var errTalkPartsDue = errors.New("the rest of a turn sent in parts did not come in time")

// watchStream says which stream the parts timer ends; a timer that fired
// before there was one ends this one at once.
func (r *talkWaitRun) watchStream(end context.CancelCauseFunc) {
	r.partsMu.Lock()
	defer r.partsMu.Unlock()
	r.endStream = end
	if r.partsDue || r.postDue {
		end(errTalkPartsDue)
	}
}

// partsLate reports whether the timer of the turn being heard in parts has fired.
func (r *talkWaitRun) partsLate() bool {
	r.partsMu.Lock()
	defer r.partsMu.Unlock()
	return r.parts != nil && r.partsDue
}

// postsLate reports whether the timer of the postern messages being heard in
// parts has fired.
func (r *talkWaitRun) postsLate() bool {
	r.partsMu.Lock()
	defer r.partsMu.Unlock()
	return len(r.postParts) > 0 && r.postDue
}

// holdPost takes one part of a postern message sent in parts. Once every part
// has come the message is joined and noted as any postern message is; until
// then the wait goes on, for PartsWait from the first part of any.
func (r *talkWaitRun) holdPost(message PosternInboxMessage) {
	key := message.From + "\x00" + message.Split
	if r.postParts == nil {
		r.postParts = map[string][]PosternInboxMessage{}
	}
	if _, held := r.postParts[key]; !held {
		r.postOrder = append(r.postOrder, key)
	}
	r.postParts[key] = append(r.postParts[key], message)
	if len(r.postParts[key]) >= message.Parts {
		if joined, _ := joinPosternParts(r.postParts[key], r.now()); len(joined) == 1 && joined[0].Missing == "" {
			r.noteJoinedPost(key, joined[0])
			return
		}
	}
	r.partsMu.Lock()
	defer r.partsMu.Unlock()
	if r.postTimer != nil {
		return
	}
	wait := r.PartsWait
	if wait <= 0 {
		wait = DefaultTalkWaitPartsWait
	}
	r.postTimer = r.startPartsTimer(wait, func() {
		r.partsMu.Lock()
		defer r.partsMu.Unlock()
		r.postDue = true
		if r.endStream != nil {
			r.endStream(errTalkPartsDue)
		}
	})
}

// noteJoinedPost drops the parts held under key and notes message, their join,
// as any postern message for the Mayor that the wait ends on, unless it is the
// Governor's and kept for Ideas only.
func (r *talkWaitRun) noteJoinedPost(key string, message PosternInboxMessage) {
	delete(r.postParts, key)
	r.postOrder = slices.DeleteFunc(r.postOrder, func(k string) bool { return k == key })
	if len(r.postParts) == 0 && r.postTimer != nil {
		r.postTimer()
		r.partsMu.Lock()
		r.postTimer, r.postDue = nil, false
		r.partsMu.Unlock()
	}
	if r.keepsMessage(message) || r.appliedNotUnread(message) {
		return
	}
	r.posts = append(r.posts, message)
	if err := rememberChannelOf(r.Threads, message); err != nil {
		r.printf(r.Err, "mw talk wait: %v\n", err)
	}
}

// releasePosts notes every message still held in parts as what came, naming
// each part that did not, and reports whether the wait now ends on a postern
// message.
func (r *talkWaitRun) releasePosts() bool {
	for _, key := range slices.Clone(r.postOrder) {
		if joined, _ := joinPosternParts(r.postParts[key], r.now()); len(joined) == 1 {
			r.noteJoinedPost(key, joined[0])
		}
	}
	return len(r.posts) > 0
}

// startPartsTimer starts a timer of wait that does fire, by PartsTimer when
// there is one, and returns what stops it.
func (r *talkWaitRun) startPartsTimer(wait time.Duration, fire func()) func() {
	if r.PartsTimer != nil {
		return r.PartsTimer(wait, fire)
	}
	timer := time.AfterFunc(wait, fire)
	return func() { timer.Stop() }
}

// armParts starts the wait for the rest of a turn whose first part has come.
func (r *talkWaitRun) armParts() {
	wait := r.PartsWait
	if wait <= 0 {
		wait = DefaultTalkWaitPartsWait
	}
	r.partsTimer = r.startPartsTimer(wait, func() {
		r.partsMu.Lock()
		defer r.partsMu.Unlock()
		r.partsDue = true
		if r.endStream != nil {
			r.endStream(errTalkPartsDue)
		}
	})
}

// hearParts makes of the parts that have come the Governor's turn, whole or,
// with the lines for what is missing, half; it reports whether the wait ends on
// it. A turn kept for after Ideas only is not heard, and the wait goes on.
func (r *talkWaitRun) hearParts(arrived time.Time) bool {
	heard := r.parts
	r.parts = nil
	r.partsTimer()
	r.partsMu.Lock()
	r.partsDue = false
	r.partsMu.Unlock()
	turn := heard.joined()
	if r.keepTurn(heard.first, turn) {
		return false
	}
	r.turn, r.turnSeq, r.turnTxid, r.heardAt = turn, heard.first.Seq, heard.first.Txid, arrived
	r.channel = recordChannel(heard.first.Txid)
	r.missing = heard.missingLines()
	return true
}

// onEvent handles one event: a hello puts a first run's cursor at the head,
// and, like a message, pages the records since the cursor.
func (r *talkWaitRun) onEvent(event PosternEvent) error {
	arrived := r.now()
	switch event.Kind {
	case PosternEventIdeasOnly:
		was := r.ideasOn()
		r.ideasEvent(event)
		if was && !r.ideasOn() && r.Release != nil && r.giveBackIdeas(false) {
			return errIdeasEnded
		}
		return nil
	case PosternEventHello:
		r.connected = true
		if r.Ideas != nil && r.known {
			// A stream opened again may have missed the mode turning on or off.
			was := r.ideasOn()
			r.refreshIdeas(r.ctx)
			if was && !r.ideasOn() && r.Release != nil && r.giveBackIdeas(false) {
				return errIdeasEnded
			}
		}
		if !r.known {
			r.cursor, r.known = event.Seq, true
			return nil
		}
	case PosternEventMessage:
	default:
		return nil
	}
	return r.page(arrived)
}

// page reads the records since the cursor, oldest first, moving the cursor past
// each, and stops at the first talk record the Governor sent the Mayor. Along
// the way it notes each postern message for the Mayor's key that the postern
// inbox has not read; if the page ends on no turn, those messages end the wait,
// and a turn found on the page always wins over them.
func (r *talkWaitRun) page(arrived time.Time) error {
	records, err := r.Postern.Messages(r.ctx, r.cursor)
	if err != nil {
		// Waited out, like a dropped stream: the next event pages from the
		// same cursor again.
		r.printf(r.Err, "mw talk wait: reading the records since %d: %v\n", r.cursor, err)
		return nil
	}
	pubKey, _, err := r.Keys.PublicKey()
	if err != nil {
		return err
	}
	privKey, err := r.Keys.PrivateKeyWIF()
	if err != nil {
		return err
	}
	inboxCursor := int64(-1) // read once, when a record that could be unread mail turns up
	for _, record := range records {
		if record.Seq <= r.cursor {
			continue
		}
		if record.Class == callRecordClass && record.To == pubKey {
			if call, ok := r.governorsCall(record, privKey); ok {
				if r.keepCall(record, call) {
					r.cursor = record.Seq
					continue
				}
				r.call, r.callTxid, r.heardAt = call, record.Txid, arrived
				r.channel = recordChannel(record.Txid)
				r.cursor = record.Seq
				return errTalkHeard
			}
		} else if record.Class == talkRecordClass && record.To == pubKey {
			turn, ok := r.governorsTurn(record, privKey)
			if ok {
				if r.parts != nil && !r.parts.is(turn) && r.hearParts(arrived) {
					// Another turn begins: the half heard is the Governor's word first.
					r.cursor = record.Seq - 1
					return errTalkHeard
				}
				if turn.inParts() {
					if r.parts == nil {
						r.parts = newTalkParts(record, turn)
						r.armParts()
					}
					r.parts.add(turn)
					r.cursor = record.Seq
					if r.parts.complete() && r.hearParts(arrived) {
						return errTalkHeard
					}
					continue
				}
				if r.keepTurn(record, turn) {
					r.cursor = record.Seq
					continue
				}
				r.turn, r.turnSeq, r.turnTxid, r.heardAt = turn, record.Seq, record.Txid, arrived
				r.channel = recordChannel(record.Txid)
				r.cursor = record.Seq
				return errTalkHeard
			}
		} else if record.Class != talkRecordClass && record.To == pubKey {
			if inboxCursor < 0 {
				if inboxCursor, err = r.inboxCursor(); err != nil {
					return err
				}
			}
			if record.Seq > inboxCursor {
				if message, ok := r.unreadMessage(record, privKey); ok && message.Split != "" {
					r.holdPost(message)
				} else if ok && !r.keepsMessage(message) && !r.appliedNotUnread(message) {
					r.posts = append(r.posts, message)
					if err := rememberChannelOf(r.Threads, message); err != nil {
						r.printf(r.Err, "mw talk wait: %v\n", err)
					}
				}
			}
		}
		r.cursor = record.Seq
	}
	if len(r.posts) > 0 && r.parts == nil && len(r.postParts) == 0 {
		r.heardAt = arrived
		return errTalkHeard
	}
	return nil
}

// recordChannel is how a record came, by its txid: a direct one is
// "direct:<id>", one from the chain a bare txid.
func recordChannel(txid string) string {
	if strings.HasPrefix(txid, "direct:") {
		return PosternChannelDirect
	}
	return PosternChannelChain
}

// inboxCursor is the postern inbox's own cursor, the mark of what mw postern
// inbox has read: a message at or below it is read. It is only read, never
// moved. Zero when the inbox has never read.
func (r *talkWaitRun) inboxCursor() (int64, error) {
	saved, err := r.Memory.Note(r.ctx, PosternCursorKey)
	if err != nil {
		return 0, err
	}
	if saved == "" {
		return 0, nil
	}
	cursor, err := strconv.ParseInt(saved, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("the postern inbox cursor is %q, not a whole number: %w", saved, err)
	}
	return cursor, nil
}

// unreadMessage reads record, a non-talk record for the Mayor's key, as the
// postern inbox would. One that would not decrypt is said on Err and passed
// over, as a talk record that would not is.
func (r *talkWaitRun) unreadMessage(record PosternRecord, privKey string) (PosternInboxMessage, bool) {
	text, envelopeFrom, err := r.Cipher.Decrypt(privKey, record.Ciphertext)
	if err != nil {
		r.printf(r.Err, "mw talk wait: record %d (%s) would not decrypt: %v\n", record.Seq, record.Txid, err)
		return PosternInboxMessage{}, false
	}
	from, verified, signerChecked := posternVerifySender(envelopeFrom, record.From, record.Signer)
	thread, display, threadIsBead, attachment, attachments := posternThreadAndText(record.Class, text)
	split, part, parts := posternSplitOf(record.Class, text)
	return PosternInboxMessage{
		Split: split, Part: part, Parts: parts,
		Seq: record.Seq, Txid: record.Txid, Class: record.Class,
		From: from, Verified: verified, SignerChecked: signerChecked,
		Ts: record.Ts, Text: display, Thread: thread, ThreadIsBead: threadIsBead,
		Attachment: attachment, Attachments: attachments, Re: posternReOf(text),
	}, true
}

// governorsTurn reads record as a talk record the Governor sent: its envelope's
// sender, the one the cipher binds, is the Governor's key, and so is what the
// payload and the signer say. A record that is not, or is not a turn or an
// end, is not the Governor's word.
func (r *talkWaitRun) governorsTurn(record PosternRecord, privKey string) (*TalkTurn, bool) {
	text, ok := r.governorsPlaintext(record, privKey)
	if !ok {
		return nil, false
	}
	var turn TalkTurn
	if json.Unmarshal([]byte(text), &turn) != nil || turn.Talk.ID == "" {
		return nil, false
	}
	if turn.Role != TalkRoleTurn && turn.Role != TalkRoleEnd {
		return nil, false
	}
	return &turn, true
}

// governorsPlaintext decrypts record and returns its plaintext when its
// envelope's sender, the one the cipher binds, is the Governor's key, and so is
// what the payload and the signer say. One that would not decrypt is said on
// Err and passed over.
func (r *talkWaitRun) governorsPlaintext(record PosternRecord, privKey string) (string, bool) {
	text, envelopeFrom, err := r.Cipher.Decrypt(privKey, record.Ciphertext)
	if err != nil {
		r.printf(r.Err, "mw talk wait: record %d (%s) would not decrypt: %v\n", record.Seq, record.Txid, err)
		return "", false
	}
	from, verified, _ := posternVerifySender(envelopeFrom, record.From, record.Signer)
	if !verified || from != r.GovernorKey {
		return "", false
	}
	return text, true
}

// governorsCall reads record as a call record the Governor sent: a request
// with its words, or a later naming the ring it puts off. Anything else, a
// ring included, is not his word to the Mayor.
func (r *talkWaitRun) governorsCall(record PosternRecord, privKey string) (*CallRecord, bool) {
	text, ok := r.governorsPlaintext(record, privKey)
	if !ok {
		return nil, false
	}
	var call CallRecord
	if json.Unmarshal([]byte(text), &call) != nil {
		return nil, false
	}
	switch call.Role {
	case CallRoleRequest:
		if call.At == 0 {
			call.At = record.Ts.Unix()
		}
	case CallRoleLater:
		if call.RingTxid == "" {
			return nil, false
		}
	default:
		return nil, false
	}
	return &call, true
}

// finish prints the turn or the call, if there is one, then the new postern messages and the
// Deputy's mail, and saves the cursor.
func (r *talkWaitRun) finish(ctx context.Context) (TalkWaitReport, error) {
	// A turn the Governor sent after the handover is the successor's, even
	// when the look at the log has not come round to it yet.
	if r.Log != nil {
		if h, ok, err := r.watch.Since(context.WithoutCancel(ctx), r.logStart); err == nil && ok {
			return r.handedOver(h), nil
		}
	}
	// A turn or a call the wait ends on does not wait for the rest of a
	// message: what came of it is reported, naming what did not.
	r.releasePosts()
	report := TalkWaitReport{Turn: r.turn, Call: r.call, CallTxid: r.callTxid, Postern: r.posts}
	r.settleRing(ctx, r.call != nil || r.turn != nil)
	if r.call != nil {
		if r.call.Role == CallRoleLater {
			r.printf(r.Out, "later %s\n", r.call.RingTxid)
		} else {
			r.printf(r.Out, "call %s at %s: %s\n", r.callTxid, time.Unix(r.call.At, 0).UTC().Format(time.RFC3339), r.call.Text)
		}
	}
	if r.turn != nil {
		r.printedAt = r.now()
		report.IndexToPrint = r.printedAt.Sub(r.heardAt)
		cut := "no"
		if r.turn.Cut {
			cut = "yes"
		}
		model := r.turn.Model
		if model == "" {
			model = "unchanged"
		}
		switched := ""
		if line, ok := respawnMayorLine(domain.Model(r.turn.Model)); ok {
			switched = line + "\n"
		}
		about := ""
		if a := r.turn.About; a != nil && (a.Kind != "" || a.ID != "" || a.Title != "") {
			about = strings.TrimSpace(fmt.Sprintf("about: %s %s %s", a.Kind, a.ID, a.Title)) + "\n"
		}
		// The picture is fetched after the index-to-print time is taken, so
		// that the time still measures the wake and not the blob.
		saved := r.turnSaved()
		image := r.turnImage(ctx)
		r.printf(r.Out, "talk %s turn %d (role %s)\nmodel %s\n%scut %s\ntext: %s\n%s%s%s%sindex-to-print %d ms\n",
			r.turn.Talk.ID, r.turn.Talk.Turn, r.turn.Role, model, switched, cut, r.turn.Text, saved, image, r.missing, about, report.IndexToPrint.Milliseconds())
	}
	if len(r.posts) > 0 {
		r.printf(r.Out, "new postern message: %d unread, read them with mw postern inbox\n", len(r.posts))
		for _, message := range r.posts {
			re := ""
			if label := message.reLabel(); label != "" {
				re = ", " + label
			}
			r.printf(r.Out, "  %s, txid %s%s: %s\n", message.channelLabel(), message.Txid, re, r.postNotice(ctx, message))
			if message.Missing != "" {
				r.printf(r.Out, "    %s\n", strings.ReplaceAll(message.Missing, "\n", "\n    "))
			}
			if answer := message.answerLine(); answer != "" {
				r.printf(r.Out, "    %s\n", answer)
			}
		}
	}

	ctx = context.WithoutCancel(ctx)
	if err := r.save(ctx); err != nil {
		return report, err
	}
	if r.channel != "" {
		if err := r.Memory.SetNote(ctx, TalkWaitChannelKey, r.channel); err != nil {
			return report, fmt.Errorf("saving the channel the Governor's record came by: %w", err)
		}
	}
	if r.turn != nil {
		// Best effort: the swap that reads it takes a Talk it cannot read for no Talk.
		last, err := json.Marshal(TalkLast{ID: r.turn.Talk.ID, Role: r.turn.Role, At: r.now().Unix()})
		if err == nil {
			err = r.Memory.SetNote(ctx, TalkLastKey, string(last))
		}
		if err != nil {
			r.printf(r.Err, "mw talk wait: keeping the talk's state: %v\n", err)
		}
	}
	mail, err := r.deputyMail(ctx)
	if err != nil {
		r.printf(r.Err, "mw talk wait: the Deputy's mail to the Mayor: %v\n", err)
	}
	report.Mail = mail
	return report, nil
}

// settleRing ends the ring mw talk call left open: at once when the Governor
// has answered (a turn, or a call record of his), otherwise only when it is
// older than TalkRingFor. A failure is said on Err and changes nothing else.
func (r *talkWaitRun) settleRing(ctx context.Context, answered bool) {
	why := "The Governor answered the Mayor's call"
	if !answered {
		why = "The Mayor's call went unanswered and has timed out"
	}
	ctx = context.WithoutCancel(ctx)
	if err := endRing(ctx, r.Log, r.Memory, r.now(), MayorSeat, why, !answered); err != nil {
		r.printf(r.Err, "mw talk wait: ending the call's ring: %v\n", err)
	}
}

// TalkWaitImageLimit bounds how long the wait spends fetching a turn's
// picture before it prints the turn without it.
const TalkWaitImageLimit = 30 * time.Second

// turnImage is the line printed under the turn's text for its picture, ""
// when it carries none: "image: <path> (<name>)" once the picture is written
// to AttachmentDir under the record's txid, as mw postern inbox writes a
// message's, for the Mayor to look at before answering; a file already there
// is not fetched again. A picture that cannot be had is "image: could not be
// fetched (<reason>)", and the turn is printed all the same. A turn with
// several files (`attachments`) gets one line each, "file:" for one that is not
// a picture (mw-gq6.802).
func (r *talkWaitRun) turnImage(ctx context.Context) string {
	inbox := PosternInbox{Postern: r.Postern, Cipher: r.Cipher, Keys: r.Keys, AttachmentDir: r.AttachmentDir}
	return inbox.talkImageLine(ctx, r.turn, r.turnTxid)
}

// talkImageLine is turnImage for the files of turn, recorded under txid: one
// line each, in the order the Governor sent them. A turn with several files
// names each <txid>-<n>; one file keeps the bare txid.
func (inbox PosternInbox) talkImageLine(ctx context.Context, turn *TalkTurn, txid string) string {
	files := turn.files()
	var lines strings.Builder
	for n, file := range files {
		name := posternFileName(txid)
		if len(files) > 1 {
			name = fmt.Sprintf("%s-%d", name, n+1)
		}
		lines.WriteString(inbox.talkFileLine(ctx, file, txid, name))
	}
	return lines.String()
}

// talkFileLine is the line for one file of a turn, written under name.
func (inbox PosternInbox) talkFileLine(ctx context.Context, picture *PosternAttachment, txid, name string) string {
	label := posternAttachmentLabel(picture.Mime)
	if inbox.AttachmentDir == "" || txid == "" {
		return label + ": could not be fetched (no postern inbox dir or no txid to name it by)\n"
	}
	path := inbox.attachmentPath(picture, name)
	if _, err := os.Stat(path); err != nil {
		// The turn is heard: the wait's own limit does not cut the fetch short.
		fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), TalkWaitImageLimit)
		defer cancel()
		if path, _, err = inbox.downloadAttachment(fetchCtx, picture, name); err != nil {
			return fmt.Sprintf("%s: could not be fetched (%v)\n", label, err)
		}
	}
	if shown := posternSafeFileName(picture.Name); shown != "" {
		path += " (" + shown + ")"
	}
	return label + ": " + path + "\n"
}

// turnSaved writes the turn's whole text to AttachmentDir as <txid>.txt, beside
// its picture, and returns the line printed under the text: "saved: <path>",
// so that a print that is cut, or an output file written over, never loses a
// turn (mw-gq6.515). "" when there is no dir or no txid to name the file by; a
// file that cannot be written is "saved: could not be written (<reason>)".
func (r *talkWaitRun) turnSaved() string {
	if r.AttachmentDir == "" || r.turnTxid == "" {
		return ""
	}
	path := filepath.Join(r.AttachmentDir, posternFileName(r.turnTxid)+".txt")
	err := os.MkdirAll(r.AttachmentDir, 0o755)
	if err == nil {
		err = os.WriteFile(path, []byte(r.turn.Text), 0o644)
	}
	if err != nil {
		return fmt.Sprintf("saved: could not be written (%v)\n", err)
	}
	return "saved: " + path + "\n"
}

// TalkShowWindow is how many of the newest records mw talk show reads to find
// a talk's turns: a bounded read, as the flat check and mw postern owed make,
// not the whole index, which the backend does not answer within the client's
// timeout. A talk older than the window is not shown.
const TalkShowWindow = 500

// TalkShow prints every turn of one talk the Governor sent the Mayor's key, read
// from the backend, whole: its role, turn, time, text and picture path. It never
// cuts a turn. The Mayor's own answers are sealed to the Governor's key, so the
// Mayor cannot read them back and they are not shown.
type TalkShow struct {
	Postern Postern
	Cipher  Cipher
	Keys    PosternKeyFile

	// GovernorKey is the Governor's compressed public key, hex.
	GovernorKey string
	// AttachmentDir is where a turn's picture is written, as the wait does.
	AttachmentDir string

	// Out gets the turns. Err gets a record that would not decrypt.
	Out io.Writer
	Err io.Writer
}

// Run prints the turns of talk id, oldest first. A talk with none to show is
// an error.
func (s TalkShow) Run(ctx context.Context, id string) error {
	if s.Postern == nil || s.Cipher == nil || s.Keys == nil {
		return fmt.Errorf("mw talk show: no postern backend, cipher or key file is configured")
	}
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("mw talk show: which talk? give its id")
	}
	head, err := s.Postern.Head(ctx)
	if err != nil {
		return fmt.Errorf("mw talk show: reading the index head: %w", err)
	}
	records, err := s.Postern.Messages(ctx, max(head-TalkShowWindow, 0))
	if err != nil {
		return fmt.Errorf("mw talk show: reading the records: %w", err)
	}
	pubKey, _, err := s.Keys.PublicKey()
	if err != nil {
		return err
	}
	privKey, err := s.Keys.PrivateKeyWIF()
	if err != nil {
		return err
	}
	// The wait's own reading of a record decides which are the Governor's.
	reader := &talkWaitRun{TalkWait: TalkWait{Cipher: s.Cipher, GovernorKey: s.GovernorKey, Err: s.Err}}
	inbox := PosternInbox{Postern: s.Postern, Cipher: s.Cipher, Keys: s.Keys, AttachmentDir: s.AttachmentDir}
	// A turn sent in parts is shown once, at its first part, joined; a part
	// that never came is said.
	type shownTurn struct {
		record PosternRecord
		turn   *TalkTurn
		parts  *talkParts
	}
	var turns []shownTurn
	halves := map[int]*talkParts{}
	for _, record := range records {
		if record.Class != talkRecordClass || record.To != pubKey {
			continue
		}
		turn, ok := reader.governorsTurn(record, privKey)
		if !ok || turn.Talk.ID != id {
			continue
		}
		if !turn.inParts() {
			turns = append(turns, shownTurn{record: record, turn: turn})
			continue
		}
		heard := halves[turn.Talk.Turn]
		if heard == nil || !heard.is(turn) {
			heard = newTalkParts(record, turn)
			halves[turn.Talk.Turn] = heard
			turns = append(turns, shownTurn{record: record, parts: heard})
		}
		heard.add(turn)
	}
	shown := 0
	for _, t := range turns {
		turn, missing := t.turn, ""
		if t.parts != nil {
			turn, missing = t.parts.joined(), t.parts.missingLines()
		}
		shown++
		fmt.Fprintf(s.Out, "talk %s turn %d (role %s) at %s\ntext: %s\n%s%s",
			turn.Talk.ID, turn.Talk.Turn, turn.Role, t.record.Ts.UTC().Format(time.RFC3339), turn.Text,
			inbox.talkImageLine(ctx, turn, t.record.Txid), missing)
	}
	if shown == 0 {
		return fmt.Errorf("mw talk show: no turn of talk %s that the Governor sent this key", id)
	}
	return nil
}

// handedOver is how a wait ends on the seat's handover: it says so, and moves
// no cursor, so that what the Governor sent past N is read by the successor.
func (r *talkWaitRun) handedOver(h events.Handover) TalkWaitReport {
	r.printf(r.Out, "%s\n", HandedOverLine(h))
	return TalkWaitReport{HandedOver: &h}
}

// postFirstLine is the first line of text that has any words, "(no text)" when
// none does: a post that is only a file.
func postFirstLine(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return "(no text)"
}

// TalkWaitHearLimit bounds how long the wait spends hearing one voice note
// before it prints the notice without the words.
const TalkWaitHearLimit = 60 * time.Second

// voiceNoteToFollow is the notice of a voice note whose words are not known.
const voiceNoteToFollow = "voice note (words to follow by mail Voice: ...; read with mw postern inbox)"

// postNotice is what the notice of m says of it: its first line of words, or,
// for a post carrying audio, "voice note" with the transcript in quotes when
// it is known (the inbox heard it, or the wait hears it now) and "words to
// follow" when it is not, then any typed words as "with the words: <text>".
// Words on further lines end it with " [+N more lines]", and files that are
// not audio with " [carries N picture(s): mw postern inbox downloads them]",
// so a notice read in place of the inbox never hides what the message holds.
func (r *talkWaitRun) postNotice(ctx context.Context, m PosternInboxMessage) string {
	var audio *PosternAttachment
	pictures := 0
	for _, file := range m.files() {
		switch {
		case file == nil:
		case isPosternAudio(file.Mime):
			if audio == nil {
				audio = file
			}
		default:
			pictures++
		}
	}
	notice := postFirstLine(m.Text)
	if audio != nil {
		notice = voiceNoteToFollow
		if words := r.voiceTranscript(ctx, m, audio); words != "" {
			notice = fmt.Sprintf("voice note: %q", words)
		}
		if typed := strings.TrimSpace(m.Text); typed != "" {
			notice += " with the words: " + postFirstLine(typed)
		}
	}
	if more := postWordLines(m.Text) - 1; more > 0 {
		notice += fmt.Sprintf(" [+%d more lines]", more)
	}
	notice += carriesPictures(pictures, "mw postern inbox downloads them")
	return notice
}

// carriesPictures is the suffix that says a message carried n pictures, " [carries
// N picture(s): <what>]", the same words in the wait's notice and in the Apply
// pass's mail; "" for none.
func carriesPictures(n int, what string) string {
	switch n {
	case 0:
		return ""
	case 1:
		return " [carries 1 picture: " + what + "]"
	}
	return fmt.Sprintf(" [carries %d pictures: %s]", n, what)
}

// postWordLines is how many lines of text have any words.
func postWordLines(text string) int {
	n := 0
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) != "" {
			n++
		}
	}
	return n
}

// voiceTranscript is the words of m's voice note, "" when they are not known:
// from the inbox's applied note if it has heard it, else heard now when the
// wait has a transcriber, within TalkWaitHearLimit.
func (r *talkWaitRun) voiceTranscript(ctx context.Context, m PosternInboxMessage, audio *PosternAttachment) string {
	if m.Txid != "" {
		note, _ := r.Memory.Note(ctx, PosternAppliedKey(m.Txid))
		_, words, ok := strings.Cut(note, " txid "+m.Txid+": ")
		if ok && strings.HasPrefix(note, "applied voice ") && !strings.HasPrefix(words, "[audio:") && strings.TrimSpace(words) != "" {
			return strings.TrimSpace(words)
		}
	}
	if r.Transcriber == nil || r.AttachmentDir == "" {
		return ""
	}
	hearCtx, cancel := context.WithTimeout(ctx, TalkWaitHearLimit)
	defer cancel()
	inbox := PosternInbox{Postern: r.Postern, Cipher: r.Cipher, Keys: r.Keys, AttachmentDir: r.AttachmentDir}
	path, _, err := inbox.downloadAttachment(hearCtx, audio, posternFileName(m.Txid))
	if err != nil {
		r.printf(r.Err, "mw talk wait: voice note %s was not downloaded: %v\n", m.Txid, err)
		return ""
	}
	heard, err := r.Transcriber.Transcribe(hearCtx, path)
	if err != nil {
		r.printf(r.Err, "mw talk wait: voice note %s was not heard: %v\n", m.Txid, err)
		return ""
	}
	return strings.Join(strings.Fields(heard), " ")
}

// save moves the stored cursor to the one in hand.
func (r *talkWaitRun) save(ctx context.Context) error {
	// A turn only half heard is not read: its first part is where the next run starts.
	cursor := r.cursor
	if r.parts != nil {
		cursor = min(cursor, r.parts.first.Seq-1)
	}
	if !r.known || cursor == r.saved {
		return nil
	}
	if err := r.Memory.SetNote(ctx, TalkWaitCursorKey, strconv.FormatInt(cursor, 10)); err != nil {
		return fmt.Errorf("saving the talk cursor: %w", err)
	}
	r.saved = cursor
	return nil
}

// deputyMail prints the Deputy's mail to the Mayor not yet reported, and
// remembers every id of the Deputy's now in the inbox, so that an id that has
// left it (read) is forgotten and one still in it is reported once.
func (r *talkWaitRun) deputyMail(ctx context.Context) ([]Message, error) {
	if r.Mailbox == nil {
		return nil, nil
	}
	inbox, err := r.Mailbox.Inbox(ctx, "mayor")
	if err != nil {
		return nil, err
	}
	reported, err := r.Memory.Note(ctx, TalkWaitMailKey)
	if err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for _, id := range strings.Fields(reported) {
		known[id] = true
	}
	var fresh []Message
	var current []string
	for _, message := range inbox {
		if message.From != DeputySeat && !strings.HasPrefix(message.From, DeputySeat+"@") {
			continue
		}
		current = append(current, message.ID)
		if !known[message.ID] {
			fresh = append(fresh, message)
		}
	}
	if len(fresh) == 0 && len(current) == len(known) {
		return nil, nil
	}
	if len(fresh) > 0 {
		r.printf(r.Out, "new mail from the Deputy to the Mayor: %d message(s)\n", len(fresh))
		for _, message := range fresh {
			r.printf(r.Out, "  %s from %s: %s\n    %s\n", message.ID, message.From, message.Subject,
				strings.ReplaceAll(strings.TrimSpace(message.Body), "\n", "\n    "))
		}
	}
	if len(current) == 0 {
		return fresh, r.Memory.ClearNote(ctx, TalkWaitMailKey)
	}
	return fresh, r.Memory.SetNote(ctx, TalkWaitMailKey, strings.Join(current, "\n"))
}

// readCursor is the stored cursor; known is false when there is none.
func (w TalkWait) readCursor(ctx context.Context) (cursor int64, known bool, err error) {
	saved, err := w.Memory.Note(ctx, TalkWaitCursorKey)
	if err != nil {
		return 0, false, err
	}
	if saved == "" {
		return 0, false, nil
	}
	cursor, err = strconv.ParseInt(saved, 10, 64)
	if err != nil {
		return 0, false, fmt.Errorf("the talk cursor is %q, not a whole number: %w", saved, err)
	}
	return cursor, true, nil
}

func (w TalkWait) now() time.Time {
	if w.Now != nil {
		return w.Now()
	}
	return time.Now() //mw:realclock the default of the injected Now, used where none is set
}

func (w TalkWait) printf(out io.Writer, format string, args ...any) {
	if out != nil {
		fmt.Fprintf(out, format, args...)
	}
}

// wired reports what mw talk wait is missing before it can wait.
func (w TalkWait) wired() error {
	switch {
	case w.Stream == nil || w.Postern == nil:
		return fmt.Errorf("mw talk wait: no postern backend is configured")
	case w.Cipher == nil:
		return fmt.Errorf("mw talk wait: no cipher is configured")
	case w.Keys == nil:
		return fmt.Errorf("mw talk wait: no postern key file is configured")
	case w.Memory == nil:
		return fmt.Errorf("mw talk wait: nowhere to remember its cursor")
	case strings.TrimSpace(w.GovernorKey) == "":
		return fmt.Errorf("mw talk wait: no Governor's key is configured (postern_governor_key), so no turn could be his")
	}
	return nil
}
