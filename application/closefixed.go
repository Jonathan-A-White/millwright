package application

import (
	"context"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/Jonathan-A-White/millwright/domain"
)

// commitName is what mw close-fixed takes for a commit: hex, short or whole.
var commitName = regexp.MustCompile(`^[0-9a-f]{7,40}$`)

// CloseFixedLine is what a no-commits refusal mail tells the Mayor to run when
// the story's fix is already on main (mw-gq6.1829).
func CloseFixedLine(id string) string {
	return fmt.Sprintf("If its fix is already on main: mw close-fixed %s <commit>", id)
}

// CloseFixed closes a story whose session committed nothing because its fix was
// on the rig's main already (mw close-fixed <story> <commit>), as one command
// where a person ran several (mw-gq6.1829). In order, refusing at the first
// that does not hold and changing nothing: the commit must be on the rig's main
// (as a fetched checkout of this host has it); then, for a story not closed
// already, the claim of any host is given back with the story held (no dispatch
// can take it), a comment names the commit, and the story and its formula are
// closed. Last this host's worktree of the story and its branch are taken away,
// the worktree never forced; a story worked on another host has the one line to
// run there said, which does the same on that host (a closed story has only its
// worktree and branch tidied, and its host is read from its ledger line, as a
// forced close left no claim to name it: mw-gq6.1830).
type CloseFixed struct {
	Tracker   WorkTracker
	Worktrees Worktrees
	// Git reads the rig's main and what it holds.
	Git SweepGit

	// Host is this host, and Rigs is where each rig is checked out on it.
	Host string
	Rigs map[string]string

	// Vault and Seat are where a story closed already has its host read from, the
	// run record its close-out left in the seat's ledger: a close made with bd
	// close --force left no claim to name it (mw-gq6.1830). Without them a closed
	// story is taken to be worked here.
	Vault Vault
	Seat  string

	// Mailbox is where the Mayor is told what an earlier session's closing
	// comment passes on, its findings filed as bugs (passOn); JoinFolds and
	// Events are as a close-out's. Without a mailbox nothing is passed on.
	Mailbox   Mailbox
	JoinFolds bool
	Events    EventLog

	// Paced runs again the paced lists a story closed here is on
	// (pacedafterlanding.go); nil runs none.
	Paced PacedReleaser

	// Out is where the report is printed. A nil Out prints nothing.
	Out io.Writer
}

// CloseFixedReport is what one run did.
type CloseFixedReport struct {
	StoryID, Commit string
	// Main is the ref of the rig's main the commit was found on, and MainSha
	// where that ref is.
	Main, MainSha string
	// Closed is whether this run closed the story, and ClaimGivenBack whether
	// it gave a claim back.
	Closed, ClaimGivenBack bool
	// WorktreeRemoved is whether this host's worktree and branch were taken away.
	WorktreeRemoved bool
	// RunThere is the command to run on Elsewhere, the host the story was worked
	// on, to take away its worktree and branch there.
	RunThere, Elsewhere string
	// Notes are what went wrong that changed nothing of the result.
	Notes []string
}

// String is the report as a person reads it.
func (r CloseFixedReport) String() string {
	var b strings.Builder
	if r.Main != "" {
		fmt.Fprintf(&b, "%s is on %s (at %s)\n", r.Commit, r.Main, short(r.MainSha))
	}
	switch {
	case r.Closed && r.ClaimGivenBack:
		fmt.Fprintf(&b, "%s: claim given back, story closed as fixed on main\n", r.StoryID)
	case r.Closed:
		fmt.Fprintf(&b, "%s: story closed as fixed on main\n", r.StoryID)
	default:
		fmt.Fprintf(&b, "%s: story was closed already\n", r.StoryID)
	}
	if r.WorktreeRemoved {
		b.WriteString("worktree and branch taken away\n")
	}
	if r.RunThere != "" {
		fmt.Fprintf(&b, "on %s run: %s\n", r.Elsewhere, r.RunThere)
	}
	for _, note := range r.Notes {
		fmt.Fprintf(&b, "note: %s\n", note)
	}
	return b.String()
}

// Run closes one story. The error it returns is why nothing more was done; the
// report says what, if anything, was.
func (c CloseFixed) Run(ctx context.Context, storyID, commit string) (CloseFixedReport, error) {
	report, err := c.run(ctx, storyID, commit)
	if c.Out != nil {
		fmt.Fprint(c.Out, report.String())
	}
	return report, err
}

