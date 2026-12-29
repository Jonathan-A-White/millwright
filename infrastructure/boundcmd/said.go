package boundcmd

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// WithSaid is err, a failed command's, ending in the first line of said, what
// the command printed, so a reason says why and not only "exit status 1". It
// still unwraps to err. A nil error and a command that said nothing are left as
// they are.
func WithSaid(err error, said []byte) error {
	first, _, _ := strings.Cut(strings.TrimSpace(string(said)), "\n")
	if first = strings.TrimSpace(first); err == nil || first == "" {
		return err
	}
	return fmt.Errorf("%w: %s", err, first)
}

// WithStderr is WithSaid of what a command run with Output said on stderr, which
// its *exec.ExitError holds. Any other error is left as it is.
func WithStderr(err error) error {
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		return err
	}
	return WithSaid(err, exitErr.Stderr)
}
