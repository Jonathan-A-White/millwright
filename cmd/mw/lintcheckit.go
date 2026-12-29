package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/beads"
	"github.com/Jonathan-A-White/millwright/infrastructure/config"
)

// newLintCheckItCmd builds `mw lint-checkit`: whether the labels a bead's HOW TO
// CHECK IT quotes are in the rig's src/, and whether each finding of its closing
// comment says its origin and reach.
func newLintCheckItCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "lint-checkit <bead> [--dir <checkout>]",
		Short: "Check a bead's HOW TO CHECK IT labels against the rig's src/, and its findings' Origin: and Reach:",
		Long: "mw lint-checkit <bead> reads the newest HOW TO CHECK IT of the bead's comments, takes each label it quotes\n" +
			"(between double quotes, straight or curly, or between backticks) and looks for it, as a fixed string and\n" +
			"case as written, in the files under the src/ of the bead's rig on this host. It writes nothing.\n\n" +
			"It prints 'lint-checkit <bead>: N quoted labels, M found in src/' and, for labels the source lacks,\n" +
			"'not found in src/: <labels>', and exits non-zero when any label is not found. A bead with no HOW TO CHECK IT,\n" +
			"or one that quotes no label, has no label to check. A rig with no src/ cannot say a label is on the\n" +
			"screen: that is an error, and exits non-zero.\n\n" +
			"With or without a HOW TO CHECK IT, it also reads the closing comment's 'Found, not fixed:' section, as mw next\n" +
			"does, and exits non-zero naming each line that lacks 'Origin: made|missed|old' or 'Reach: seen|likely|edge|none'.\n" +
			"A line that says 'By design? yes', and a section that says nothing, pass.\n\n" +
			"--dir searches <dir>/src instead of the rig's checkout: a Builder passes its worktree (--dir .), which holds the\n" +
			"labels its story adds.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			gateway, err := lintCheckItGateway()
			if err != nil {
				return err
			}
			rigs, _ := config.Rigs()
			result, err := application.LintCheckIt{
				Beads: gateway, Src: sourceFiles{}, Rigs: rigs, Dir: dir, Out: cmd.OutOrStdout(),
			}.Run(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if result.Failed() {
				cmd.SilenceErrors = true
				cmd.SilenceUsage = true
				var why []string
				if n := len(result.Missing); n > 0 {
					why = append(why, fmt.Sprintf("%d quoted labels not found in src/", n))
				}
				if n := len(result.Unmarked); n > 0 {
					why = append(why, fmt.Sprintf("%d finding lines without both Origin: and Reach:", n))
				}
				return fmt.Errorf("lint-checkit %s: %s", args[0], strings.Join(why, ", "))
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&dir, "dir", "", "search <dir>/src instead of the bead's rig checkout")
	return cmd
}

// sourceFileMax bounds what is read of one file; a larger one is no screen text.
const sourceFileMax = 4 << 20

// sourceFiles is the application.SourceText that walks a directory on disk.
type sourceFiles struct{}

func (s sourceFiles) Contains(dir, text string) (bool, error) {
	return s.ContainsInOrder(dir, []string{text})
}

func (sourceFiles) ContainsInOrder(dir string, pieces []string) (bool, error) {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return false, fmt.Errorf("%w: %s", application.ErrNoSource, dir)
	}
	found := errors.New("found")
	err = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if entry.Name() == "node_modules" || entry.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		if info, err := entry.Info(); err != nil || info.Size() > sourceFileMax {
			return nil
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rest := string(body)
		for _, piece := range pieces {
			at := strings.Index(rest, piece)
			if at < 0 {
				return nil
			}
			rest = rest[at+len(piece):]
		}
		return found
	})
	if errors.Is(err, found) {
		return true, nil
	}
	return false, err
}

// lintCheckItGateway is the tracker mw lint-checkit reads a bead's comments
// through: it only reads, so it waits for no other bd (mw-gq6.1999).
func lintCheckItGateway() (*beads.Gateway, error) {
	dir, err := config.Vault()
	if err != nil {
		return nil, err
	}
	host, err := config.Host()
	if err != nil {
		return nil, err
	}
	return readOnlyGateway(dir, host), nil
}
