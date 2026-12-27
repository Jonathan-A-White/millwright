package application

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/domain"
)

// The two nightly runs of the home's follower that a busy home hands to another
// host (mw-gq6.1617): the whole suite (mw suite <rig> --file) and the timing run.
const (
	NightlySuiteKind  = "suite"
	NightlyTimingKind = "timing"
)

// nightlyDoctorChecks are the doctor checks that make a host one the night's
// suite (mw-gq6.2296) and timing run (mw-gq6.2306) are not started on while
// another can take them: the wall clock stepping back, and the Windows side of a
// WSL host not as it must be.
var nightlyDoctorChecks = []string{"clock-steps", "windows-state"}

// NightlyElsewhere is the host book of the nightly runs and how one runs on
// another host: the far end of an ssh. Rooms is BatchElsewhere's ask (mw land
// <rig> --room); Run runs the nightly kind of rig on host, apart from the
// follower, and waits for it. AskHandOn asks that run to hand itself on, as
// BatchElsewhere.AskHandOn asks a landing (mw-gq6.2153), and DropHandOn removes
// the ask; the kind may be NightlyShadowKind too. The adapter is cmd/mw's
// sshNightlyHosts; the fake is apptest.FakeNightlyElsewhere.
type NightlyElsewhere interface {
	Rooms(ctx context.Context, rig string) ([]BatchRoom, error)
	Run(ctx context.Context, host, kind, rig string) error
	AskHandOn(ctx context.Context, host, kind, rig string) error
	DropHandOn(ctx context.Context, host, kind, rig string) error
}

// NightlyPlace is where the home's nightly runs are made (mw-gq6.1617): on the
// home as they were, or, when the home is busy and another host has room, on that
// host. The zero NightlyPlace, or one with no Elsewhere, runs everything on the
// home.
type NightlyPlace struct {
	Elsewhere NightlyElsewhere
	// Load and GateHolder are the home's own: its load, and whose gate holds its
	// gate lock ("" for nobody). The home is busy when its load has reached its
	// cores or its gate lock is held.
	Load       HostLoad
	GateHolder func() string
	// GateQueue says whose gates wait for the home's gate lock (hostGateQueue); nil
	// counts none (mw-gq6.1921).
	GateQueue func() []string
	// Host is this host, left out of the hosts a run may be handed to.
	Host string
	// HomeHandOns is, by kind, how a run the home makes itself is asked to hand on
	// while it waits for the home's gate lock (mw-gq6.2170): the run reads it as a
	// run on another host does. A kind it does not name is never asked.
	HomeHandOns map[string]BatchHandOn
	// Rules is where a rig's data_hosts are read from: a rig that names any has its
	// run handed only to one of them (mw-gq6.1910); nil reads none.
	Rules EpicRules
	// Notes is where the run's claim is written, so that mw status can say where
	// it runs, and where a box's drained hold is read; nil writes and reads none.
	Notes SlotNotes
	// HandOnEvery is how often the room is looked at again while a run is on
	// another host (zero: HandOnLook).
	HandOnEvery time.Duration
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	// Out is where the lines are said.
	Out io.Writer
}

// Choose is the host the nightly kind of rig is run on instead of the home
// (mw-gq6.1617): when the home is busy, the host of the book with room that has
// the lowest load for its cores. The home is busy too while gates are queued for
// its gate lock, since a run that joins the queue waits behind them (mw-gq6.1921).
// The night's suite and timing run are also run elsewhere when the home's doctor
// names one of nightlyDoctorChecks faulty (mw-gq6.2296, mw-gq6.2306). None, and
// so the run on the home as before, when the home is neither busy nor faulty, the
// book is not there or cannot be read, or no host has room.
func (p NightlyPlace) Choose(ctx context.Context, kind, rig string) (string, bool) {
	if p.Elsewhere == nil {
		return "", false
	}
	busy, fault := p.homeBusy(ctx), p.doctorFault(ctx, kind, p.Host)
	if busy == "" && fault == "" {
		return "", false
	}
	why := fmt.Sprintf("%s is busy (%s)", p.Host, busy)
	if fault != "" {
		why = fmt.Sprintf("%s's doctor names %s faulty", p.Host, fault)
	}
	var host string
	var ok bool
	if rooms, err := p.Elsewhere.Rooms(ctx, rig); err == nil {
		host, ok = p.freest(ctx, kind, rig, rooms, nil)
	}
	switch {
	case ok:
		p.say("  nightly %s of %s: %s, so it runs on %s, which has room\n", kind, rig, why, host)
	case fault != "":
		p.say("  nightly %s of %s: %s and no other host can take it, so it runs on %s\n", kind, rig, why, p.Host)
	}
	return host, ok
}

