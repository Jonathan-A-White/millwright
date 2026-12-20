package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/config"
	"github.com/Jonathan-A-White/millwright/infrastructure/memoryqueries"
)

// newMemoryCmd builds `mw memory`: the Mayor places, replaces and retires the
// typed facts of a rig kept as facts in the Builder's seat.
func newMemoryCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "memory",
		Short: "Place, replace, retire, list, query, count queries of, eval, demote, promote and make room among the facts the Builder's seat keeps of a rig",
		Long: "A rig kept as facts has a folder in the Builder's seat, seats/builder/rigs/<rig>/, with an\n" +
			"about.md and facts/<slug>.md, one typed fact a file. These verbs are how the Mayor changes\n" +
			"them: each writes files, prints each file it wrote, commits those files alone and pushes\n" +
			"them (a push that does not go is said on stderr, the commit kept). None deletes a fact:\n" +
			"one that is replaced or retired keeps its sentence, and why. migrate turns a rig's one memory file into facts, once.",
		Args: cobra.NoArgs,
	}
	root.AddCommand(newMemoryAddCmd(), newMemorySupersedeCmd(), newMemoryRetireCmd(),
		newMemoryRecheckCmd(), newMemoryListCmd(), newMemoryMigrateCmd(), newMemoryQueryCmd(), newMemoryEvalCmd(),
		newMemoryDemoteCmd(), newMemoryPromoteCmd(), newMemoryStatsCmd(), newMemoryMakeRoomCmd())
	return root
}

// memoryFor reads the vault and the budget a memory verb needs.
func memoryFor(cmd *cobra.Command) (application.Memory, error) {
	dir, err := config.Vault()
	if err != nil {
		return application.Memory{}, err
	}
	budget, err := config.RigMemoryBytes()
	if err != nil {
		return application.Memory{}, err
	}
	files := recordingVault(dir)
	rigs, err := config.Rigs()
	if err != nil {
		return application.Memory{}, err
	}
	return application.Memory{
		Landed:     landedStories(dir),
		Configured: func(rig string) bool { _, ok := rigs[rig]; return ok },
		Files:      files, Vault: files, Legacy: files, Head: files.Head, Seat: BuilderSeat, Budget: budget, Out: cmd.OutOrStdout(),
		Queries: memoryQueryLog(), Story: os.Getenv("MW_STORY"), Warn: cmd.ErrOrStderr(),
	}, nil
}

// landedStories reads which of the stories ids names are closed and landed from
// the tracker; the host and the tracker are only asked for when make-room needs it.
func landedStories(dir string) func(context.Context, []string) (map[string]bool, error) {
	return func(ctx context.Context, ids []string) (map[string]bool, error) {
		host, err := config.Host()
		if err != nil {
			return nil, err
		}
		details, err := readOnlyGateway(dir, host).ShowBeads(ctx, ids)
		if err != nil {
			return nil, err
		}
		landed := map[string]bool{}
		for _, d := range details {
			landed[d.Story.ID] = application.StoryLanded(d)
		}
		return landed, nil
	}
}

// memoryQueryLog is this host's log of memory queries, ~/.local/state/mw/
// memory-queries.jsonl: host state, never the vault. nil when there is no home
// directory to keep it in, which leaves queries unlogged.
func memoryQueryLog() application.MemoryQueryLog {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return memoryqueries.New(filepath.Join(home, ".local", "state", "mw", memoryqueries.File))
}

