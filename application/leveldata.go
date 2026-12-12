package application

import (
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/domain"
)

// LevelRunner runs one command by its argv and answers what it printed, standard
// output and error together: rsync, for a rig's level_data. A command that ends
// non-zero is an error beside what it printed.
type LevelRunner interface {
	Run(ctx context.Context, argv []string) (string, error)
}

// DefaultLevelTimeout is how long one rsync of a rig's level_data may run.
const DefaultLevelTimeout = 10 * time.Minute

// LevelData is what a batch landing brings the rig's data level with, before its
// gate (mw-gq6.1957): lampas's Morpheus cache on the Boost drifted from the home's
// and the gate there went red on a book table the docs had changed.
type LevelData struct {
	// LevelRunner runs the rsync; nil levels nothing.
	LevelRunner LevelRunner
	// LevelHome is this host's home, which a leading `~` in a pair's To is.
	LevelHome string
	// LevelTimeout is the most one rsync may take; zero is DefaultLevelTimeout.
	LevelTimeout time.Duration
}

// levelBeforeTheGate brings each of rules' level_data pairs level, in order, and
// says whether the batch was held: an rsync that failed or timed out holds it as
// this host's gap, carried by a bug, and the gate is not run (the failure is the
// host's, never main's red). On the pair's source host nothing is run. A rig that
// names no level_data, or a landing with no LevelRunner, does nothing.
func (b BatchLand) levelBeforeTheGate(ctx context.Context, rigDir string, rules domain.EpicRequirements, report *BatchReport, nr *NextReport) bool {
	if b.LevelRunner == nil {
		return false
	}
	n := b.Next
	stamp := n.now().UTC().Format("20060102T150405Z")
	for _, pair := range rules.LevelData {
		if pair.SourceHost() == n.Host {
			b.say("level_data: this host is the source of %s", pair.From)
			continue
		}
		to := b.levelPath(pair.To)
		argv := []string{"rsync", "-a", "--stats", "--backup",
			"--backup-dir=" + path.Join(path.Dir(strings.TrimRight(to, "/")), ".level-backup-"+stamp), pair.From, to}
		out, err := b.levelRun(ctx, argv)
		if err != nil {
			return b.holdOnLevelGap(ctx, rigDir, report, nr, pair, argv, levelFailure(out, err))
		}
		b.say("levelled %s from %s: %d files changed", to, pair.From, levelChanged(out))
	}
	return false
}

// levelPath is p with a leading `~` the landing host's home.
func (b BatchLand) levelPath(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		return strings.TrimRight(b.LevelHome, "/") + p[1:]
	}
	return p
}

// levelRun runs argv within the rig's timeout.
func (b BatchLand) levelRun(ctx context.Context, argv []string) (string, error) {
	bound := b.LevelTimeout
	if bound <= 0 {
		bound = DefaultLevelTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, bound)
	defer cancel()
	out, err := b.LevelRunner.Run(ctx, argv)
	if err == nil && ctx.Err() != nil {
		err = ctx.Err()
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return out, fmt.Errorf("rsync timed out after %s", bound)
	}
	return out, err
}

// levelFailure is rsync's last line of output, or the error's own words when it
// printed none.
func levelFailure(out string, err error) string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if line := strings.TrimSpace(lines[len(lines)-1]); line != "" && !strings.Contains(err.Error(), "timed out") {
		return line
	}
	return err.Error()
}

var levelTransferred = regexp.MustCompile(`(?m)^Number of (?:regular )?files transferred: ([\d,]+)`)

// levelChanged is the files rsync's --stats says it transferred: 0 when it says
// none.
func levelChanged(out string) int {
	m := levelTransferred.FindStringSubmatch(out)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.ReplaceAll(m[1], ",", ""))
	return n
}

// holdOnLevelGap holds the batch as this host's gap, as a batch whose tests fail
// here and pass on the home is held (mw-gq6.1958): carried by a bug filed against
// the host, which the rig then waits on rather than on main's head. A bug that
// could not be filed still holds the batch, with nothing for the rig to wait on.
func (b BatchLand) holdOnLevelGap(ctx context.Context, rigDir string, report *BatchReport, nr *NextReport, pair domain.LevelPair, argv []string, line string) bool {
	n := b.Next
	red := &MainRed{
		Tests:   []string{"level_data " + pair.To},
		Command: strings.Join(argv, " "),
		Gap:     &HostGap{Host: n.Host, Home: pair.SourceHost(), Line: line},
	}
	if n.holdBatchOnMainRed(ctx, b.batchCloseOut(report, rigDir), nr, red) {
		report.HeldOnMainRed = true
		report.keepMainRed(red)
		report.Held = fmt.Sprintf("host gap: %s: level_data %s from %s failed: %s; the rig's tests were not run and the stories stay queued; carried by %s", n.Host, pair.To, pair.From, line, red.Bug)
		return true
	}
	report.Held = fmt.Sprintf("host gap: %s: level_data %s from %s failed: %s; the rig's tests were not run", n.Host, pair.To, pair.From, line)
	return true
}
