package application

// What a stale usage reading stops, and how to end it (mw-gq6.1810). On
// 2026-11-27 the Laptop's claude was logged out, mw usage read failed from then
// on, and mw release-paced (which releases nothing on a stale or missing
// reading) released nothing for four days with no line saying so. The doctor's
// usage-fresh fault and the USAGE line of mw status both say these words, so
// the cost and the cure are named wherever the stale reading is.
const (
	// UsageStaleConsequence is what the stale reading costs.
	UsageStaleConsequence = "mw release-paced releases nothing until mw usage read succeeds"
	// UsageStaleCure is how a reader that has failed is mended: a claude
	// logged out shows no quota, which mw usage read cannot take.
	UsageStaleCure = "claude auth login on that host, then mw usage read"
)

// UsageStaleLines are the lines mw status shows under STALE while the newest
// reading is stale: what it stops and the cure, each short enough for the
// status's Width so no line is clipped.
func UsageStaleLines() []string {
	return []string{
		"  STOPPED: mw release-paced releases nothing",
		"    until mw usage read succeeds",
		"  CURE: claude auth login on that host,",
		"    then mw usage read",
	}
}