func newMemoryAddCmd() *cobra.Command {
	var kind, subject, source, slug, boot, question, notTwin string
	var makeRoom bool
	cmd := &cobra.Command{
		Use:   "add <rig> --kind gotcha|decision --subject <s> --source <src> [--slug <slug>] [--not-twin \"<why>\"] [--make-room] [--boot no --question \"<terms>\"] \"<sentence>\"",
		Short: "Write a new current fact for a rig",
		Long: "add writes facts/<slug>.md with status current and since today (UTC). The slug defaults to the\n" +
			"sentence's first five words, lower-case and hyphenated. The source is a bead, rig@sha or\n" +
			"mayor:<date>. After writing it prints 'near: <slug> <first words>' for the (at most 5) current facts of the\n" +
			"same subject, or sharing four long words with the sentence, most similar first (the share of long\n" +
			"words the two sentences have in common), so a repeated rule is seen, then says\n" +
			"'added <slug>' (with '(near: <slug>)' when it named near facts). A refusal prints 'not added: <why>' and\n" +
			"exits non-zero. A sentence that nearly repeats a current fact (at least 3 shared long words and 3/4 of\n" +
			"all its long words shared) is refused, naming that fact's slug and sentence, and nothing is written, unless\n" +
			"--not-twin \"<why>\" says why it is not a twin (an empty why is refused). It makes the folder of a rig the config names that the seat keeps nothing of; it refuses\n" +
			"a rig the config does not name and has no folder, a --slug that already has a file\n" +
			"(one flagged recheck is to be superseded or retired; a slug made from the sentence that is taken\n" +
			"is stepped to the next free one, with -2, -3 ..., and printed in the 'added <slug>' line), a sentence with a newline and a kind\n" +
			"that is not gotcha or decision. An add that takes the boot render over its budget still writes the\n" +
			"fact, then WARNs with the overage and the command `mw memory make-room <rig> --bytes 0`, or, when make-room\n" +
			"could take nothing, says 'make-room frees nothing' and gives `mw memory demote <rig> <slug> --question '<terms>'`\n" +
			"for the fact just added (the add line a Landed mail prints carries --make-room for this);\n" +
			"--make-room runs that first, for the new line's own size (see make-room). When it cannot free the bytes\n" +
			"(every boot fact placed within 2 days, so none may be taken), it writes the new fact demoted (boot: no) with\n" +
			"the eval question make-room would give it (its first eight words; a decision's second question is its subject\n" +
			"plus them), checked to put it in the top 3, appends that question to eval.md, leaves the render unchanged and says\n" +
			"'added <slug> demoted: no room in the boot render'; only when no question ranks it top 3 does it add nothing\n" +
			"('not added: <why>', exit non-zero). The fact is then found by mw memory query, not lost.\n" +
			"A new fact that ranks ahead of an expected fact and pushes it out of the top 3 of an eval.md question is\n" +
			"named in a 'WARN: eval question at line N' line.\n" +
			"--boot no writes the fact demoted (boot: no), for a line the rig's own test enforces: it needs --question,\n" +
			"which is appended to eval.md with the fact as its expect after it is checked to put the fact in the top 3\n" +
			"(one term per word of the question; else nothing is written), and the fact and eval.md are committed together.\n" +
			"--question goes only with --boot no.\n" +
			"A sentence that begins with - is passed after a bare --: add <rig> --kind ... --source <src> -- \"<sentence>\".",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if boot != "yes" && boot != "no" {
				return fmt.Errorf("--boot is yes or no, not %q", boot)
			}
			memory, err := memoryFor(cmd)
			if err != nil {
				return err
			}
			return memory.Add(cmd.Context(), application.MemoryAdd{
				Rig: args[0], Slug: slug, Subject: subject, Source: source,
				Kind: application.FactKind(kind), Sentence: args[1], MakeRoom: makeRoom,
				NoBoot: boot == "no", Question: question, NotTwin: notTwinFlag(cmd, notTwin),
			})
		},
	}
	cmd.Flags().StringVar(&kind, "kind", "", "gotcha or decision")
	cmd.Flags().StringVar(&subject, "subject", "", "what the fact is about; facts are grouped by it")
	cmd.Flags().StringVar(&source, "source", "", "a bead, rig@sha or mayor:<date>")
	cmd.Flags().StringVar(&slug, "slug", "", "the file's name; default the sentence's first five words")
	cmd.Flags().BoolVar(&makeRoom, "make-room", false, "first demote old gotchas, then decisions over 14 days old, to make room in the boot render for this line (see make-room)")
	cmd.Flags().StringVar(&boot, "boot", "yes", "yes, or no to write the fact demoted (needs --question)")
	cmd.Flags().StringVar(&notTwin, "not-twin", "", "why the sentence is not a twin of the current fact it nearly repeats; add refuses a twin without it")
	cmd.Flags().StringVar(&question, "question", "", "with --boot no: the eval question that finds the fact, terms separated by spaces")
	_ = cmd.MarkFlagRequired("kind")
	_ = cmd.MarkFlagRequired("subject")
	_ = cmd.MarkFlagRequired("source")
	return cmd
}