func (c CloseFixed) run(ctx context.Context, storyID, commit string) (CloseFixedReport, error) {
	report := CloseFixedReport{StoryID: storyID, Commit: commit}
	switch {
	case c.Tracker == nil || c.Worktrees == nil || c.Git == nil:
		return report, fmt.Errorf("closing %s: it needs a work tracker, worktrees and git", storyID)
	case c.Host == "":
		return report, fmt.Errorf("closing %s: which host is this? set MW_HOST, or host in the config file", storyID)
	case strings.TrimSpace(storyID) == "":
		return report, fmt.Errorf("closing: which story?")
	case !commitName.MatchString(commit):
		return report, fmt.Errorf("closing %s: %q is not a commit name: name the commit that fixed it by its hash (7 to 40 hex digits)", storyID, commit)
	}
	detail, err := c.Tracker.ShowStory(ctx, storyID)
	if err != nil {
		return report, fmt.Errorf("closing %s: reading the story: %w", storyID, err)
	}
	path := detail.Merged()
	rigDir, checkedOut := c.Rigs[path.Rig]
	if !checkedOut {
		return report, fmt.Errorf("closing %s: the rig %s is not checked out on %s, so its main cannot be read here: run it on a host that has it", storyID, path.Rig, c.Host)
	}
	if err := c.onMain(ctx, rigDir, path.Rig, &report); err != nil {
		return report, fmt.Errorf("closing %s: %w", storyID, err)
	}

	worked := ClaimHost(detail.Assignee)
	if worked == "" && path.Host != domain.HostAuto {
		worked = path.Host
	}
	// A story closed already may have no claim to say where it was worked (bd
	// close --force clears it), so the host is read from its run record, the
	// seat's ledger. With none named a run here is taken as asked: this host's
	// worktree and branch are tidied.
	closedAlready := detail.Status == StatusClosed
	if closedAlready {
		worked = c.ranOn(ctx, detail.Story.ID, storyID)
	} else if err := c.close(ctx, detail, &report); err != nil {
		return report, err
	} else {
		c.passOn(ctx, detail, &report)
		c.releasePaced(ctx, detail, &report)
	}
	if worked != "" && worked != c.Host {
		report.Elsewhere = worked
		report.RunThere = fmt.Sprintf("mw close-fixed %s %s", storyID, commit)
		return report, nil
	}
	return report, c.tidy(ctx, rigDir, &report)
}

// ranNote is the note of a ledger line that says which host dispatched the story.
var ranNote = regexp.MustCompile(`dispatched by mw on ([^\s;|]+)`)

// ranOn is the host the newest line of the seat's ledger for the story says
// worked it, or "" when the ledger cannot be read, holds no line for it or names
// no host (mw-gq6.1830).
func (c CloseFixed) ranOn(ctx context.Context, ids ...string) string {
	if c.Vault == nil || c.Seat == "" {
		return ""
	}
	lines, err := c.Vault.ReadLedger(ctx, c.Seat)
	if err != nil {
		return ""
	}
	host := ""
	for _, line := range lines {
		for _, id := range ids {
			if id == "" || !LedgerNamesStory(line, id) {
				continue
			}
			host = ""
			if found := ranNote.FindStringSubmatch(line); found != nil {
				host = found[1]
			}
			break
		}
	}
	return host
}

// onMain reads the rig's main fresh and checks the commit is in it; a refusal
// says so in a sentence.
func (c CloseFixed) onMain(ctx context.Context, rigDir, rig string, report *CloseFixedReport) error {
	if err := c.Git.Fetch(ctx, rigDir); err != nil {
		return fmt.Errorf("fetching %s to read its main: %w", rig, err)
	}
	refs, err := c.Git.MainRefs(ctx, rigDir)
	if err != nil || len(refs) == 0 {
		return fmt.Errorf("the main of %s could not be read in %s: %v", rig, rigDir, err)
	}
	main := refs[0]
	in, err := c.Git.Contains(ctx, rigDir, main.Sha, report.Commit)
	if err != nil || !in {
		said := fmt.Sprintf("commit %s is not on %s's main (%s at %s), so nothing was changed", report.Commit, rig, main.Name, short(main.Sha))
		if err != nil {
			said += fmt.Sprintf(" (%s: %v)", rigDir, err)
		}
		return fmt.Errorf("%s", said)
	}
	report.Main, report.MainSha = main.Name, main.Sha
	return nil
}

