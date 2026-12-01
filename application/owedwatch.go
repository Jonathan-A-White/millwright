package application

import (
	"context"
	"fmt"
	"time"

	"github.com/Jonathan-A-White/millwright/domain/events"
)

// DefaultOwedWatchEvery is how often OwedWatch reads the postern: the read is
// a few requests, and a post of his stands OwedGrace before it is owed, so a
// look every few minutes tells the seat in good time.
const DefaultOwedWatchEvery = 3 * time.Minute

// OwedRaisedPrefix is the prefix of the notes that mark a post of his as
// already told to the seat, one for each post, under OwedRaisedKey.
const OwedRaisedPrefix = "postern.owed.raised."

// OwedRaisedKey is the note key that marks his post txid (printed form or bare)
// as told; OwedRaisedKey("") is the prefix.
func OwedRaisedKey(txid string) string { return OwedRaisedPrefix + bareTxid(txid) }

// OwedWatch is what the event follower calls to wake a seat when a post of his
// goes unanswered (mw-gq6.1806): every Every it reads what mw postern owed
// lists and, for each post it has not told the seat of, appends one owed event
// to the log, so `mw events wait --for <seat>` with owed among its kinds ends
// on it. A note marks each post told, until it is no longer owed (answered, or
// past the lookback), so a post is told once and a seat that comes back to it
// is not woken again. A read that fails tells nothing and clears nothing.
type OwedWatch struct {
	Owed  PosternOwed
	Notes PosternNotes
	Log   EventLog
	// Seat is the seat told, MayorSeat when empty.
	Seat string
	// Every is the least time between two reads, DefaultOwedWatchEvery when zero.
	Every time.Duration
	Now   func() time.Time

	last  time.Time
	cache OwedWindowCache
}

// Watch is one look: nothing when the last one was less than Every ago.
func (w *OwedWatch) Watch(ctx context.Context) error {
	if w.Log == nil || w.Notes == nil || w.Now == nil {
		return fmt.Errorf("watching what is owed needs the event log, the tracker's notes and a clock")
	}
	every := w.Every
	if every <= 0 {
		every = DefaultOwedWatchEvery
	}
	now := w.Now()
	if !w.last.IsZero() && now.Sub(w.last) < every {
		return nil
	}
	w.last = now
	seat := w.Seat
	if seat == "" {
		seat = MayorSeat
	}
	owed := w.Owed
	owed.Out = nil
	owed.Now = w.Now
	owed.Notes = w.Notes
	owed.Cache = &w.cache
	report, err := owed.Run(ctx)
	if err != nil {
		return err
	}
	told, err := w.Notes.NotesWithPrefix(ctx, OwedRaisedPrefix)
	if err != nil {
		return fmt.Errorf("reading the owed posts already told: %w", err)
	}
	owing := map[string]bool{}
	for _, p := range report.Owed {
		key := OwedRaisedKey(p.Txid)
		owing[key] = true
		if _, done := told[key]; done {
			continue
		}
		_, err := EventEmit{
			Log: w.Log, Now: w.Now,
			Event: events.Event{Kind: events.KindOwed, Actor: seat, Detail: events.Owed{Seat: seat, Txid: p.Txid, Age: p.Age, Text: p.Text}.Detail()},
		}.Run(ctx)
		if err != nil {
			return fmt.Errorf("telling the %s seat that %s is owed: %w", seat, p.Txid, err)
		}
		if err := w.Notes.SetNote(ctx, key, now.UTC().Format(time.RFC3339)); err != nil {
			return fmt.Errorf("marking %s as told: %w", p.Txid, err)
		}
	}
	// A post that is owed no more is forgotten, so that mark does not pile up.
	// A short read may have missed a post that is still owed: it clears nothing.
	if report.Short {
		return nil
	}
	for key := range told {
		if !owing[key] {
			if err := w.Notes.ClearNote(ctx, key); err != nil {
				return fmt.Errorf("clearing the mark of an answered post: %w", err)
			}
		}
	}
	return nil
}