// notTwinFlag is the --not-twin reason when the flag was given, even empty, else nil.
func notTwinFlag(cmd *cobra.Command, why string) *string {
	if !cmd.Flags().Changed("not-twin") {
		return nil
	}
	return &why
}

func newMemorySupersedeCmd() *cobra.Command {
	var source, slug, by string
	var makeRoom bool
	cmd := &cobra.Command{
		Use:   "supersede <rig> <slug> (--source <src> [--slug <new>] [--make-room] \"<sentence>\" | --by <existing-slug>)",
		Short: "Replace a fact with a new current one, linking the two",
		Long: "supersede writes a new current fact (with supersedes: <old>, the old one's subject and kind)\n" +
			"and marks the old one superseded, with superseded-by: <new>. It refuses a slug that is\n" +
			"unknown or already superseded or retired. A demoted old fact (boot: no) gives a demoted new\n" +
			"one. The eval.md questions that expect the old one are run with the old one superseded (it\n" +
			"ranks after every current fact): one that finds the new one expects it too, and when it no\n" +
			"longer finds the old one the new one replaces it; one that does not find the new one is\n" +
			"named in a 'WARN: eval question at line N' line, since it fails until an expect is added.\n" +
			"It prints the render size against the budget, and WARNs when it is over (a longer new sentence can grow\n" +
			"it). --make-room first makes room for that growth as add --make-room does (the line a Landed mail prints\n" +
			"carries it); when nothing can be taken it writes the new fact demoted (boot: no) with the eval question\n" +
			"make-room would give it and says 'superseded <old> with <new> demoted: no room in the boot render'. A slug made\n" +
			"from the sentence that is taken (by the old fact or another) is not refused: the next free one, the same words\n" +
			"with -2, -3 ..., is used and printed in the 'superseded <old> with <new>' line; a --slug that is taken is refused.\n" +
			"With --by <existing-slug> and no sentence, supersede adds no fact: it retires <slug> with the\n" +
			"reason 'superseded by <existing-slug>' (as retire does, carrying eval.md questions to it) and\n" +
			"refuses a --by slug that is unknown, not current or the same fact. --by cannot be combined\n" +
			"with a sentence, --slug, --source or --make-room. A sentence that begins with - follows a bare --.",
		Args: func(cmd *cobra.Command, args []string) error {
			if by != "" {
				return cobra.ExactArgs(2)(cmd, args)
			}
			return cobra.ExactArgs(3)(cmd, args)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if by == "" && source == "" {
				return fmt.Errorf("required flag(s) \"source\" not set (or pass --by <existing-slug>)")
			}
			memory, err := memoryFor(cmd)
			if err != nil {
				return err
			}
			req := application.MemorySupersede{Rig: args[0], Old: args[1], Slug: slug, Source: source, By: by, MakeRoom: makeRoom}
			if len(args) > 2 {
				req.Sentence = args[2]
			}
			return memory.Supersede(cmd.Context(), req)
		},
	}
	cmd.Flags().StringVar(&source, "source", "", "a bead, rig@sha or mayor:<date>")
	cmd.Flags().StringVar(&slug, "slug", "", "the new fact's file name; default its sentence's first five words")
	cmd.Flags().BoolVar(&makeRoom, "make-room", false, "first demote old facts to make room in the boot render for a longer new sentence, or write the new fact demoted when none can be taken (see add)")
	cmd.Flags().StringVar(&by, "by", "", "an existing current fact that replaces this one: retire it with the reason 'superseded by <slug>', adding no fact")
	return cmd
}

