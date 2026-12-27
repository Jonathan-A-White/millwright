package rig

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
)

// privateTermsCheck is the script a rig that is public tracks to hold that no
// commit it publishes carries a term of the private list (mw-t5shinh.19).
const privateTermsCheck = "scripts/check-private-terms.sh"

// privateTermsLimit is the longest that script may run before a push is refused
// for it: it reads the added lines of a branch's commits and no more.
const privateTermsLimit = 10 * time.Minute

// checkPrivateTerms is what Push does before it sends anything (mw-gq6.1543): a
// push sends every commit of the branch the remote lacks, so each of them is
// read for the lines it adds, not only the tip a later commit may have cleaned.
// A rig that tracks no such script has no list to hold to and is not checked;
// with no list on the host the script passes, saying skipped. The script comes
// from the landing's own checkout. A refusal names the commit and file the
// script found, never the term nor the line.
func (w *Worktrees) checkPrivateTerms(ctx context.Context, landingDir, remote, branch string) error {
	script := filepath.Join(landingDir, filepath.FromSlash(privateTermsCheck))
	if info, err := os.Stat(script); err != nil || info.IsDir() {
		return nil
	}
	// what the branch holds beyond the remote's copy of it, or, for a branch the
	// remote lacks, beyond anything the remote holds.
	span := "HEAD --not --remotes=" + remote
	if _, err := w.git(ctx, landingDir, "rev-parse", "--verify", "-q", "refs/remotes/"+remote+"/"+branch); err == nil {
		span = "refs/remotes/" + remote + "/" + branch + "..HEAD"
	}
	// The rig's own script, run by runLine so that nothing it leaves running is
	// waited for, and stopped at a limit of its own (mw-gq6.2329).
	limited, cancel := context.WithTimeout(ctx, privateTermsLimit)
	defer cancel()
	line := shellWords([]string{"sh", script, "--commits=" + span, landingDir})
	said, err := runLine(limited, Shell, line, landingDir, 0, nil)
	if err == nil {
		return nil
	}
	var exit *exec.ExitError
	text := strings.TrimSpace(said)
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return fmt.Errorf("%w: %s", application.ErrPushPrivateTerm, text)
	}
	return fmt.Errorf("checking the commits to push to %s for private terms in %s: %w: %s", branch, landingDir, err, text)
}
