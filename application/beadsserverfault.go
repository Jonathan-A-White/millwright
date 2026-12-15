package application

import (
	"fmt"
	"regexp"
	"strings"
)

// BeadsServerRemote is the name a tick that cannot reach the beads server gives
// the remote it could not reach when bd's words do not say the server's address.
const BeadsServerRemote = "the home's beads server"

// serverAt reads the address out of "Dolt server unreachable at 10.88.0.2:3307".
var serverAt = regexp.MustCompile(`(?i)dolt server unreachable at ([^\s:]+(?::\d+)?)`)

// beadsServerUnreachable is what a Boost's sync makes of a note that bd could not
// write because the home's Dolt server did not answer, a passing fault of a
// server under load (mw-mb0ir79): one tick's blip, the same RemoteUnreachable a
// git remote that does not answer is, so that the dispatch skips the tick, says
// so in one line naming the server, and fails only when it lasts. Any other
// failure, and any host that is not on the shared database, comes back as it
// was, with ok false.
func beadsServerUnreachable(mode BeadsSyncMode, err error) (_ *RemoteUnreachable, ok bool) {
	if mode != BeadsSyncShared || err == nil {
		return nil, false
	}
	fault, passing := Faulted(err)
	if !passing {
		return nil, false
	}
	remote := BeadsServerRemote
	if found := serverAt.FindStringSubmatch(fault.Err.Error()); found != nil {
		remote = found[1]
	}
	said := fault.Err.Error()
	if _, after, cut := strings.Cut(said, "Error: "); cut {
		said = after
	}
	return &RemoteUnreachable{Remote: remote, Said: said, Err: err}, true
}

// recordingLevelFailed is the failure of the note of when a host was last level,
// or the skipped tick it comes to on a Boost whose home server does not answer.
func recordingLevelFailed(mode BeadsSyncMode, host string, err error) error {
	failed := fmt.Errorf("recording when %s was last level: %w", host, err)
	if gone, unreachable := beadsServerUnreachable(mode, err); unreachable {
		gone.Err = failed
		return gone
	}
	return failed
}
