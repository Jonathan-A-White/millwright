package doctor

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
)

var _ application.DoctorCheck = (*RigObjects)(nil)

// RigObjectsName is what the check is called: in the log, and on the command
// line as `mw doctor rig-objects`.
const RigObjectsName = "rig-objects"

// The rig-objects check's damper, as vault-objects': the cure that sets
// core.fsync leaves nothing to find, so another soon after is one that could
// not do it, or a checkout with empty objects, which no cure mends.
const (
	RigObjectsDamperWait = 5 * time.Minute
	RigObjectsDamperCap  = 6
)

// rigObjectsSection is the section of docs/boost-bootstrap.md on a rig checkout
// with empty objects.
const rigObjectsSection = `docs/boost-bootstrap.md says under "A rig checkout with empty git objects"`

// RigObjects is the check over the git objects of this host's rig checkouts
// (mw-gq6.2196): a Builder's commit is nowhere else until it is pushed. It is
// faulty when a checkout has no core.fsync of its own, or holds an empty object
// file.
//
// Its cure only sets core.fsync, in the checkout's own config, which every
// worktree of it reads. It never touches an object, ref or file of a rig, which
// may hold unpushed work: a checkout with empty objects is named, and left.
type RigObjects struct {
	// Rigs maps a rig's name to its checkout's directory.
	Rigs map[string]string
	// ReadErr is why the host's [rigs] could not be read; nil when they were.
	ReadErr error
	// Program is the program run for git. Empty reads "git".
	Program string

	// backs is the way back of what the last Cure did, read by WayBack.
	backs []string
}

// NewRigObjects is the check over the checkouts rigs names, or over none, saying
// readErr, when the host's config could not be read.
func NewRigObjects(rigs map[string]string, readErr error) *RigObjects {
	return &RigObjects{Rigs: rigs, ReadErr: readErr}
}

// Name implements application.DoctorCheck.
func (r *RigObjects) Name() string { return RigObjectsName }

// rigObjects is what was read of one rig checkout.
type rigObjects struct {
	name, dir string
	// vault is the reading of mw-gq6.2192 over this checkout.
	vault *VaultObjects
	// unset says core.fsync is not set in it.
	unset bool
	// empty is how many empty object files it has.
	empty int
	// unread is why some of it could not be read; nil when all of it was.
	unread error
}

// read reads every rig that is a git clone here, by name. One that cannot be
// read is kept, saying why, and does not stop the others.
func (r *RigObjects) read(ctx context.Context) []rigObjects {
	names := make([]string, 0, len(r.Rigs))
	for name := range r.Rigs {
		names = append(names, name)
	}
	slices.Sort(names)
	var read []rigObjects
	for _, name := range names {
		rig := rigObjects{name: name, dir: r.Rigs[name]}
		rig.vault = &VaultObjects{Dir: rig.dir, Program: r.Program}
		info, err := os.Stat(filepath.Join(rig.dir, ".git", "objects"))
		switch {
		// No such directory, or .git is a file: no clone of its own here.
		case errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR):
			continue
		case err != nil:
			rig.unread = err
		case !info.IsDir():
			continue
		default:
			empty, emptyErr := rig.vault.emptyObjects()
			set, setErr := rig.vault.fsyncSet(ctx)
			rig.empty = len(empty)
			rig.unset = setErr == nil && !set
			rig.unread = errors.Join(emptyErr, setErr)
		}
		read = append(read, rig)
	}
	return read
}

// Probe implements application.DoctorCheck. It reads the checkouts only.
func (r *RigObjects) Probe(ctx context.Context) (application.Verdict, string) {
	if r.ReadErr != nil {
		return application.DoctorCannotTell, "reading this host's [rigs]: " + r.ReadErr.Error()
	}
	var unset, empty, unread []string
	for _, rig := range r.read(ctx) {
		at := rig.name + " (" + rig.dir + ")"
		if rig.unset {
			unset = append(unset, at)
		}
		if rig.empty > 0 {
			empty = append(empty, fmt.Sprintf("%s has %d empty git object file(s)", at, rig.empty))
		}
		if rig.unread != nil {
			unread = append(unread, at+": "+oneLineOf(rig.unread.Error()))
		}
	}
	var faults []string
	if len(unset) > 0 {
		faults = append(faults, "core.fsync is not set, so a power cut can empty a Builder's unpushed commits, in "+strings.Join(unset, ", "))
	}
	if len(empty) > 0 {
		faults = append(faults, strings.Join(empty, ", ")+": nothing mends a rig's objects by itself, so mend by hand, as "+rigObjectsSection)
	}
	verdict := application.DoctorOK
	if len(faults) > 0 {
		verdict = application.DoctorFaulty
	}
	if len(unread) > 0 {
		faults = append(faults, "cannot read "+strings.Join(unread, ", "))
		if verdict == application.DoctorOK {
			verdict = application.DoctorCannotTell
		}
	}
	return verdict, strings.Join(faults, "; ")
}

// Cure implements application.DoctorCheck. It sets core.fsync where a checkout
// has none, and fails naming the checkouts whose empty objects it leaves.
func (r *RigObjects) Cure(ctx context.Context) error {
	r.backs = nil
	if r.ReadErr != nil {
		return fmt.Errorf("reading this host's [rigs]: %w", r.ReadErr)
	}
	var failed []error
	var left []string
	for _, rig := range r.read(ctx) {
		if rig.unset {
			if _, err := rig.vault.git(ctx, "config", "core.fsync", vaultFsync); err != nil {
				failed = append(failed, fmt.Errorf("setting core.fsync in %s: %w", rig.dir, err))
			} else {
				r.backs = append(r.backs, fmt.Sprintf("git -C %s config --unset core.fsync", rig.dir))
			}
		}
		if rig.empty > 0 {
			left = append(left, fmt.Sprintf("%s has %d empty git object file(s)", rig.dir, rig.empty))
		}
	}
	if len(left) > 0 {
		failed = append(failed, fmt.Errorf("no object, ref or file was touched (core.fsync set in %d checkout(s)): %s; step: mend by hand, as %s",
			len(r.backs), strings.Join(left, ", "), rigObjectsSection))
	}
	return errors.Join(failed...)
}

// Damper implements application.DoctorCheck.
func (r *RigObjects) Damper() (time.Duration, int) {
	return RigObjectsDamperWait, RigObjectsDamperCap
}

// WayBack implements application.DoctorCheck.
func (r *RigObjects) WayBack() string {
	if len(r.backs) == 0 {
		return "nothing changed yet: core.fsync is undone with git -C <rig checkout> config --unset core.fsync; no object, ref or file of a rig is touched"
	}
	return strings.Join(r.backs, "; ")
}
