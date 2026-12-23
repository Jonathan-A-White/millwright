package application

// holdIsNotThisHosts says a note's hold is the host stepping aside for another
// host, not a block of the rig: a story that needs a grist key is passed over by
// a host with none (the host that has one takes it), and a story pinned to one
// host is passed over by every other (mw-gq6.1659). A hold of the host's own
// fault with the rig (not checked out, a skip, a metered network) is not one;
// judgedBesideAMissingCheckout says when a missing checkout does not count.
func holdIsNotThisHosts(r StarvedRig) bool {
	return r.Hold == StarvedHolds["no-grist-key"] || r.Hold == StarvedHolds["data-host"] || r.Hold == StarvedHolds["other-host"]
}

// hostKinds sorts the hosts that hold a rig by what each one's holds come to:
// waiting are the notes of those held only by a wait for their room (no room or
// the cap), aside says one only steps aside for another host, unchecked that one
// has no checkout of the rig (and nothing else but stepping aside), and faulty
// that one is held by anything else.
func hostKinds(held []StarvedRig) (waiting []StarvedRig, aside, unchecked, faulty bool) {
	hosts := map[string][]StarvedRig{}
	for _, r := range held {
		hosts[r.Host] = append(hosts[r.Host], r)
	}
	for _, own := range hosts {
		stands, waits, without := true, true, true
		for _, r := range own {
			stands = stands && holdIsNotThisHosts(r)
			waits = waits && holdIsAWait(r)
			without = without && (holdIsNotThisHosts(r) || r.Hold == StarvedHolds["rig-not-checked-out"])
		}
		switch {
		case stands:
			aside = true
		case waits:
			waiting = append(waiting, own...)
		case without:
			unchecked = true
		default:
			faulty = true
		}
	}
	return waiting, aside, unchecked, faulty
}

// hostsStandingAside reports the notes of the waiting hosts when a host stands
// aside and every other host is held by a wait for its room: then the stepping
// aside is not the block, the waiting host's room is, and the alarm names that
// alone (mw-gq6.1659). Otherwise it reports none, and every host's holds are
// named as before (mw-gq6.1399).
func hostsStandingAside(held []StarvedRig) (waiting []StarvedRig, ok bool) {
	waiting, aside, unchecked, faulty := hostKinds(held)
	if !aside || unchecked || faulty || len(waiting) == 0 {
		return nil, false
	}
	return waiting, true
}

// judgedBesideAMissingCheckout says whether a host that holds the rig has no
// checkout of it, and then whether the rig only waits: a missing checkout is not
// a fault while another host waits for room and none has a fault of its own,
// whichever host's note is the oldest (mw-gq6.2129).
func judgedBesideAMissingCheckout(held []StarvedRig) (wait, ok bool) {
	waiting, _, unchecked, faulty := hostKinds(held)
	return len(waiting) > 0 && !faulty, unchecked
}

// waitsForWords is the alarm's words for a rig whose block is the room of the
// hosts that could take it: "waits for laptop: no room — ...". holdsWords leaves
// the host off when one host holds the rig, and "waits for" has to say whose room.
func waitsForWords(waiting []StarvedRig) string {
	if waiting[0].Host != "" && len(hostsOf(waiting)) == 1 {
		return "waits for " + waiting[0].Host + ": " + holdsWords(waiting)
	}
	return "waits for " + holdsWords(waiting)
}

// hostsOf is the hosts that wrote these notes.
func hostsOf(held []StarvedRig) map[string]bool {
	hosts := map[string]bool{}
	for _, r := range held {
		hosts[r.Host] = true
	}
	return hosts
}