func newMemoryRetireCmd() *cobra.Command {
	var reason string
	cmd := &cobra.Command{
		Use:   "retire <rig> <slug> --reason <why>",
		Short: "Retire a fact, keeping its sentence and the reason",
		Long: "retire sets status retired, retired: today and the reason. The file stays. It refuses a slug\n" +
			"that is unknown or already retired. A fact ranks after every current one once retired, so each\n" +
			"eval.md question that expects it is run over the facts as they will be: one that no longer\n" +
			"finds it in its top 3 is named in a 'WARN: eval question at line N' line, since mw memory\n" +
			"eval fails on it until an expect is added. A reason that begins 'merged into <slug>' or\n" +
			"'superseded by <slug>', naming a current fact, replaces the expect with that slug when the\n" +
			"question finds it (it adds the slug while the question still finds the retired one), as\n" +
			"supersede does.",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			memory, err := memoryFor(cmd)
			if err != nil {
				return err
			}
			return memory.Retire(cmd.Context(), args[0], args[1], reason)
		},
	}
	cmd.Flags().StringVar(&reason, "reason", "", "why the fact is retired")
	_ = cmd.MarkFlagRequired("reason")
	return cmd
}

func newMemoryRecheckCmd() *cobra.Command {
	var why string
	cmd := &cobra.Command{
		Use:   "recheck <rig> <slug> [--why <text>]",
		Short: "Flag a fact as in doubt, so that it is no longer read at boot",
		Long: "recheck sets status recheck, appending --why to the reason. A Builder reads current facts\n" +
			"only; supersede or retire settles a fact in doubt, and add refuses its slug meanwhile. A\n" +
			"flagged fact ranks after every current one, so each eval.md question that expects it and no\n" +
			"longer finds it in its top 3 is named in a 'WARN: eval question at line N' line, since mw\n" +
			"memory eval fails on it until an expect is added.",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			memory, err := memoryFor(cmd)
			if err != nil {
				return err
			}
			return memory.Recheck(cmd.Context(), args[0], args[1], why)
		},
	}
	cmd.Flags().StringVar(&why, "why", "", "what is in doubt")
	return cmd
}

func newMemoryListCmd() *cobra.Command {
	var status string
	var oldest, current bool
	cmd := &cobra.Command{
		Use:   "list <rig> [--current | --status current|recheck|superseded|retired] [--oldest]",
		Short: "List a rig's facts and the size of what a Builder reads against the budget",
		Long: "list prints one line a fact, 'slug  status  kind  [subject]  since  source', current facts\n" +
			"first and by subject (--oldest: by since, oldest first), then a line with the size of the\n" +
			"render a Builder reads against the budget (config rig_memory_bytes). --current lists only the\n" +
			"current facts, leaving out the recheck, superseded and retired ones (the render size is still\n" +
			"printed); it cannot be combined with --status. Exit 0.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			memory, err := memoryFor(cmd)
			if err != nil {
				return err
			}
			return memory.List(cmd.Context(), application.MemoryList{
				Rig: args[0], Status: application.FactStatus(status), Oldest: oldest, Current: current,
			})
		},
	}
	cmd.Flags().StringVar(&status, "status", "", "only facts of this status")
	cmd.Flags().BoolVar(&oldest, "oldest", false, "oldest first, by since")
	cmd.Flags().BoolVar(&current, "current", false, "only current facts: no recheck, superseded or retired one")
	return cmd
}

func newMemoryMigrateCmd() *cobra.Command {
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "migrate <rig> [--dry-run]",
		Short: "Turn a rig's one memory file and its archive into an about text and facts",
		Long: "migrate reads seats/builder/rigs/<rig>.md and <rig>-archive.md and writes about.md and one\n" +
			"fact file each under seats/builder/rigs/<rig>/. The head of the memory file (the whole of it\n" +
			"under 600 bytes, else the first 600 cut at a sentence end, with a warning) is the about\n" +
			"text; each '- ' line, with the lines indented under it joined to it, is a current fact, and each of the archive's a retired one, with the\n" +
			"date and name of the heading it sat under. A fact's source is the last bead id in brackets\n" +
			"on its line, else mayor:<file>@<vault HEAD>; its kind decision under a heading with 'Before\n" +
			"you start' or 'Decided' in it, else gotcha; its subject the first path-like token (a <placeholder> kept\n" +
			"whole) or one-word backticked token of at most 40 characters, else general; its since a date in the line, else today. A line it cannot place is\n" +
			"printed as 'not placed' and left out. --dry-run prints every fact and writes nothing.\n" +
			"Otherwise it removes the two files it read, then commits what it wrote and removed (message\n" +
			"'mw memory migrate <rig>') and pushes it itself. It\n" +
			"refuses a rig that already has a facts folder, and one with no memory file.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			memory, err := memoryFor(cmd)
			if err != nil {
				return err
			}
			return memory.Migrate(cmd.Context(), application.MemoryMigrate{Rig: args[0], DryRun: dryRun})
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "print every fact it would write, and write nothing")
	return cmd
}

func newMemoryQueryCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "query <rig> <term>...",
		Short: "Find a rig's facts by term, of every status, with the facts related to them",
		Long: "query prints each fact of the rig in which every term starts a word (or is a word) of its\n" +
			"subject, sentence, slug or source, case aside, whatever its status: 'slug  status  [subject]\n" +
			"sentence (source)', a superseded fact adding 'superseded by <slug>' and a retired one\n" +
			"'retired <date>: <reason>'. Current facts come first. After the hits come the facts with a\n" +
			"hit's subject and those along a hit's supersedes chain, each marked 'related'. It is how a\n" +
			"Builder finds what boot does not show. Each run is logged (rig, terms, hits, the story from\n" +
			"$MW_STORY) to ~/.local/state/mw/memory-queries.jsonl, host state and not the vault: see\n" +
			"stats. It reads files and runs no git command, so it may be run from a worktree. Exit 1, saying 'no fact matches', when nothing hits.\n" +
			"One term per argument: mw memory query kiln gate lint has two terms; \"gate lint\" in quotes is one term,\n" +
			"which hits only a word that starts with all of it.",
		Args: cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			memory, err := memoryFor(cmd)
			if err != nil {
				return err
			}
			return memory.Query(cmd.Context(), application.MemoryQuery{Rig: args[0], Terms: args[1:]})
		},
	}
}

func newMemoryEvalCmd() *cobra.Command {
	var fix, reword bool
	cmd := &cobra.Command{
		Use:   "eval <rig> [--fix [--reword]]",
		Short: "Run a rig's scripted questions against its facts: the pass bar for its memory",
		Long: "eval reads seats/builder/rigs/<rig>/eval.md, blocks of 'Q: <what a Builder would ask>' and\n" +
			"'expect: <slug>[, <slug>...]' separated by blank lines ('#' lines are comments), and runs\n" +
			"each Q as a query (its words as terms, the stop words a, an, the, to, of, in, on, is, does,\n" +
			"how, what, when and where dropped). It prints 'PASS <rank> <slug>  Q' for each expected fact\n" +
			"found in the top three results and 'FAIL <slug> not in top 3  Q' for each that is not. An\n" +
			"expected fact that is superseded or retired is dead, whatever its rank: it prints\n" +
			"'STALE <slug>: superseded by <head> (<status>)  Q' or 'STALE <slug>: retired: <reason>  Q',\n" +
			"counts as a FAIL, and the command exits 1 when any question fails. A flagged (recheck) fact is\n" +
			"not stale. A rig with no eval.md prints 'no eval' and exits 0. It reads files and runs no git\n" +
			"command. mw status says 'eval failing' for a rig that fails.\n\n" +
			"--fix rewrites eval.md so that nothing stale is expected, and commits it in the vault: a\n" +
			"stale slug is replaced by the current fact that took its place (the end of its supersede\n" +
			"chain, or the one a retire reason says it was merged into or superseded by) unless the\n" +
			"question already expects that fact; it is dropped when there is none, when that fact is\n" +
			"itself retired or when the question already expects it; a question left with no expect is\n" +
			"removed whole. It prints one line for each change and leaves the rest of eval.md as it was.\n" +
			"A FAIL that is not stale is not touched: it is printed, and the command exits 1.\n\n" +
			"--fix runs again each question it gave a new expect. One the new fact does not put in the top\n" +
			"three prints 'REWORD <slug>  Q  (missing from the fact: <terms>)', naming the words of the\n" +
			"question the fact lacks (a query needs every term), and the command exits 1. --reword, with\n" +
			"--fix, drops those words from the question and runs it again, keeping the change (committed\n" +
			"with the rest of the fix) only when the question then finds its facts in the top three; else\n" +
			"it prints REWORD as above and leaves the question's words as they were. --reword also looks\n" +
			"at a question that is not stale but fails (one an earlier --fix rewrote and left failing), and\n" +
			"drops the words its fact lacks in the same way. A question whose fact holds every one of its\n" +
			"words but ranks below the top three is strengthened: --reword appends the fact's next sentence\n" +
			"words that the question lacks (and every expected fact holds), in order, until it ranks in the\n" +
			"top three or has ten terms, and keeps that only when it then passes; else it prints REWORD\n" +
			"and leaves the question as it was. With nothing stale and nothing it can mend it prints\n" +
			"'nothing stale' and changes nothing.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			memory, err := memoryFor(cmd)
			if err != nil {
				return err
			}
			if reword && !fix {
				return fmt.Errorf("--reword goes with --fix")
			}
			if reword {
				return memory.EvalFixReword(cmd.Context(), args[0])
			}
			if fix {
				return memory.EvalFix(cmd.Context(), args[0])
			}
			return memory.Eval(cmd.Context(), args[0])
		},
	}
	cmd.Flags().BoolVar(&fix, "fix", false, "rewrite eval.md so that no expect names a superseded or retired fact")
	cmd.Flags().BoolVar(&reword, "reword", false, "with --fix, drop from a rewritten question the words its new fact lacks, if it then passes")
	return cmd
}

