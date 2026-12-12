package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/infrastructure/beads"
	"github.com/Jonathan-A-White/millwright/infrastructure/config"
	"github.com/Jonathan-A-White/millwright/infrastructure/hands"
	"github.com/Jonathan-A-White/millwright/infrastructure/hostlock"
)

// newHandsCmd builds `mw hands`: the steps only the Governor's hands could
// take, written down for him to approve and the factory to run (postern's
// docs/protocol.md §17).
func newHandsCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "hands",
		Short: "Write down the steps only the Governor's hands can take, for him to approve in Postern",
		Args:  cobra.NoArgs,
	}
	root.AddCommand(newHandsAddCmd())
	root.AddCommand(newHandsRetireCmd())
	root.AddCommand(newHandsListCmd())
	return root
}

// handsClock stamps a step mw hands add writes down. A test fixes it.
var handsClock = time.Now

// newHandsPush is the sender mw hands add pushes through: the very
// application.PosternSend mw postern send builds, set up when a push is sent
// so that a rig without a postern key still adds its step. A test swaps it.
var newHandsPush = func(gateway *beads.Gateway) application.PosternSender {
	return handsPush{gateway: gateway}
}

type handsPush struct{ gateway *beads.Gateway }

func (p handsPush) Run(ctx context.Context, req application.PosternSendRequest) (string, error) {
	keys, err := posternKeys()
	if err != nil {
		return "", err
	}
	governorKey, err := config.PosternGovernorKey()
	if err != nil {
		return "", err
	}
	floatSats, err := config.PosternFloatSats()
	if err != nil {
		return "", err
	}
	channel, err := config.PosternChannel()
	if err != nil {
		return "", err
	}
	backend, err := posternBackend(keys)
	if err != nil {
		return "", err
	}
	return application.PosternSend{
		Postern:     backend,
		Chain:       newChain(backend, keys, nil),
		Cipher:      posternCipher(keys),
		Keys:        keys,
		Tracker:     p.gateway,
		Notes:       p.gateway,
		GovernorKey: governorKey,
		FloatSats:   int64(floatSats),
		Channel:     channel,
		Now:         posternClock,
	}.Run(ctx, req)
}

// handsViewLockDir and handsViewLockFile are the mail notifier's lock, under
// the home directory: the file its tick flocks for as long as it runs, and so
// the one mw hands add takes, without waiting, around its own view.
const (
	handsViewLockFile = "lock"
)

var handsViewLockDir = filepath.Join(".local", "state", "mw-mail-notify")

// newHandsViewLock is the notifier's lock, nil on a host with no home
// directory. A test swaps it.
var newHandsViewLock = func() application.ViewLock {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return hostlock.NewTry(filepath.Join(home, handsViewLockDir), handsViewLockFile)
}

// handsReaches is the route check for the steps a host with this name would run:
// its [hands_hosts] table, or nil, which judges no host, when the config
// cannot be read.
func handsReaches(host string) func(string) bool {
	hosts, err := config.HandsHosts()
	if err != nil {
		return nil
	}
	return application.HandsReaches(host, hosts)
}

// newHandsView is the publisher mw hands add refreshes the live view through:
// the very view mw postern view writes, set up when it is published so that a
// rig with no postern key still adds its step. A test swaps it.
var newHandsView = func(gateway *beads.Gateway, host string) application.PosternViewPublisher {
	return handsView{gateway: gateway, host: host}
}

type handsView struct {
	gateway *beads.Gateway
	host    string
}

func (v handsView) Run(ctx context.Context) (application.PosternViewDoc, error) {
	verifyDays, err := config.PosternVerifyDays()
	if err != nil {
		return application.PosternViewDoc{}, err
	}
	retired, err := config.RetiredHosts()
	if err != nil {
		return application.PosternViewDoc{}, err
	}
	cloudBook, cloudPlan := posternCloud()
	view, err := sealedPosternView(application.PosternView{
		Tracker:      v.gateway,
		Notes:        v.gateway,
		Signs:        posternSigns(),
		GiveWayStale: giveWayStaleSetting(),
		Cloud:        cloudBook,
		CloudPlan:    cloudPlan,
		Host:         v.host,
		Reaches:      handsReaches(v.host),
		Retired:      retired,
		Rules:        rigRulesIfKnown(),
		Now:          posternViewClock,
		VerifyDays:   verifyDays,
	})
	if err != nil {
		return application.PosternViewDoc{}, err
	}
	return view.Run(ctx)
}