// doctorFault is the checks of nightlyDoctorChecks host's last whole doctor run
// left faulty, joined, and "" for none. It reads only for the night's suite and
// timing run, not for a shadow suite.
// A verdict that cannot be read, or is over DoctorVerdictStale old, names none.
func (p NightlyPlace) doctorFault(ctx context.Context, kind, host string) string {
	if (kind != NightlySuiteKind && kind != NightlyTimingKind) || p.Notes == nil {
		return ""
	}
	note, err := p.Notes.Note(ctx, DoctorVerdictKey(host))
	if err != nil {
		return ""
	}
	now := time.Now //mw:realclock the default of the injected Now, used where none is set
	if p.Now != nil {
		now = p.Now
	}
	verdict, ok := ParseDoctorVerdict(note)
	if !ok || now().Sub(verdict.At) > DoctorVerdictStale {
		return ""
	}
	var named []string
	for _, finding := range verdict.Faulty {
		if slices.Contains(nightlyDoctorChecks, finding.Check) {
			named = append(named, finding.Check)
		}
	}
	return strings.Join(named, " and ")
}

// homeTakes says whether a run of kind that was not begun on the home, or was
// moved off it, may be made there now: the home is not busy, and its doctor does
// not name it faulty for that kind.
func (p NightlyPlace) homeTakes(ctx context.Context, kind string) bool {
	return p.homeBusy(ctx) == "" && p.doctorFault(ctx, kind, p.Host) == ""
}

// freest is the freest host of rooms with room that the nightly kind of rig may
// be run on, but the home, those in but, a drained box, a host short of disk or
// memory and, for the night's suite and timing run, a host its doctor names
// faulty (doctorFault), the last three of which are said (notDrained, sayShort).
// A rig whose file cannot be read has none.
func (p NightlyPlace) freest(ctx context.Context, kind, rig string, rooms []BatchRoom, but map[string]bool) (string, bool) {
	if kind == NightlyTimingKind {
		rooms = withMwTiming(rooms)
	}
	rooms, err := p.onDataHosts(ctx, rig, rooms)
	if err != nil {
		return "", false
	}
	var left []BatchRoom
	for _, r := range rooms {
		if !but[r.Host] {
			left = append(left, r)
		}
	}
	passedOver := func(host, why string) {
		p.say("  %s takes no nightly %s of %s: %s\n", host, kind, rig, why)
	}
	left = notDrained(ctx, p.Notes, left, passedOver)
	sayShort(left, passedOver)
	var sound []BatchRoom
	for _, r := range left {
		if r.Host != p.Host && r.Free() {
			if fault := p.doctorFault(ctx, kind, r.Host); fault != "" {
				passedOver(r.Host, "its doctor names "+fault+" faulty")
				continue
			}
		}
		sound = append(sound, r)
	}
	return freestHost(sound, p.Host)
}

// onDataHosts is the rooms of the hosts the rig's nightly run may be handed to:
// when the rig's file names data_hosts, only those, since the other hosts hold
// none of its data and its tests fail there (mw-gq6.1910); every room when it
// names none. A rig whose file cannot be read is an error, so that the run is not
// handed to a host on a guess: the home runs it itself.
func (p NightlyPlace) onDataHosts(ctx context.Context, rig string, rooms []BatchRoom) ([]BatchRoom, error) {
	if p.Rules == nil {
		return rooms, nil
	}
	var required domain.EpicRequirements
	var err error
	if lenient, ok := p.Rules.(LandingRules); ok {
		required, _, err = lenient.LandingRequirements(ctx, rig)
	} else {
		required, err = p.Rules.EpicRequirements(ctx, rig)
	}
	if err != nil {
		return nil, err
	}
	if len(required.DataHosts) == 0 {
		return rooms, nil
	}
	var kept []BatchRoom
	for _, r := range rooms {
		if slices.Contains(required.DataHosts, r.Host) {
			kept = append(kept, r)
		}
	}
	return kept, nil
}

