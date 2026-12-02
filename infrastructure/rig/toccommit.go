package rig

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/domain"
)

var _ application.TocCommitter = (*Worktrees)(nil)

// CommitToc implements application.TocCommitter: each of files is read from the
// worktree, given the table of contents mw toc fix gives it (domain.ApplyToc at
// the default threshold), written back, and the files that changed are committed
// by themselves under message. A file that cannot be read or written, or a fix
// that changes none of them, is an error with nothing committed.
func (w *Worktrees) CommitToc(ctx context.Context, worktree string, files []string, message string) error {
	if worktree == "" || strings.TrimSpace(message) == "" || len(files) == 0 {
		return fmt.Errorf("mw toc fix in a worktree needs the worktree, the docs and a message")
	}
	var changed []string
	for _, file := range files {
		clean := filepath.Clean(filepath.FromSlash(file))
		if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
			return fmt.Errorf("toc: %s is not a path inside the worktree", file)
		}
		path := filepath.Join(worktree, clean)
		info, err := os.Stat(path)
		if err != nil {
			return fmt.Errorf("toc: reading %s: %w", file, err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("toc: reading %s: %w", file, err)
		}
		text := string(data)
		if domain.TocStateOf(text, domain.TocMinHeadings) == domain.TocFine {
			continue
		}
		if err := os.WriteFile(path, []byte(domain.ApplyToc(text, domain.TocMinHeadings)), info.Mode().Perm()); err != nil {
			return fmt.Errorf("toc: writing %s: %w", file, err)
		}
		changed = append(changed, file)
	}
	if len(changed) == 0 {
		return fmt.Errorf("toc: none of %s needs a table of contents written in %s", strings.Join(files, ", "), worktree)
	}
	args := append([]string{"add", "--"}, changed...)
	if _, err := w.git(ctx, worktree, args...); err != nil {
		return err
	}
	args = append([]string{"commit", "-q", "-m", message, "--"}, changed...)
	_, err := w.git(ctx, worktree, args...)
	return err
}