// newHandsAddCmd builds `mw hands add`.
func newHandsAddCmd() *cobra.Command {
	var id, host, as, wayBack, allowWhy string
	var after, allow []string
	var replace, noPush, noView, heldOK bool

	cmd := &cobra.Command{
		Use:   "add <bead> --id <id> --host <host> --as user|root [--way-back '<commands>'] [--replace] [--after <bead>]... [--held-ok] -- '<commands>'",
		Short: "Add a step for the Governor's hands to a bead",
		Long: "add writes down one step only the Governor's hands could take — what a `!` line used to\n" +
			"ask him to type — on <bead>: kept in the bead's hands note (hands.<bead>), commented on\n" +
			"the bead exactly as it will run, and the bead labelled hitl, so Postern shows it under\n" +
			"his hands. Nothing runs until he approves it there with his key; then this factory's\n" +
			"host runs it on --host, as the host's own user or, --as root, through mw-hands-root.\n\n" +
			"The commands are one argument after --, quoted. --way-back says how to undo them. An id\n" +
			"is used once per bead: --replace changes a step already there, which changes its hash\n" +
			"and so voids any approval of the old one.\n\n" +
			"A user step runs as sh -c with PATH=" + hands.UserStepPath + ":$PATH, ~ the home of\n" +
			"the host's user, as the seats' shells have it: so a step that names mw finds it in\n" +
			"~/.local/bin. A user step is stopped at 10 minutes; one that waits on the Governor at a\n" +
			"screen must detach what it opens (nohup <cmd> >/dev/null 2>&1 &) and exit at once.\n" +
			"A user step for this host that names mw when no mw is there is kept with\n" +
			"a warning on stderr. So is a step for a host with no [hands_hosts] entry in this host's\n" +
			"config: the factory cannot run it, and Postern offers no Approve and says why.\n\n" +
			"Once the step is kept, one Postern message is sent to the Governor on the bead's thread,\n" +
			"whose tap opens Needs you. A push that fails is said on stderr and on the bead, and the\n" +
			"step stays: mw hands add still exits 0. --no-push sends none. A --replace sends one only\n" +
			"if the old step had been approved (it says the approval no longer counts).\n\n" +
			"Then the live view is published, the same as mw postern view, so his phone shows the\n" +
			"step, or a replaced step's new hash, at once. It takes the mail notifier's lock\n" +
			"(~/.local/state/mw-mail-notify/lock) without waiting: while the notifier's tick holds it,\n" +
			"the view is skipped with a warning on stderr, and its next tick shows the step. A view\n" +
			"that fails is said on stderr too, and the step stays. --no-view publishes none.\n\n" +
			"A held bead shows the Governor no Run until it is open, so the step is kept but no push\n" +
			"is sent for it (the view is still published). mw hands add then ends on the warning\n" +
			"\"<bead> is held: the Governor sees no Run until it is open\" as its last line and exits\n" +
			"non-zero, unless the bead is open or --held-ok says the hold is meant: then it exits 0\n" +
			"and the warning is still the last line.\n\n" +
			application.PasteRulesHelp(application.PasteSurfaceHands),
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 2 {
				return fmt.Errorf("mw hands add takes the bead and then, after --, the commands as one quoted argument; got %d argument(s)", len(args))
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			verdict, err := application.PasteCheck{
				Surface: application.PasteSurfaceHands, Text: args[1], Also: []string{wayBack},
				Allow: allow, Why: allowWhy, Bead: args[0],
			}.Run()
			if err != nil {
				return err
			}
			gateway, viewHost, err := posternGateway()
			if err != nil {
				return err
			}
			// The reason is written before the step is kept: a held bead ends
			// the add on a warning and a non-zero exit, with the step kept.
			if err := verdict.Record(cmd.Context(), gateway); err != nil {
				return err
			}
			retired, err := config.RetiredHosts()
			if err != nil {
				return err
			}
			_, err = application.HandsAdd{
				Retired: retired,
				Tracker: gateway,
				Notes:   gateway,
				Now:     handsClock,
				Out:     cmd.OutOrStdout(),
				Push:    newHandsPush(gateway),
				NoPush:  noPush,
				Err:     cmd.ErrOrStderr(),

				View:     newHandsView(gateway, viewHost),
				ViewLock: newHandsViewLock(),
				NoView:   noView,

				HeldFails: !heldOK,

				Here:    viewHost,
				Finds:   hands.NewRunner("").Finds,
				Reaches: handsReaches(viewHost),
			}.Run(cmd.Context(), application.HandsAddRequest{
				Bead:    args[0],
				Step:    domain.HandsStep{ID: id, Host: host, As: as, Run: args[1], WayBack: wayBack},
				Replace: replace,
				After:   after,
			})
			return err
		},
	}
	cmd.Flags().StringVar(&id, "id", "", "the step's id, unique on the bead (required)")
	cmd.Flags().StringVar(&host, "host", "", "the host the step runs on (required)")
	cmd.Flags().StringVar(&as, "as", "", "who the step runs as: user or root (required)")
	cmd.Flags().StringVar(&wayBack, "way-back", "", "the commands that undo the step")
	cmd.Flags().BoolVar(&replace, "replace", false, "replace the bead's step of this id, voiding any approval of it")
	cmd.Flags().BoolVar(&noPush, "no-push", false, "do not send the Governor a Postern push about the step")
	cmd.Flags().BoolVar(&noView, "no-view", false, "do not publish the live view once the step is kept")
	cmd.Flags().BoolVar(&heldOK, "held-ok", false, "the bead is held on purpose: the Governor sees no Run until it is open, so exit 0 (the warning is still said last)")
	cmd.Flags().StringArrayVar(&after, "after", nil, "a bead that must finish first; it blocks this bead (repeatable)")
	addPasteAllowFlags(cmd, &allow, &allowWhy)
	for _, name := range []string{"id", "host", "as"} {
		_ = cmd.MarkFlagRequired(name)
	}
	return cmd
}

