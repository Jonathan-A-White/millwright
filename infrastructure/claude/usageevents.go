package claude

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
)

// UsageEventsTimeout is how long a claude -p run for its rate_limit_event may
// take before it is given up.
const UsageEventsTimeout = 2 * time.Minute

// UsageEvents is the claude -p run behind mw usage read's fallback
// (application.UsageEvents): one tiny request, whose stream-json output holds
// the week's rate_limit_event.
type UsageEvents struct {
	program       string
	claudeEnvFile string
}

var _ application.UsageEvents = UsageEvents{}

// NewUsageEvents is the run of Program, with the host's claude env file (such
// as ~/.config/mw/claude.env, holding CLAUDE_CODE_OAUTH_TOKEN) read into its
// environment as a grind's is. An empty path or a missing file changes nothing.
func NewUsageEvents(claudeEnvFile string) UsageEvents {
	return UsageEvents{program: Program, claudeEnvFile: claudeEnvFile}
}

// UsageEventsArgs are the arguments of the run: the prompt is the smallest
// that gets an answer, and no session is kept on disk for it.
func UsageEventsArgs() []string {
	return []string{"-p", "say ok", "--output-format", "stream-json", "--verbose", "--max-turns", "1", "--no-session-persistence"}
}

// Stream runs claude -p in dir and gives what it printed. The token goes into
// the child's environment and into no argument; an error says what claude said
// on its error output, which does not hold the environment.
func (e UsageEvents) Stream(ctx context.Context, dir string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, UsageEventsTimeout)
	defer cancel()
	null, err := os.Open(os.DevNull)
	if err != nil {
		return "", err
	}
	defer null.Close()

	cmd := exec.CommandContext(ctx, e.program, UsageEventsArgs()...)
	cmd.Dir = dir
	cmd.Env = append(inheritedEnv(os.Environ()), ClaudeEnv(e.claudeEnvFile)...)
	cmd.Stdin = null
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 10 * time.Second
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	runErr := cmd.Run()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "", fmt.Errorf("%s -p gave up after %s", e.program, UsageEventsTimeout)
	}
	if ctx.Err() != nil {
		return "", fmt.Errorf("%s -p: %w", e.program, ctx.Err())
	}
	if runErr != nil {
		// A run that failed may still have printed the event: the caller reads it.
		if out.Len() > 0 {
			return out.String(), nil
		}
		return "", fmt.Errorf("%s -p: %w%s", e.program, runErr, lastWords(errs.String()))
	}
	return out.String(), nil
}