// withMwTiming is the rooms of the hosts whose mw has mw timing: a timing run
// handed to a box whose mw is older fails with an ssh error and the rig is not
// tried again that day (mw-gq6.1621). A suite goes to any box, mw suite --file
// being older than mw land --room.
func withMwTiming(rooms []BatchRoom) []BatchRoom {
	var with []BatchRoom
	for _, r := range rooms {
		if r.HasTiming {
			with = append(with, r)
		}
	}
	return with
}

// RunOn runs the nightly kind of rig on host and waits for it, with a claim on
// the shared tracker that mw status reads where the run is from. A follower that
// stops leaves the claim to run out by itself (BatchClaimTTL): the run goes on
// apart from it.
func (p NightlyPlace) RunOn(ctx context.Context, host, kind, rig string) error {
	holding := p.claim(ctx, host, kind, rig)
	err := p.Elsewhere.Run(ctx, host, kind, rig)
	if ctx.Err() == nil {
		for _, trouble := range holding.Release(context.WithoutCancel(ctx)) {
			p.say("  nightly %s of %s: %s\n", kind, rig, trouble)
		}
	}
	if err != nil {
		return fmt.Errorf("on %s: %w", host, err)
	}
	return nil
}

// claim writes the lease that says the run is on host, and renews it until it is
// released. A claim that cannot be written is said and skipped: the run goes ahead
// all the same, and status does not say where it is.
func (p NightlyPlace) claim(ctx context.Context, host, kind, rig string) *CrossHolding {
	if p.Notes == nil {
		return nil
	}
	slot := CrossSlot{Notes: p.Notes, Host: host, TTL: BatchClaimTTL, Now: p.Now}
	taken := slot.now()
	lease := CrossSlotLease{
		Holder: fmt.Sprintf("the nightly %s of %s, handed on by %s", kind, rig, p.Host),
		Host:   host, Token: newSlotToken(), Taken: taken, Expires: taken.Add(slot.ttl()),
	}
	if err := p.Notes.SetNote(ctx, NightlyRunKey(kind, rig), lease.Note()); err != nil {
		p.say("  nightly %s of %s: its claim could not be written, so mw status does not say it is on %s: %v\n", kind, rig, host, err)
		return nil
	}
	holding := slot.hold(ctx, NightlyRunKey(kind, rig), rig, lease)
	holding.name = "the nightly " + kind + " claim"
	return holding
}

// RunOnOrHere makes the run begun at place, a host or theHome, watched and moved
// on while it waits at a gate lock (handedRound, mw-gq6.2153, mw-gq6.2170), with
// here the home's own run of it. A host lost (the error is ErrHostLost: its ssh
// failed, so nothing ran there) is said in one line and the run is made at home,
// whose result is the result. Any other error from a host is returned as RunOn
// gives it, and here is not called (mw-2c5x09g).
func (p NightlyPlace) RunOnOrHere(ctx context.Context, place, kind, rig string, here func(context.Context) error) error {
	from := map[string]bool{}
	there := func(ctx context.Context, on string) error { return p.RunOn(ctx, on, kind, rig) }
	at, err := p.handedRound(ctx, place, kind, rig, from, here, there)
	if at == theHome || err == nil || !errors.Is(err, ErrHostLost) || ctx.Err() != nil {
		return err
	}
	p.say("  nightly %s of %s: %s was lost, running it here\n", kind, rig, at)
	from[at] = true
	_, err = p.handedRound(ctx, theHome, kind, rig, from, here, there)
	return err
}

// handedRound makes the run of kind of rig at place, on the home with here and on
// a host with there, and each time it ends handed on (ErrHandedOn: it gave up
// its wait for the gate lock, so no test ran) makes it again on the next place
// with room (nextPlace), as landAt does a batch's landing (mw-gq6.2153). from
// holds the places that have handed it on or lost it, which are not asked for
// room for it again, so that it is never moved in a circle. at is the place of
// the last run and err how it ended.
func (p NightlyPlace) handedRound(ctx context.Context, place, kind, rig string, from map[string]bool,
	here func(context.Context) error, there func(ctx context.Context, host string) error) (at string, err error) {
	if p.Elsewhere == nil {
		return theHome, here(ctx)
	}
	for {
		var asked *string
		if place == theHome {
			asked, err = p.watchedHome(ctx, kind, rig, from, here)
		} else {
			asked, err = p.watchedOn(ctx, place, kind, rig, from, there)
		}
		if !errors.Is(err, ErrHandedOn) || ctx.Err() != nil || (asked == nil && from[place]) {
			return place, err
		}
		from[place] = true
		next := p.nextPlace(ctx, kind, rig, from, asked)
		p.say("  nightly %s of %s: %s handed it on, so it runs on %s\n", kind, rig, p.placeName(place), p.placeName(next))
		place = next
	}
}