// close gives the claim back, leaving the story held so that no dispatch takes
// it, comments, and closes the story and its formula.
func (c CloseFixed) close(ctx context.Context, detail StoryDetail, report *CloseFixedReport) error {
	id := detail.Story.ID
	if id == "" {
		id = report.StoryID
	}
	if detail.Assignee != "" {
		if err := c.Tracker.HoldClaimHeldBy(ctx, id, detail.Assignee, detail.ClaimedAt); err != nil {
			return fmt.Errorf("closing %s: the claim of %s could not be given back, so nothing was closed: %w", id, detail.Assignee, err)
		}
		report.ClaimGivenBack = true
	}
	seen := fmt.Sprintf("%s is on %s (%s at %s)", report.Commit, detail.Merged().Rig+"'s main", report.Main, short(report.MainSha))
	comment := fmt.Sprintf("mw close-fixed on %s: the session committed nothing because the fix was on main already: commit %s. %s. The story is closed as fixed; its worktree and branch %s are taken away on the host that worked it.",
		c.Host, report.Commit, seen, StoryBranch(id))
	if err := c.Tracker.CommentOnStory(ctx, id, comment); err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("the comment could not be written: %v", err))
	}
	reason := fmt.Sprintf("already fixed on main by %s (%s)", report.Commit, report.Main)
	if err := c.Tracker.CloseStory(ctx, id, reason); err != nil {
		return fmt.Errorf("closing %s: the claim is given back but the story could not be closed (run the same command again): %w", id, err)
	}
	report.Closed = true
	if root := detail.Molecule.RootID; root != "" {
		why := FormulaClosedWhy("mw close-fixed", c.Host, id, "fixed on main by "+report.Commit)
		if _, err := closeFormulaWith(ctx, c.Tracker, root, why, func(bead string) error { return c.Tracker.CloseStory(ctx, bead, why) }); err != nil {
			report.Notes = append(report.Notes, fmt.Sprintf("the formula %s could not be closed (mw tidy closes it): %v", root, err))
		}
	}
	return nil
}

// passOn passes on what the session of the story closed wrote in its closing
// comment, which no landing will (mw-gq6.2250): its findings are filed and the
// Mayor mailed. Without a mailbox and a vault nothing is read.
func (c CloseFixed) passOn(ctx context.Context, detail StoryDetail, report *CloseFixedReport) {
	if c.Mailbox == nil || c.Vault == nil {
		return
	}
	n := Next{
		Tracker: c.Tracker, Vault: c.Vault, Mailbox: c.Mailbox, Events: c.Events,
		Host: c.Host, Seat: c.Seat, Rigs: c.Rigs, JoinFolds: c.JoinFolds,
	}
	n.Rules, _ = c.Vault.(EpicRules)
	n.Files, _ = c.Vault.(VaultFiles)
	n.RigFacts, _ = c.Vault.(RigFactFiles)
	n.Errors, _ = c.Vault.(ErrorFiles)
	why := fmt.Sprintf("already fixed on %s by %s: closed by mw close-fixed", detail.Merged().Branch, report.Commit)
	said := NextReport{StoryID: report.StoryID, Host: c.Host}
	n.passOnFromAnEarlierSession(ctx, detail, why, &said)
	report.Notes = append(report.Notes, said.Notes...)
}

// releasePaced runs the paced lists that name the story just closed, as a
// landing does (application/pacedafterlanding.go), and notes what each did; a
// list that fails is one of those notes and undoes nothing (mw-gq6.2237).
func (c CloseFixed) releasePaced(ctx context.Context, detail StoryDetail, report *CloseFixedReport) {
	if c.Paced == nil {
		return
	}
	id := detail.Story.ID
	if id == "" {
		id = report.StoryID
	}
	report.Notes = append(report.Notes, c.Paced.ReleaseAfter(ctx, []string{id})...)
}

// tidy takes this host's worktree of the story and its branch away, the
// worktree never forced: one that holds uncommitted work stays, and the error
// says so.
func (c CloseFixed) tidy(ctx context.Context, rigDir string, report *CloseFixedReport) error {
	dir, branch := WorktreeDir(rigDir, report.StoryID), StoryBranch(report.StoryID)
	there, err := c.Worktrees.Exists(ctx, rigDir, dir, branch)
	if err != nil {
		return fmt.Errorf("checking whether %s or %s is there: %w", dir, branch, err)
	}
	if !there {
		return nil
	}
	if err := c.Worktrees.RemoveWithoutForce(ctx, rigDir, dir); err != nil {
		return fmt.Errorf("the worktree %s was kept (it may hold uncommitted work: look, then remove it with git worktree remove --force): %w", dir, err)
	}
	if err := c.Worktrees.DeleteBranch(ctx, rigDir, branch); err != nil {
		return fmt.Errorf("the worktree %s is gone, but the branch %s could not be deleted: %w", dir, branch, err)
	}
	report.WorktreeRemoved = true
	return nil
}
