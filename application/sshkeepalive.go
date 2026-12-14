package application

// SSHKeepalive is the pair of ssh options every unattended ssh call carries, so
// that a host that dies after the connection is made fails the call (exit 255)
// within about a minute (ServerAliveInterval 15 seconds, three missed answers)
// instead of holding it until the host returns. A live sshd answers the
// keepalives whatever the remote command does, so a call meant to hold for hours
// keeps them too (mw-2htewb6). Each call keeps its own ConnectTimeout.
//
// It returns a fresh slice each time, so a caller may append to it.
func SSHKeepalive() []string {
	return []string{"-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=3"}
}
