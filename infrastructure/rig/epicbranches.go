package rig

import (
	"context"
	"fmt"
	"strings"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/domain"
)

// Worktrees satisfies the port a rig's epic branches are read through.
var _ application.EpicBranches = (*Worktrees)(nil)

// EpicBranches implements application.EpicBranches: one ls-remote of the origin, so
// that a branch made or taken away since the last fetch is told as it is now, and
// nothing of the rig's checkout is touched.
func (w *Worktrees) EpicBranches(ctx context.Context, rigDir string) (main string, branches []string, err error) {
	listed, err := w.git(ctx, rigDir, "ls-remote", "--symref", w.remote, "HEAD", "refs/heads/"+domain.EpicBranchPrefix+"*")
	if err != nil {
		return "", nil, err
	}
	for _, line := range strings.Split(listed, "\n") {
		said, ref, _ := strings.Cut(line, "\t")
		if head, ok := strings.CutPrefix(said, "ref: refs/heads/"); ok && ref == "HEAD" {
			main = head
		}
		if branch, ok := strings.CutPrefix(ref, "refs/heads/"+domain.EpicBranchPrefix); ok {
			branches = append(branches, domain.EpicBranchPrefix+branch)
		}
	}
	if main == "" {
		return "", nil, fmt.Errorf("%s of %s names no default branch", w.remote, rigDir)
	}
	return main, branches, nil
}
