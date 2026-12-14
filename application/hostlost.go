package application

import "errors"

// ErrHostLost marks the error of a landing on another host whose ssh failed (its
// exit status 255): the host went silent or could not be reached, and the batch
// was not run there. It is no red batch and no fault of the rig, so the follower
// does not hold the rig for batch_every on it: the next pass lands the rig at
// home or on another free host (mw-d3n4ym0). The same goes for a nightly suite
// or timing run handed to another host: it was not run there, and the home runs
// it instead (mw-2c5x09g).
var ErrHostLost = errors.New("the host was lost: its ssh failed, nothing was run there")

// SSHFailedExit is the exit status ssh itself ends with when it cannot reach
// the host or loses it, as against the status of the command it ran.
const SSHFailedExit = 255