// newHandsRetireCmd builds `mw hands retire`.
func newHandsRetireCmd() *cobra.Command {
	var id, reason string
	var noView bool
	cmd := &cobra.Command{
		Use:   "retire <bead> --id <id> --reason '<why>'",
		Short: "Retire a step the Governor no longer needs to take (done by hand, or moot)",
		Long: "retire marks the step <id> of <bead> retired: it leaves Needs you, its hash can no longer\n" +
			"be approved or run, mw hands list shows it as retired with the reason, and the bead gets\n" +
			"a comment saying why. The step itself stays kept; mw hands add --replace brings an id back.\n\n" +
			"Then the live view is published, as mw hands add does, so his phone drops the step at\n" +
			"once. --no-view publishes none.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			gateway, viewHost, err := posternGateway()
			if err != nil {
				return err
			}
			return application.HandsRetire{
				Tracker:  gateway,
				Notes:    gateway,
				Out:      cmd.OutOrStdout(),
				View:     newHandsView(gateway, viewHost),
				ViewLock: newHandsViewLock(),
				NoView:   noView,
				Err:      cmd.ErrOrStderr(),
			}.Run(cmd.Context(), application.HandsRetireRequest{Bead: args[0], ID: id, Reason: reason})
		},
	}
	cmd.Flags().StringVar(&id, "id", "", "the step's id on the bead (required)")
	cmd.Flags().StringVar(&reason, "reason", "", "why the step is no longer needed (required)")
	cmd.Flags().BoolVar(&noView, "no-view", false, "do not publish the live view once the step is retired")
	for _, name := range []string{"id", "reason"} {
		_ = cmd.MarkFlagRequired(name)
	}
	return cmd
}

// newHandsListCmd builds `mw hands list`.
func newHandsListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list [bead]",
		Short: "List a bead's steps for the Governor's hands, or every open step",
		Long: "list prints every hands step of <bead>: its id, host and who it runs as, its §17\n" +
			"sha256 (what the Governor's approval binds), whether it has run and how, its commands\n" +
			"and its way back. It reads and writes nothing else.\n\n" +
			"With no bead, list prints every open hands step (not yet run, not superseded, not retired) on every\n" +
			"open bead, one line each: bead, step, host/user, age (d, h or m) and the step's text\n" +
			"cut to one line.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			gateway, _, err := posternGateway()
			if err != nil {
				return err
			}
			bead := ""
			if len(args) == 1 {
				bead = args[0]
			}
			_, err = application.HandsList{Notes: gateway, Tracker: gateway, Out: cmd.OutOrStdout()}.Run(cmd.Context(), bead)
			return err
		},
	}
}