// watchedHome is here, the home's own run, watched as watchedOn watches a host's
// (mw-gq6.2170): once the home's gate lock is held or queued for by another than
// the run itself and a host has room, the run is asked to hand itself on. A run
// that has begun a test line does not read the ask. A home that has handed the
// run on already (from) is not asked again. asked is the host that had room at
// the ask.
func (p NightlyPlace) watchedHome(ctx context.Context, kind, rig string, from map[string]bool, here func(context.Context) error) (asked *string, err error) {
	handOn := p.HomeHandOns[kind]
	if handOn == nil {
		return nil, here(ctx)
	}
	// An ask left before would end this run unasked.
	_ = handOn.Drop(ctx, rig)
	if from[theHome] {
		return nil, here(ctx)
	}
	err = watchedEvery(ctx, p.HandOnEvery, here, func() bool {
		if !p.homeWaits(kind, rig) {
			return false
		}
		rooms, err := p.Elsewhere.Rooms(ctx, rig)
		if err != nil {
			p.say("  nightly %s of %s: the other hosts could not be asked for room, so it waits on %s: %v\n", kind, rig, p.Host, err)
			return false
		}
		host, ok := p.freest(ctx, kind, rig, rooms, from)
		if !ok {
			return false
		}
		if err := handOn.Ask(ctx, rig); err != nil {
			p.say("  nightly %s of %s: the run on %s could not be asked to hand it on, so it waits there: %v\n", kind, rig, p.Host, err)
			return false
		}
		asked = &host
		p.say("  nightly %s of %s: the run on %s may be waiting for its gate lock and %s has room: asked to hand it on\n", kind, rig, p.Host, host)
		return true
	})
	if ctx.Err() == nil {
		_ = handOn.Drop(ctx, rig)
	}
	return asked, err
}

// homeWaits says whether the run of kind of rig on the home may be waiting for
// the home's gate lock: another than the run holds it or is queued for it.
func (p NightlyPlace) homeWaits(kind, rig string) bool {
	self := runHolder(kind, rig)
	if p.GateHolder != nil {
		switch by := p.GateHolder(); by {
		case self:
			return false
		case "":
		default:
			return true
		}
	}
	return p.GateQueue != nil && slices.ContainsFunc(p.GateQueue(), func(who string) bool { return who != self })
}

// watchedOn is there on host, and while it runs looks at the room again every
// HandOnEvery, as landOnHost does (mw-gq6.2153): once the run there may be
// waiting, for host's gate lock, held or queued for by another than the run
// itself, or for host to calm (mw-gq6.2171), and the home or another host has
// room (roomBeside), the run is asked, on host, to hand itself on. Whether it had
// begun is its own to say: an ask that comes too late is not read. The ask is
// removed on host before the run begins and once it has ended; one the follower
// leaves running keeps it. asked is the place that had room at the ask.
func (p NightlyPlace) watchedOn(ctx context.Context, host, kind, rig string, from map[string]bool, there func(ctx context.Context, host string) error) (asked *string, err error) {
	// An ask left there before would end this run unasked. A host that cannot be
	// reached to remove it cannot begin the run either, which says so.
	_ = p.Elsewhere.DropHandOn(ctx, host, kind, rig)
	err = watchedEvery(ctx, p.HandOnEvery, func(ctx context.Context) error { return there(ctx, host) }, func() bool {
		place, ok := p.roomBeside(ctx, host, kind, rig, from)
		if !ok {
			return false
		}
		if err := p.Elsewhere.AskHandOn(ctx, host, kind, rig); err != nil {
			p.say("  nightly %s of %s: %s could not be asked to hand it on, so it waits there: %v\n", kind, rig, host, err)
			return false
		}
		asked = &place
		p.say("  nightly %s of %s: the run on %s may be waiting for its gate lock or for it to calm and %s has room: asked to hand it on\n", kind, rig, host, p.placeName(place))
		return true
	})
	if ctx.Err() == nil {
		if dropErr := p.Elsewhere.DropHandOn(ctx, host, kind, rig); dropErr != nil && asked != nil {
			p.say("  nightly %s of %s: the ask to hand on could not be removed on %s (the next run there removes it first): %v\n", kind, rig, host, dropErr)
		}
	}
	return asked, err
}

