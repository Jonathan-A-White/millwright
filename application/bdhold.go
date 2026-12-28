package application

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// BdOverClaimFlag is the flag of mw bd (and of mw path set) that lets a hold, a
// set to open, a rewrite of the acceptance or a re-path land on a story a Builder
// has claimed, and says why. bd does not know it: mw bd takes it off the
// arguments before it runs bd (mw-gq6.1129).
const BdOverClaimFlag = "--over-claim"

// OverClaimPrefix opens the comment that says why a claimed story was held, set
// open, amended or re-pathed over its claim.
const OverClaimPrefix = "OVER-CLAIM:"

// bdUpdateValueFlags are the flags of bd update that take the next argument as
// their value, so that it is not taken for a bead id.
var bdUpdateValueFlags = map[string]bool{
	"--acceptance": true, "--acceptance-criteria": true, "--body": true, "--add-label": true, "--append-notes": true, "-a": true, "--assignee": true,
	"--await-id": true, "--body-file": true, "--defer": true, "-d": true, "--description": true,
	"--design": true, "--design-file": true, "--due": true, "-e": true, "--estimate": true,
	"--external-ref": true, "--if-assignee": true, "--if-status": true, "--metadata": true,
	"--notes": true, "--parent": true, "-p": true, "--priority": true, "--remove-label": true,
	"--session": true, "--set-labels": true, "--set-metadata": true, "--spec-id": true,
	"--status": true, "-s": true,
	"--title": true, "-t": true, "--type": true, "--unset-metadata": true,
}

// bdHold is a bd update that would disturb the run of a claimed bead, taken
// apart: one that holds it, sets it open or rewrites its acceptance.
type bdHold struct {
	ids []string
	// args is the command line without --over-claim and its reason.
	args []string
	// overClaim is whether the flag was given, and why its reason.
	overClaim bool
	why       string
	// status is the status the update sets (deferred, blocked or open), "" when
	// it sets none of those, and acceptance whether it writes the acceptance.
	status     string
	acceptance bool
}

// bdFlag reads an argument of bd update that opens with a dash: the flag it
// names and the value written onto it, as --status=open, -sopen, -s=open and
// -qsopen do. attached is false when a value of the flag is the next argument.
func bdFlag(arg string) (flag, value string, attached bool) {
	if strings.HasPrefix(arg, "--") {
		return strings.Cut(arg, "=")
	}
	for i := 1; i < len(arg); i++ {
		if strings.IndexByte("hqv", arg[i]) >= 0 { // the short flags that take no value
			continue
		}
		rest := arg[i+1:]
		return "-" + arg[i:i+1], strings.TrimPrefix(rest, "="), rest != ""
	}
	return arg, "", false
}

// hold reads the call as one the guard looks at: a bd update with --status
// deferred, blocked or open, or with --acceptance (which bd also takes as
// --acceptance-criteria). ok is false for any other call.
func (c bdCall) hold(args []string) (hold bdHold, ok bool) {
	if c.sub != "update" {
		return bdHold{}, false
	}
	offset := len(args) - len(c.rest)
	kept := append([]string(nil), args[:offset]...)
	status := ""
	for i := 0; i < len(c.rest); i++ {
		arg := c.rest[i]
		switch {
		case arg == BdOverClaimFlag:
			hold.overClaim = true
			if i+1 < len(c.rest) {
				i++
				hold.why = c.rest[i]
			}
		case strings.HasPrefix(arg, BdOverClaimFlag+"="):
			hold.overClaim = true
			hold.why = strings.TrimPrefix(arg, BdOverClaimFlag+"=")
		case strings.HasPrefix(arg, "-"):
			kept = append(kept, arg)
			flag, value, attached := bdFlag(arg)
			if !attached && (bdUpdateValueFlags[flag] || bdValueFlags[flag]) && i+1 < len(c.rest) {
				i++
				value = c.rest[i]
				kept = append(kept, value)
			}
			switch flag {
			case "--status", "-s":
				status = value
			case "--acceptance", "--acceptance-criteria":
				hold.acceptance = true
			}
		default:
			hold.ids = append(hold.ids, arg)
			kept = append(kept, arg)
		}
	}
	switch status = strings.ToLower(strings.TrimSpace(status)); status {
	case StatusHeld, "blocked", StatusOpen:
		hold.status = status
	}
	if hold.status == "" && !hold.acceptance {
		return bdHold{}, false
	}
	hold.args = kept
	return hold, true
}

// refusal is what mw bd says when it will not run the update on a claimed bead:
// what it would do to the run, and the way to write it all the same.
func (h bdHold) refusal(id, claimer string) string {
	harm, anyway := "holding it would leave that run held mid-work", "To hold it anyway"
	switch {
	case h.status == StatusOpen:
		harm, anyway = "setting it open would let it be dispatched a second time while that run works it", "To set it open anyway"
	case h.status == "":
		harm, anyway = "its acceptance was recorded at the claim, so mw next would refuse the finished work", "To rewrite it anyway"
	}
	road := ""
	if h.acceptance {
		road = fmt.Sprintf("To tell the Builder what changed, run mw note %s --to-builder \"<note>\". ", id)
	}
	return fmt.Sprintf("mw bd: %s is claimed by %s, and %s: nothing was written. %s%s, add %s \"<why>\" to the command.\n",
		id, claimer, harm, road, anyway, BdOverClaimFlag)
}

