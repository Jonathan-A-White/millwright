package application

import (
	"context"
	"fmt"
	"strings"

	"github.com/Jonathan-A-White/millwright/domain"
)

// BuilderTyper types a line into the live session of a story's Builder: the
// one function every command that tells a running Builder something uses (mw
// note --to-builder, and mw bd --over-claim and mw path set --over-claim, which
// write a comment and then say it to the session as well; mw-gq6.2106). Host is
// this host; Runner is its sessions; Reach types into a story's session on
// another host. A nil Runner types nothing here and a nil Reach nothing
// elsewhere.
type BuilderTyper struct {
	Host   string
	Runner Runner
	Reach  BuilderReach
}

// BuilderTyped is what came of typing a line into a story's session.
type BuilderTyped struct {
	Delivery NoteDelivery
	// Session and Host are where it was typed, or was to be.
	Session string
	Host    string
	// Why is what went wrong, for a delivery that was not typed.
	Why string
}

// Type types line into the session of story id, which runs on host. working is
// whether a Builder is working the story (in progress, or a live claim): when it
// is not, or host is not known, nothing is typed and the delivery is
// NoteNextAttempt. A session that is not running there is NoteNextAttempt too;
// one that could not be asked about is not known to be gone (mw-gq6.886), so the
// line is typed all the same. A failure is reported as NoteNotTyped, never as an
// error: what the line says is already on the bead.
func (b BuilderTyper) Type(ctx context.Context, id, host string, working bool, line string) BuilderTyped {
	typed := BuilderTyped{Session: SessionName(id), Host: host}
	switch {
	case !working || host == "" || host == domain.HostAuto:
		typed.Delivery = NoteNextAttempt
	case host == b.Host:
		if b.Runner == nil {
			typed.Delivery, typed.Why = NoteNotTyped, "this host has no runner to type with"
			break
		}
		status, err := b.Runner.Status(ctx, typed.Session)
		switch {
		case err == nil && !status.Running():
			typed.Delivery = NoteNextAttempt
		default:
			if err := b.Runner.Send(ctx, typed.Session, line); err != nil {
				typed.Delivery, typed.Why = NoteNotTyped, err.Error()
			} else {
				typed.Delivery = NoteTyped
			}
		}
	case b.Reach == nil:
		typed.Delivery, typed.Why = NoteNotTyped, "the story runs on "+host+" and there is no way to reach it from here"
	default:
		if err := b.Reach.Type(ctx, host, id, line); err != nil {
			typed.Delivery, typed.Why = NoteNotTyped, err.Error()
		} else {
			typed.Delivery = NoteTyped
		}
	}
	return typed
}

// NotTypedSaid is the line a command says on its error stream when what it
// wrote on a story could not be typed into the Builder's session: the write
// stands, and the line says where the Builder will read it.
func (t BuilderTyped) NotTypedSaid(id string) string {
	if t.Delivery != NoteNotTyped {
		return ""
	}
	return fmt.Sprintf("the session %s on %s could not be typed into (%s); the Builder reads it on the comment on %s",
		t.Session, t.Host, strings.TrimSpace(t.Why), id)
}

// OverClaimLine is what is typed into a Builder's session when its story is
// held or re-pathed over its claim: what changed, and that the comment on the
// story says why.
func OverClaimLine(id, said string) string {
	return fmt.Sprintf("NOTE FROM THE MAYOR on %s: %s -- It is the newest comment on %s, which begins %s. Read it before your next step.\n",
		id, pauseOneLine(said), id, OverClaimPrefix)
}

// tellBuilder types into the live session of a story whose path --over-claim
// changed which keys changed and why, as mw note --to-builder types its note. The
// path and its comment are already written: a line that cannot be typed is said
// on Err and changes nothing (mw-gq6.2106).
func (s PathSet) tellBuilder(ctx context.Context, id string, story StoryDetail, from string, pairs []string, why string) {
	host := ClaimHost(story.Assignee)
	if host == "" {
		host = story.Merged().Host
	}
	said := "its path was changed over your claim"
	if keys := pathKeysChanged(from, pairs); keys != "" {
		said += ": " + keys
	}
	typed := s.Typer.Type(ctx, id, host, true, OverClaimLine(id, said+" ("+why+")"))
	if line := typed.NotTypedSaid(id); line != "" && s.Err != nil {
		fmt.Fprintf(s.Err, "mw path set: the path of %s was set and its reason is written, but %s\n", id, line)
	}
}

// pathKeysChanged names the keys a path set wrote: the ones given as key=value,
// or every key of the sibling copied with --from.
func pathKeysChanged(from string, pairs []string) string {
	var keys []string
	if from != "" {
		keys = append(keys, "copied from "+from)
	}
	var named []string
	for _, pair := range pairs {
		key, _, _ := strings.Cut(pair, "=")
		named = append(named, strings.TrimSpace(key))
	}
	if len(named) > 0 {
		keys = append(keys, "keys "+strings.Join(named, ", "))
	}
	return strings.Join(keys, "; ")
}