func newMemoryDemoteCmd() *cobra.Command {
	var question string
	var auto bool
	cmd := &cobra.Command{
		Use:   "demote <rig> <slug> [--question \"<terms>\" | --auto-question]",
		Short: "Keep a current fact out of the boot render, as long as the rig's eval still finds it",
		Long: "demote sets boot: no on a current fact, so that boot does not show it. The fact stays\n" +
			"current, and query shows it and list marks it 'boot:no'. It is refused, saying 'no eval\n" +
			"question finds <slug>; add one to eval.md first', unless some question in the rig's eval.md\n" +
			"has the slug in its expect and that question passes (see eval). It also refuses a slug that\n" +
			"is unknown, not current or already demoted. --question appends 'Q: <terms>' and\n" +
			"'expect: <slug>' to eval.md first, checks that the question passes (else nothing is\n" +
			"written), demotes the fact, and commits eval.md and the fact in one commit.\n" +
			"One term per argument, as in query: the words of --question are separate terms, each of which must start a\n" +
			"word of the fact's slug, subject, sentence or source, and the fact must rank in the top 3 of them.\n" +
			"--auto-question makes the question itself, as make-room does: the fact's slug's words, else the first eight\n" +
			"words of its sentence, else its subject with them; the first of four or more terms that puts the fact\n" +
			"in the top 3 is used (the sentence's next words are added when its first eight have fewer than four\n" +
			"terms; a shorter question only when none of four does); else nothing is changed. It cannot be combined with --question.",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if auto && question != "" {
				return fmt.Errorf("--auto-question cannot be combined with --question")
			}
			memory, err := memoryFor(cmd)
			if err != nil {
				return err
			}
			if auto {
				return memory.DemoteAuto(cmd.Context(), args[0], args[1])
			}
			return memory.Demote(cmd.Context(), args[0], args[1], question)
		},
	}
	cmd.Flags().BoolVar(&auto, "auto-question", false, "make the question from the fact's slug, sentence and subject, and use the first that finds it in the top 3")
	cmd.Flags().StringVar(&question, "question", "", "a question that should find the fact; appended to eval.md with the fact as its expect")
	return cmd
}

