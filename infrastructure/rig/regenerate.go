package rig

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/domain"
)

// RegenerateLimit is the longest one generator of a rig's regenerated_files may
// run in a landing before it is stopped and the merge undone.
const RegenerateLimit = 10 * time.Minute

// regenerateTail is how many of the last lines of a generator's output a
// refusal says.
const regenerateTail = 6

// Regenerator runs one rig's generator command in a landing worktree and says
// what it wrote, both streams together. A command that does not exit zero is
// an error.
type Regenerator func(ctx context.Context, dir, command string) (string, error)

// WithRegenerator replaces the shell the rig's regenerated_files commands are
// run by, for a test that needs a stand-in for a rig's generator.
func WithRegenerator(run Regenerator) Option {
	return func(w *Worktrees) { w.regenerator = run }
}

// runShell is the Regenerator of a host: `sh -c <command>` in dir.
func runShell(ctx context.Context, dir, command string) (string, error) {
	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	cmd.Dir = dir
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	return out.String(), err
}

// regeneratedBy are the entries of the rig's regenerated_files that list file.
func regeneratedBy(entries []domain.RegeneratedFiles, file string) []domain.RegeneratedFiles {
	var by []domain.RegeneratedFiles
	for _, entry := range entries {
		if entry.Matches(file) {
			by = append(by, entry)
		}
	}
	return by
}

// regenerate settles the files a merge conflicted in that the rig lists as
// regenerated: each takes the target's side (the landing worktree's HEAD is the
// target), each entry that lists one of them runs its command once in dir, what
// the commands rewrote is staged, and a file left holding a conflict marker is
// refused. It says each file with the command that wrote it again, in the order
// of the entries. An error is a refusal that leaves the merge as it stopped,
// for the caller to undo; stopped is git's own words, which it wraps. Its
// "CONFLICT" lines are the ones a batch names when it sets the story aside.
func (w *Worktrees) regenerate(ctx context.Context, dir string, entries []domain.RegeneratedFiles, generated []string, stopped error) ([]application.Regeneration, error) {
	if len(generated) == 0 {
		return nil, nil
	}
	for _, file := range generated {
		if _, err := w.git(ctx, dir, "checkout", "--ours", "--", file); err != nil {
			return nil, refused(stopped, "CONFLICT (regenerated): %s could not take the target's side: %s", file, oneLine(err.Error()))
		}
		if _, err := w.git(ctx, dir, "add", "--", file); err != nil {
			return nil, refused(stopped, "%v", err)
		}
	}
	run := w.regenerator
	if run == nil {
		run = runShell
	}
	// The landing is cut bare: the generator is given the rig's node_modules and
	// ignored inputs for its run only (mw-gq6.1672).
	undo, err := w.provide(ctx, dir)
	defer undo()
	if err != nil {
		return nil, refused(stopped, "CONFLICT (regenerated): %s could not be generated: %v", strings.Join(generated, ", "), err)
	}
	var done []application.Regeneration
	ran := map[string]bool{}
	for _, entry := range entries {
		// Each file is written again by the entry's run for it: the same command
		// for every file when the run holds no {1}, else the file's own, and a
		// command is run once however many files name it.
		var order []string
		mine := map[string][]string{}
		for _, file := range generated {
			if len(regeneratedBy([]domain.RegeneratedFiles{entry}, file)) == 0 {
				continue
			}
			command := entry.RunFor(file)
			if _, seen := mine[command]; !seen {
				order = append(order, command)
			}
			mine[command] = append(mine[command], file)
		}
		for _, command := range order {
			if !ran[command] {
				ran[command] = true
				limited, cancel := context.WithTimeout(ctx, RegenerateLimit)
				said, err := run(limited, dir, command)
				cancel()
				if err != nil {
					return nil, refused(stopped, "CONFLICT (regenerated): %s by `%s` failed: %v; its last lines: %s",
						strings.Join(mine[command], ", "), command, err, lastLines(said))
				}
			}
			for _, file := range mine[command] {
				done = append(done, application.Regeneration{Path: file, Run: command})
			}
		}
	}
	// What the commands rewrote: the tracked files they changed and the files
	// that were in conflict, never what else they left lying about.
	if _, err := w.git(ctx, dir, "add", "-u"); err != nil {
		return nil, refused(stopped, "%v", err)
	}
	for _, file := range generated {
		if marked, err := hasConflictMarker(filepath.Join(dir, filepath.FromSlash(file))); err != nil {
			return nil, refused(stopped, "CONFLICT (regenerated): %s could not be read after its generator ran: %v", file, err)
		} else if marked {
			return nil, refused(stopped, "CONFLICT (regenerated): %s still holds a conflict marker after its generator ran", file)
		}
		if _, err := w.git(ctx, dir, "add", "--", file); err != nil {
			return nil, refused(stopped, "CONFLICT (regenerated): %s was not left by its generator: %s", file, oneLine(err.Error()))
		}
	}
	return done, nil
}

// refused is stopped, git's own refusal of a merge, with why on a line of its
// own after it, as a line that names a CONFLICT as git's do: a batch says of a
// story it set aside the lines of the refusal that name a CONFLICT and no
// other, so words kept in the tail of git's last line were lost with the
// generator's output (mw-gq6.1668). why is one line, whatever it was given.
func refused(stopped error, why string, args ...any) error {
	why = oneLine(fmt.Sprintf(why, args...))
	if !strings.HasPrefix(why, "CONFLICT") {
		why = "CONFLICT (not settled): " + why
	}
	return fmt.Errorf("%w\n%s", stopped, why)
}

// hasConflictMarker reports whether the file at path holds a line git writes
// round a conflict: one that starts with seven < or seven >.
func hasConflictMarker(path string) (bool, error) {
	text, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	for _, line := range strings.Split(string(text), "\n") {
		if strings.HasPrefix(line, "<<<<<<<") || strings.HasPrefix(line, ">>>>>>>") {
			return true, nil
		}
	}
	return false, nil
}

// lastLines are the last few non-empty lines of said, on one line.
func lastLines(said string) string {
	var lines []string
	for _, line := range strings.Split(said, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) > regenerateTail {
		lines = lines[len(lines)-regenerateTail:]
	}
	if len(lines) == 0 {
		return "(it said nothing)"
	}
	return strings.Join(lines, " | ")
}

// oneLine is said with its lines joined, so that it reads as one.
func oneLine(said string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(said, "\n", " ")), " ")
}
