package application

// holdIsNotThisHosts says a note's hold is the host stepping aside for another
// host, not a block of the rig: a story that needs a grist key is passed over by
// a host with none (the host that has one takes it), and a story pinned to one
// host is passed over by every other (mw-gq6.1659). A hold of the host's own
// fault or lack with the rig (not checked out, a skip, a metered network) is not
// one; judgedBesideAHostsOwnLack says when a lack does not count.
func holdIsNotThisHosts(r StarvedRig) bool {
	return r.Hold == StarvedHolds["no-grist-key"] || r.Hold == StarvedHolds["data-host"] || r.Hold == StarvedHolds["other-host"]
}

// holdIsAHostsOwnLack says a note's hold is something the one host lacks for the
// rig, which another host need not: a checkout, a network that is not metered,
// the story's formula in its vault (mw-gq6.2142). "host declines the rig" is not
// one: dispatch marks that pass as waiting, so it never reaches the note.
func holdIsAHostsOwnLack(r StarvedRig) bool {
	return r.Hold == StarvedHolds["rig-not-checked-out"] || r.Hold == StarvedHolds["metered-network"] || r.Hold == StarvedHolds["formula-not-installed"]
}

// hostKinds sorts the hosts that hold a rig by what each one's holds come to.
// waiting are the room notes (no room or the cap) of the hosts held by nothing
// but that wait and stepping aside. aside says a host steps aside for another
// one, alone or beside its wait. lacking says one has a lack of its own (and
// nothing else but stepping aside), and faulty that one is held by anything
// else, a lack beside a wait included.
func hostKinds(held []StarvedRig) (waiting []StarvedRig, aside, lacking, faulty bool) {
	hosts := map[string][]StarvedRig{}
	for _, r := range held {
		hosts[r.Host] = append(hosts[r.Host], r)
	}
	for _, own := range hosts {
		var room []StarvedRig
		stepping, lacks, other := false, false, false
		for _, r := range own {
			switch {
			case holdIsNotThisHosts(r):
				stepping = true
			case holdIsAWait(r):
				room = append(room, r)
			case holdIsAHostsOwnLack(r):
				lacks = true
			default:
				other = true
			}
		}
		switch {
		case other || lacks && len(room) > 0:
			faulty = true
		case lacks:
			lacking = true
		default:
			aside = aside || stepping
			waiting = append(waiting, room...)
		}
	}
	return waiting, aside, lacking, faulty
}

// hostsStandingAside reports the room notes of the waiting hosts when a host
// stands aside, wholly or beside its wait, and every other host is held by a wait
// for its room: then the stepping aside is not the block, the waiting host's room
// is, and the alarm names that alone (mw-gq6.1659, mw-gq6.2142). Otherwise it
// reports none, and every host's holds are named as before (mw-gq6.1399).
func hostsStandingAside(held []StarvedRig) (waiting []StarvedRig, ok bool) {
	waiting, aside, lacking, faulty := hostKinds(held)
	if !aside || lacking || faulty || len(waiting) == 0 {
		return nil, false
	}
	return waiting, true
}

// judgedBesideAHostsOwnLack says whether a host that holds the rig has a lack of
// its own, and then whether the rig only waits: the lack is not a fault while
// another host waits for room and none has a fault of its own, whichever host's
// note is the oldest (mw-gq6.2129, mw-gq6.2142).
func judgedBesideAHostsOwnLack(held []StarvedRig) (wait, ok bool) {
	waiting, _, lacking, faulty := hostKinds(held)
	return len(waiting) > 0 && !faulty, lacking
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