// roomBeside is where the run of kind of rig, now on at, could be made instead,
// when it may be waiting for at's gate lock (held or queued for) or for at to calm
// (busy by the rule the run waits by, LoadReading.Busy): the home, when it has not
// handed the run on and is not busy, else the freest host of the book with room,
// but at and those in from. A lock held by the run itself is no wait.
func (p NightlyPlace) roomBeside(ctx context.Context, at, kind, rig string, from map[string]bool) (string, bool) {
	rooms, err := p.Elsewhere.Rooms(ctx, rig)
	if err != nil {
		p.say("  nightly %s of %s: the other hosts could not be asked for room, so it waits on %s: %v\n", kind, rig, at, err)
		return "", false
	}
	i := slices.IndexFunc(rooms, func(r BatchRoom) bool { return r.Host == at })
	switch {
	case i < 0:
		return "", false
	case rooms[i].Trouble != "":
		p.say("  nightly %s of %s: %s could not be reached, so its run is not asked to hand on and the wait goes on: %s\n", kind, rig, at, rooms[i].Trouble)
		return "", false
	case rooms[i].GateHeldBy == runHolder(kind, rig), rooms[i].GateHeldBy == "" && rooms[i].GateQueue == 0 && !rooms[i].Load.Busy():
		return "", false
	}
	if !from[theHome] && p.homeTakes(ctx, kind) {
		return theHome, true
	}
	but := map[string]bool{at: true}
	for host := range from {
		but[host] = true
	}
	return p.freest(ctx, kind, rig, rooms, but)
}

// nextPlace is where a run that was just handed on is made again: the home, when
// it has not handed it on and takes it (homeTakes); else the freest host with room now;
// else asked, the one that had room at the ask, unless it is drained or says a
// disk is short now; else the home.
func (p NightlyPlace) nextPlace(ctx context.Context, kind, rig string, from map[string]bool, asked *string) string {
	if !from[theHome] && p.homeTakes(ctx, kind) {
		return theHome
	}
	var short bool
	if rooms, err := p.Elsewhere.Rooms(ctx, rig); err == nil {
		if host, ok := p.freest(ctx, kind, rig, rooms, from); ok {
			return host
		}
		short = asked != nil && diskShortAmong(rooms, *asked)
	}
	if asked != nil && !from[*asked] && !short {
		// The cloud may have been drained since the ask.
		if _, drained := ReadDrainedHold(ctx, p.Notes, *asked); !drained {
			return *asked
		}
	}
	return theHome
}

// runHolder is the name the run of kind of rig takes its host's gate lock under:
// Suite.takeGateLock's, a shadow run's too, and NightlyTiming.runRig's.
func runHolder(kind, rig string) string {
	if kind == NightlyTimingKind {
		return NightlyTimingKind + " " + rig
	}
	return NightlySuiteKind + " " + rig
}

func (p NightlyPlace) homeBusy(ctx context.Context) string {
	return homeBusyWithQueue(ctx, p.Load, p.GateHolder, p.GateQueue)
}

func (p NightlyPlace) placeName(place string) string {
	if place == theHome {
		return p.Host
	}
	return place
}

func (p NightlyPlace) say(format string, args ...any) {
	if p.Out != nil {
		fmt.Fprintf(p.Out, format, args...)
	}
}

// NightlyRunKey is the key the claim of a nightly run handed to another host is
// kept under in the shared tracker's key-value store.
func NightlyRunKey(kind, rig string) string { return "nightly-on." + kind + "." + rig }

// NightlyRun is a nightly run that is under way on another host: its kind
// (NightlySuiteKind or NightlyTimingKind), its rig and the host.
type NightlyRun struct {
	Kind, Rig, Host string
}

// NightlyRunsOn is the host the nightly kind of rig runs on, when it was handed
// to another host and its claim has not run out at now.
func NightlyRunsOn(ctx context.Context, notes interface {
	Note(ctx context.Context, key string) (string, error)
}, kind, rig string, now time.Time) (host string, running bool) {
	if notes == nil {
		return "", false
	}
	note, err := notes.Note(ctx, NightlyRunKey(kind, rig))
	if err != nil {
		return "", false
	}
	lease, ok := ReadCrossSlotLease(note)
	if !ok || !now.Before(lease.Expires) || lease.Host == "" {
		return "", false
	}
	return lease.Host, true
}
