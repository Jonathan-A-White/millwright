package application

// givingWay is s with this host's give-way note as the run read it. Status.Run
// starts reads that copy s while it goes on, so it never writes a field of s
// once the first of them is started: the reads that need the note are called on
// this copy, made after the note was read (mw-gq6.2049).
func (s Status) givingWay(read GiveWayRead) Status {
	s.hereGivesWay = read
	return s
}