func newMemoryPromoteCmd() *cobra.Command {
	var makeRoom bool
	cmd := &cobra.Command{
		Use:   "promote <rig> <slug> [--make-room]",
		Short: "Put a demoted fact back into the boot render",
		Long: "promote removes boot: no from a fact that demote kept out of boot. It refuses a slug that\n" +
			"is unknown or not demoted. The fact's line grows the boot render: when that takes it over\n" +
			"its budget, promote WARNs as add does, naming make-room, or, when make-room can take\n" +
			"nothing, the demote that mends it. --make-room first makes room for the fact as add\n" +
			"--make-room does; when nothing can be taken it says 'not promoted', changes nothing and\n" +
			"exits 1, the fact staying demoted.",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			memory, err := memoryFor(cmd)
			if err != nil {
				return err
			}
			return memory.Promote(cmd.Context(), args[0], args[1], makeRoom)
		},
	}
	cmd.Flags().BoolVar(&makeRoom, "make-room", false, "first demote old facts to make room in the boot render for the fact, or refuse when none can be taken")
	return cmd
}

func newMemoryStatsCmd() *cobra.Command {
	var since string
	cmd := &cobra.Command{
		Use:   "stats <rig> [--since 7d]",
		Short: "Count how often a rig's memory was queried, and which subjects",
		Long: "stats reads this host's log of mw memory query (~/.local/state/mw/memory-queries.jsonl) and\n" +
			"prints, for the rig since --since (a number of days such as 7d, the default, or a day), how\n" +
			"many queries there were and how many found nothing, then the subjects of the facts they hit,\n" +
			"the most queried first. A Builder's boot names the ten most queried subjects.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			memory, err := memoryFor(cmd)
			if err != nil {
				return err
			}
			return memory.Stats(cmd.Context(), application.MemoryStats{Rig: args[0], Since: since})
		},
	}
	cmd.Flags().StringVar(&since, "since", "7d", "a number of days (7d), a day (2026-10-09) or a UTC time")
	return cmd
}

func newMemoryMakeRoomCmd() *cobra.Command {
	var bytes int
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "make-room <rig> --bytes N [--dry-run]",
		Short: "Demote the oldest eligible boot gotchas, then decisions, then facts of landed stories, until the render has N bytes free under the budget",
		Long: "make-room chooses by a fixed rule, at no cost in tokens: a current gotcha in the boot render,\n" +
			"then, only when no gotcha is left to take, a current decision with a since over 14 days ago; never\n" +
			"a sentence beginning 'His ' or asserting 'the Governor', \"Governor's\" or 'his words' (printed\n" +
			"'skipped <slug> (the Governor's)'); a phrase that only asks his confirmation ('the Governor to confirm',\n" +
			"\"the Governor's to choose\") or is quoted as an example ('the Governor' in single quotes, \"Governor's\"\n" +
			"in double quotes: a fact about the guard) is not asserted, so that fact is taken; never one whose since is within the last\n" +
			"2 days; the oldest since first (the subject `mw memory stats` shows least queried among equals,\n" +
			"then slug order). Each goes through demote with the first eight words of its own sentence as the\n" +
			"question; one that question would not put in the top 3 of eval is skipped (named 'skipped <slug>')\n" +
			"for the next, but a decision first gets a second question, its subject's words plus those first\n" +
			"eight words. After those, a decision whose subject is one file (not 'general') with a since over 2 days ago\n" +
			"and then, for a rig too young for those rules, a gotcha or decision of any age whose source is a story that is\n" +
			"closed and landed, oldest first, each asked by its slug's words first. No tier takes a fact placed within the\n" +
			"last 2 days: lines placed in one sitting stay in the render, and an add --make-room that cannot make room\n" +
			"from older facts writes the new fact demoted instead (see add). It prints the render before, each demotion and the\n" +
			"render after. When the facts that qualify cannot free N bytes it changes nothing and exits 1.\n" +
			"--bytes 0 gets the render under the budget. --dry-run prints 'would demote <slug>' for each\n" +
			"and the render before and after, and writes nothing.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			memory, err := memoryFor(cmd)
			if err != nil {
				return err
			}
			return memory.MakeRoom(cmd.Context(), application.MemoryMakeRoom{Rig: args[0], Bytes: bytes, DryRun: dryRun})
		},
	}
	cmd.Flags().IntVar(&bytes, "bytes", 0, "how many bytes the boot render should have free under the budget")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "print what would be demoted, and write nothing")
	_ = cmd.MarkFlagRequired("bytes")
	return cmd
}