// over is what the update does over a claim: the words of the comment on the
// bead and of the line typed to the Builder.
func (h bdHold) over(id string) (did, told, after string) {
	switch {
	case h.status == StatusOpen:
		return "set open", "the story was set open", "The claim no longer keeps another dispatch off the story."
	case h.status == "":
		return "acceptance rewritten", "the story's acceptance was rewritten",
			"The acceptance is not what it read at the claim: read it again, as mw next refuses work done to the old text."
	}
	return "held", "the story was held", WontLandSaid(id)
}

// claimOf reads a bead with bd show and says who has claimed it, or "" when
// nobody has (or the bead could not be read: the guard never stops a hold on a
// server that does not answer). A bead is claimed when it is in progress, or
// when it holds a live claim lease set back to open or held, as mw path set
// reads it.
func (r BdRetry) claimOf(ctx context.Context, call bdCall, id string) (claimer, assignee string, claimed bool) {
	run, err := r.Program.Run(ctx, append(append([]string(nil), call.globals...), "show", id, "--json"))
	if err != nil || run.Exit != 0 {
		return "", "", false
	}
	var shown []struct {
		Status         string   `json:"status"`
		Assignee       string   `json:"assignee"`
		Labels         []string `json:"labels"`
		LeaseExpiresAt string   `json:"lease_expires_at"`
	}
	if json.Unmarshal([]byte(run.Stdout), &shown) != nil || len(shown) == 0 {
		return "", "", false
	}
	bead := shown[0]
	detail := StoryDetail{Status: bead.Status, Assignee: bead.Assignee, Labels: bead.Labels}
	if at, err := time.Parse(time.RFC3339, bead.LeaseExpiresAt); err == nil {
		detail.LeaseExpires = at
	}
	inProgress := strings.EqualFold(strings.TrimSpace(bead.Status), StatusInProgress)
	if !inProgress && !LiveClaim(r.now(), detail) {
		return "", "", false
	}
	who := bead.Assignee
	if who == "" {
		who = "a session with no assignee named"
	}
	return fmt.Sprintf("%s (%s)", who, strings.ToLower(strings.TrimSpace(bead.Status))), bead.Assignee, true
}

// overClaimNote is what a write over a claim writes on the bead, and says
// to the session that holds the claim.
type overClaimNote struct {
	// comment is written on the bead; line is typed into the Builder's session on
	// the host its claim was made on (empty when the assignee names none).
	comment, line, host string
}

// guardHold is the check of an update before bd runs it: a bd update --status
// deferred|blocked|open or --acceptance of a bead a Builder has claimed is
// refused without --over-claim "<why>", so that it never leaves a Builder's run
// held mid-work (mw-gq6.1129), open to a second dispatch, or working a text the
// close-out will refuse (mw-gq6.2340). It returns the arguments to run bd with,
// the comments to write once the update has landed, and whether it was refused
// (said on Err).
func (r BdRetry) guardHold(ctx context.Context, args []string) (run []string, comments map[string]overClaimNote, refused bool) {
	call := parseBdCall(args)
	hold, ok := call.hold(args)
	if !ok || len(hold.ids) == 0 {
		return args, nil, false
	}
	if hold.overClaim && strings.TrimSpace(hold.why) == "" {
		r.say("mw bd: %s needs a reason, as %s \"amending the story\": nothing was run\n", BdOverClaimFlag, BdOverClaimFlag)
		return nil, nil, true
	}
	comments = map[string]overClaimNote{}
	for _, id := range hold.ids {
		claimer, assignee, claimed := r.claimOf(ctx, call, id)
		if !claimed {
			continue
		}
		if !hold.overClaim {
			r.say("%s", hold.refusal(id, claimer))
			return nil, nil, true
		}
		why := strings.Join(strings.Fields(hold.why), " ")
		did, told, after := hold.over(id)
		comments[id] = overClaimNote{
			comment: fmt.Sprintf("%s %s over the claim of %s: %s\n\n%s", OverClaimPrefix, did, claimer, why, after),
			line:    OverClaimLine(id, fmt.Sprintf("%s over your claim: %s. %s", told, why, after)),
			host:    ClaimHost(assignee),
		}
	}
	return hold.args, comments, false
}

// writeOverClaim writes the why of each update that went over a claim on its
// bead, then types it into the Builder's live session as mw note --to-builder
// does (BuilderTyper). It reports whether every comment was written; a line that
// could not be typed is said on Err and changes nothing (mw-gq6.2106).
func (r BdRetry) writeOverClaim(ctx context.Context, call bdCall, comments map[string]overClaimNote) bool {
	ok := true
	for id, note := range comments {
		run, err := r.Program.Run(ctx, append(append([]string(nil), call.globals...), "comments", "add", id, note.comment))
		if err != nil || run.Exit != 0 {
			r.say("mw bd: the update of %s landed, but the reason could not be written on it: %s\n", id, strings.TrimSpace(run.Stderr))
			ok = false
		}
		typed := r.Typer.Type(ctx, id, note.host, true, note.line)
		if said := typed.NotTypedSaid(id); said != "" {
			r.say("mw bd: the update of %s landed and its reason is written, but %s\n", id, said)
		}
	}
	return ok
}
