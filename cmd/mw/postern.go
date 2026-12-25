package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/beads"
	"github.com/Jonathan-A-White/millwright/infrastructure/config"
	"github.com/Jonathan-A-White/millwright/infrastructure/hands"
	"github.com/Jonathan-A-White/millwright/infrastructure/homemove"
	"github.com/Jonathan-A-White/millwright/infrastructure/hostlock"
	"github.com/Jonathan-A-White/millwright/infrastructure/postern"
)

// newPosternCmd builds `mw postern`: the commands about the postern payment
// channel. It has no behaviour of its own; each subcommand is one thing to do
// with it.
func newPosternCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "postern",
		Short: "Work with the postern payment channel",
		Args:  cobra.NoArgs,
	}
	key := &cobra.Command{
		Use:   "key",
		Short: "Work with the postern's testnet key",
		Args:  cobra.NoArgs,
	}
	key.AddCommand(newPosternKeyInitCmd())
	key.AddCommand(newPosternKeyShowCmd())
	root.AddCommand(key)
	root.AddCommand(newPosternInboxCmd())
	root.AddCommand(newPosternSendCmd())
	root.AddCommand(newPosternOwedCmd())
	root.AddCommand(newPosternSnapshotCmd())
	root.AddCommand(newPosternViewCmd())
	root.AddCommand(newPosternBeadCmd())
	root.AddCommand(newPosternClearCmd())
	root.AddCommand(newPosternServeCmd())
	root.AddCommand(newPosternNginxCmd())
	root.AddCommand(newPosternMirrorCmd())
	return root
}

// posternKeys is the postern key file config points at.
func posternKeys() (*postern.KeyFile, error) {
	path, err := config.PosternKeyFile()
	if err != nil {
		return nil, err
	}
	return postern.New(path), nil
}

// newPosternKeyInitCmd builds `mw postern key init`: makes the Mayor's
// postern key, once.
func newPosternKeyInitCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "init",
		Short: "Generate the postern's testnet key, once",
		Long: "init generates a new secp256k1 testnet key and writes it 0600 to the postern key file\n" +
			"(config postern_key_file, default ~/.config/mw/postern.key), outside the vault and its\n" +
			"backups. It refuses to overwrite a key that is already there.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			keys, err := posternKeys()
			if err != nil {
				return err
			}
			_, err = application.PosternKeyInit{
				Keys: keys,
				Out:  cmd.OutOrStdout(),
			}.Run(cmd.Context())
			return err
		},
	}
}

// newPosternKeyShowCmd builds `mw postern key show`: prints the postern
// key's public half. It never prints the private key.
func newPosternKeyShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show",
		Short: "Print the postern key's public key and testnet address",
		Long: "show prints the compressed public key and the testnet address of the postern key\n" +
			"(config postern_key_file, default ~/.config/mw/postern.key). It never prints the private key.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			keys, err := posternKeys()
			if err != nil {
				return err
			}
			_, err = application.PosternKeyShow{
				Keys: keys,
				Out:  cmd.OutOrStdout(),
			}.Run(cmd.Context())
			return err
		},
	}
}

// posternCipher is the cipher mw postern inbox and send use: BRC-78, from
// the postern key. A test swaps it for one whose ciphertext it knows.
var posternCipher = func(keys *postern.KeyFile) application.Cipher { return postern.NewCipher(keys) }

// posternClock stamps a message mw postern send builds. A test fixes it.
var posternClock = time.Now

// posternBackend is the postern backend config postern_backend points at,
// authenticating every call with keys — the Mayor's postern key — signing
// the backend's challenge (postern's docs/api.md Authentication section).
func posternBackend(keys *postern.KeyFile) (*postern.HTTP, error) {
	base, err := config.PosternBackend()
	if err != nil {
		return nil, err
	}
	return postern.NewHTTP(base, keys), nil
}

// posternGateway is the beads gateway mw postern inbox and send read and
// write through: the note store Inbox keeps its cursor and Send marks a
// question open in, the tracker each comments a bead through, and — Inbox
// only — the mailbox a recorded reply mails the Mayor through. host is this
// host's own name, config host, for the mail Inbox signs.
func posternGateway() (gateway *beads.Gateway, host string, err error) {
	dir, err := config.Vault()
	if err != nil {
		return nil, "", err
	}
	host, err = config.Host()
	if err != nil {
		return nil, "", err
	}
	return mwGateway(dir, host), host, nil
}

// posternSigns is where the Postern view reads a host's other signs of life, so
// that a Boost that landed and pushed minutes ago raises no 'has not synced'
// alarm on the Governor's phone (mw-gq6.523): the vault's own log. Without a
// vault or a host it is nil, and the view judges a host by its sync and its
// claims alone.
func posternSigns() application.HostSigns {
	dir, err := config.Vault()
	if err != nil {
		return nil
	}
	host, err := config.Host()
	if err != nil {
		return nil
	}
	return mwVault(dir, host)
}

// posternCloud is the cloud's book and plan the Postern view reads, so that a
// box the factory destroyed is not a host down on the Map (mw-ev7oyy.45). On a
// host with no [cloud] table, or no vault or host, the book is nil and every
// host the view finds stays in.
func posternCloud() (application.CloudBook, application.CloudPlan) {
	dir, err := config.Vault()
	if err != nil {
		return nil, application.CloudPlan{}
	}
	host, err := config.Host()
	if err != nil {
		return nil, application.CloudPlan{}
	}
	return cloudStatus(dir, host)
}

// newPosternInboxCmd builds `mw postern inbox`, reading from the postern
// backend at postern_backend and decrypting with the postern key.
func newPosternInboxCmd() *cobra.Command {
	var unreadCount, apply bool
	var show string

	cmd := &cobra.Command{
		Use:   "inbox",
		Short: "Read the postern's messages addressed to this host's key",
		Long: "inbox reads the postern's message records addressed to this host's key, decrypts\n" +
			"them, and prints them newest first: class, from, txid, channel, when and text. A message's\n" +
			"channel is Factory (\"channel general\"), a bead's (\"channel <bead-id>\": the bead a\n" +
			"decision-needed question or its reply names, or mw postern send --bead-channel) or a named one\n" +
			"(`channel \"<name>\"`, mw postern send --channel). A message that answers another ends its line\n" +
			"with \"re <txid>\". Under each message from the Governor, an \"answer in its thread\" line gives\n" +
			"the mw postern send command that answers inside its thread: --re is the message's own re when\n" +
			"it has one (its post), or else its own txid.\n" +
			"Reading marks them read, by moving a cursor kept in a bd kv note, never an event of its own.\n\n" +
			"A message's sender is the BRC-78 envelope's own key, not the payload's own claim: a\n" +
			"payload — or, once the backend can supply one, a transaction signing key — that disagrees\n" +
			"with the envelope is printed with what it falsely claimed, and never read as a reply. A\n" +
			"verified sender equal to postern_governor_key prints as \"the Governor\".\n\n" +
			"A reply whose plaintext names a bead this host's tracker knows is not printed: its\n" +
			"answer is appended to the bead verbatim, with the txid and the sender's public key, the\n" +
			"question's note is cleared, and the Mayor is mailed so the notifier wakes the seat. A\n" +
			"reply naming a bead the tracker does not know is printed as text, and nothing is written.\n\n" +
			"A Release tap — an answer, trimmed and case-folded, of \"release\" (a card's \"A: \" letter\n" +
			"prefix is dropped first) — releases the epic's\n" +
			"held stories itself, exactly as mw release would, but only when the reply's verified\n" +
			"sender is postern_governor_key and the question it answers offered Release among its\n" +
			"options. Any other signer, a question that never offered Release, a bead that is not an\n" +
			"epic, or one with nothing held, releases nothing; the Mayor is always mailed why.\n\n" +
			"A message carrying an attachment is downloaded, its sha256 checked against the hash it\n" +
			"was announced under, decrypted with the postern key, and written 0600 under the postern\n" +
			"inbox's own state directory, named by the message's txid; its path is printed under the\n" +
			"message, and a bead comment naming it ends with \" [image: <path>]\".\n\n" +
			"--unread-count prints only how many are unread, without reading them, so a notifier can\n" +
			"poll it without consuming anything. A message a pass already applied is one \"already applied\n" +
			"earlier\" line in a read, not a message, and is not counted, an applied comment included: its\n" +
			"words are already a comment on its bead. A read in which every message is already applied\n" +
			"says \"nothing new\" first. mw talk wait leaves such a message out of its unread number too.\n\n" +
			"A talk record (class talk, postern's docs/protocol.md section 20) is neither read nor counted\n" +
			"here: mw talk wait hears it, so that one turn never wakes the Mayor twice.\n\n" +
			"--apply is the zero-token pass the postern backend's on-message hook runs: every message\n" +
			"since the cursor that the Governor verifiably sent and this host knows how to apply is\n" +
			"applied at once, as the Governor — a reply, a comment in a bead's thread, or an action\n" +
			"(postern's docs/protocol.md section 13: release, hold, priority, verified, keep, close) — each at most\n" +
			"once per txid, commented on its bead and mailed to the Mayor. It moves no cursor and\n" +
			"prints no message's text, only one line per message applied. A plain read then shows an\n" +
			"applied message as that one line, marked \"already applied earlier: \", once; the Governor's\n" +
			"comment in a bead's thread is followed by his whole text. An action this host\n" +
			"does not know, or whose record's signer the backend did not vouch for, is left for the\n" +
			"Mayor to read as text.\n\n" +
			"A voice note from the Governor (an audio attachment, section 14) is heard on this host\n" +
			"when postern_transcribe_cmd is set: the command, split on whitespace, runs with the\n" +
			"decrypted audio's path appended, for at most 5 minutes, and what it prints is the\n" +
			"transcript. It is written on the bead (GOVERNOR (voice) via postern, txid <id>:\n" +
			"<transcript>), sent back to the Governor in the same thread as a transcript of the note,\n" +
			"and mailed to the Mayor — once per txid, in the --apply pass or the Mayor's read,\n" +
			"whichever sees it first. contrib/postern-transcribe is the command this rig ships.\n\n" +
			"A run action (section 17) runs a hands step the Governor approved (mw hands add), once\n" +
			"the step still hashes to what he approved, his signature verifies against\n" +
			"postern_governor_key, the bead waits on no open bead, the approval is under 5 minutes old,\n" +
			"was not signed before the step was added and has not run before: here\n" +
			"or over the step host's [hands_hosts] ssh prefix, as this host's user (sh -c) or as root\n" +
			"through sudo -n hands_root_helper. How it ran, or why not, is commented on the bead, sent\n" +
			"back to him in the bead's thread and mailed to the Mayor.\n\n" +
			"When systemd started this mw (the backend's hook) and systemd-run is on PATH, --apply runs\n" +
			"itself again in a transient unit of its own, outside the service's cgroup, so a step that\n" +
			"restarts the backend cannot kill the pass before it records and mails how the step ran.\n" +
			"The copy left in the service relays the pass's output and exit status.\n\n" +
			"A move-home (section 18, the Governor's tap: {\"host\": \"<host>\"}) is run by --apply only\n" +
			"when the record's signer, the key the backend vouches for, is postern_governor_key and it\n" +
			"is under 30 minutes old; anything else is refused and nothing runs. Naming this host, it\n" +
			"runs mw home move <host> --planned when the old home answers ssh ([hands_hosts]), else\n" +
			"--old-home-dead, writes the start and the result on home_move_bead and mails the Mayor.\n" +
			"Naming the other host, it does nothing here. On a host the vault's home file says is not\n" +
			"home, --apply applies nothing but a move-home, so a boost's hook never records twice.\n\n" +
			"While the Governor's Ideas only is on (mw ideas-only), --apply applies nothing of his, a tap\n" +
			"included: it appends each verified record of his to ~/.local/state/mw/postern/ideas-only/\n" +
			"held.jsonl, marks it under the note postern.held.<txid>, and answers it in its thread from the\n" +
			"Mayor's key with 'Recorded for after 21:00 UTC', at zero tokens. A plain read then shows 'held\n" +
			"for after 21:00 UTC: <txid>' in its place, never its text, and --unread-count leaves it out.\n\n" +
			"Every message a read or --apply sees is kept whole, so that none of his words is lost to the\n" +
			"cursor or to the 80 characters Ideas only holds: <txid>.message.json (class, from, channel, when\n" +
			"and the full text), 0600, beside the attachments in ~/.local/state/mw/postern/inbox/, written\n" +
			"once and never overwritten; a voice note's transcript is kept the same way as\n" +
			"<txid>.transcript.txt. --show <txid> prints one kept message again, whole, from that file: it\n" +
			"reads no backend, moves no cursor, sends nothing and writes nothing, and for a txid with\n" +
			"nothing kept it says so and exits non-zero.\n\n" +
			"A message he sent in parts (one over 7,200 bytes goes as several records) is one message here:\n" +
			"the parts' texts in order under part 1's txid, any part's txid for --show. While a part is\n" +
			"missing it ends 'Missing part N of M.' and is neither marked read nor applied until the rest\n" +
			"comes or 10 minutes have passed.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if cmd.Flags().Changed("show") {
				dir, err := config.PosternInboxDir()
				if err != nil {
					return err
				}
				governorKey, err := config.PosternGovernorKey()
				if err != nil {
					return err
				}
				return application.PosternInboxShow{Dir: dir, GovernorKey: governorKey, Out: cmd.OutOrStdout()}.Run(cmd.Context(), show)
			}
			if apply {
				markHandedOff()
				if self, err := os.Executable(); err == nil {
					if handled, err := handOff(self, cmd.OutOrStdout(), cmd.ErrOrStderr()); handled {
						return err
					}
				}
			}
			if unreadCount {
				// contrib/mail-notify counts every minute: the cursor and the held
				// notes are read over one connection, not a bd each (mw-gq6.613).
				if dir, err := config.Vault(); err == nil {
					defer keepBeadsConnection(dir, cmd.ErrOrStderr())()
				}
			}
			inbox, wired, err := newPosternInbox(cmd.OutOrStdout())
			if err != nil {
				return err
			}
			if unreadCount {
				_, err = inbox.UnreadCount(cmd.Context())
				return err
			}
			if err := answerTheGovernor(&inbox, wired.backend, wired.keys, wired.governorKey); err != nil {
				return err
			}
			if apply {
				if err := moveHomeOnTheGovernorsTap(&inbox, wired.host, wired.attachmentDir); err != nil {
					return err
				}
				_, err = inbox.Apply(cmd.Context())
				return err
			}
			_, err = inbox.Run(cmd.Context())
			return err
		},
	}
	cmd.Flags().BoolVar(&unreadCount, "unread-count", false, "print only how many messages are unread")
	cmd.Flags().BoolVar(&apply, "apply", false, "apply the Governor's replies, bead comments and actions at once, moving no cursor")
	cmd.Flags().StringVar(&show, "show", "", "print the kept message with this txid again, whole, moving and writing nothing")
	cmd.MarkFlagsMutuallyExclusive("unread-count", "apply", "show")
	return cmd
}

// posternWiring is what newPosternInbox read on the way, for the steps that give
// the inbox more.
type posternWiring struct {
	keys          *postern.KeyFile
	backend       *postern.HTTP
	host          string
	governorKey   string
	attachmentDir string
}

// newPosternInbox is the inbox every pass wires the same way: the Mayor's key,
// the backend, the beads gateway for the notes, the tracker and the mailbox, the
// Governor's Ideas only, and the card sender that gives his ideas back. Out gets
// what a pass prints.
func newPosternInbox(out io.Writer) (application.PosternInbox, posternWiring, error) {
	keys, err := posternKeys()
	if err != nil {
		return application.PosternInbox{}, posternWiring{}, err
	}
	gateway, host, err := posternGateway()
	if err != nil {
		return application.PosternInbox{}, posternWiring{}, err
	}
	backend, err := posternBackend(keys)
	if err != nil {
		return application.PosternInbox{}, posternWiring{}, err
	}
	governorKey, err := config.PosternGovernorKey()
	if err != nil {
		return application.PosternInbox{}, posternWiring{}, err
	}
	attachmentDir, err := config.PosternInboxDir()
	if err != nil {
		return application.PosternInbox{}, posternWiring{}, err
	}
	threads, err := posternThreads()
	if err != nil {
		return application.PosternInbox{}, posternWiring{}, err
	}
	ideas, err := ideasOnlyMode(true)
	if err != nil {
		return application.PosternInbox{}, posternWiring{}, err
	}
	// A host that cannot send a card gives no ideas back, and reads as before.
	var cardSender *application.Cards
	if cards, err := posternCards(nil); err == nil {
		cardSender = &cards
	}
	// A swap of a backend the Governor taps is checked live as the home's own is
	// (mw-t5shinh.36); a host with no [backend.<rig>] table checks nothing.
	var swaps application.TappedSwaps
	// A demo he closes runs the paced lists, as a landing does (mw-gq6.2186).
	var paced application.PacedReleaser
	if vaultDir, err := config.Vault(); err == nil {
		swaps = hostBackend(gateway, mwVault(vaultDir, host), host, nil, nil)
		paced = pacedAfterLanding(vaultDir, gateway)
	}
	return application.PosternInbox{
		Swaps:         swaps,
		Paced:         paced,
		Ideas:         &ideas,
		Cards:         cardSender,
		Threads:       threads,
		Postern:       backend,
		Prompts:       backend,
		Cipher:        posternCipher(keys),
		Keys:          keys,
		Memory:        gateway,
		Tracker:       gateway,
		Graph:         gateway,
		Rules:         rigRulesIfKnown(),
		Mailbox:       gateway,
		Contacts:      contactBook(),
		Events:        homeEventLog(),
		View:          newHandsView(gateway, host),
		ViewLock:      newHandsViewLock(),
		Host:          host,
		PushWait:      closePushWait(),
		GovernorKey:   governorKey,
		AttachmentDir: attachmentDir,
		Lock:          posternInboxLock(attachmentDir),
		Out:           out,
	}, posternWiring{keys: keys, backend: backend, host: host, governorKey: governorKey, attachmentDir: attachmentDir}, nil
}

// answerTheGovernor gives inbox what it needs to act on the Governor's word
// and answer him: a sender, on postern_channel, for a voice note's
// transcript and a hands step's outcome; a transcriber, when
// postern_transcribe_cmd names one; and the runner, verifier and
// [hands_hosts] a hands step he approved is run by (postern's
// docs/protocol.md §17).
func answerTheGovernor(inbox *application.PosternInbox, backend *postern.HTTP, keys *postern.KeyFile, governorKey string) error {
	channel, err := config.PosternChannel()
	if err != nil {
		return err
	}
	floatSats, err := config.PosternFloatSats()
	if err != nil {
		return err
	}
	inbox.Sender = &application.PosternSend{
		Threads:     inbox.Threads,
		Receipts:    inbox.Memory,
		Postern:     backend,
		Chain:       newChain(backend, keys, nil),
		Cipher:      inbox.Cipher,
		Keys:        keys,
		GovernorKey: governorKey,
		FloatSats:   int64(floatSats),
		Channel:     channel,
		Now:         posternClock,
	}
	command, err := config.PosternTranscribeCmd()
	if err != nil {
		return err
	}
	if command != "" {
		inbox.Transcriber = postern.NewCommandTranscriber(command)
	}
	helper, err := config.HandsRootHelper()
	if err != nil {
		return err
	}
	handsHosts, err := config.HandsHosts()
	if err != nil {
		return err
	}
	inbox.HandsRunner = hands.NewRunner(helper)
	inbox.HandsVerifier = hands.Verifier{}
	inbox.HandsHosts = handsHosts
	inbox.Now = posternClock
	return nil
}

// moveHomeOnTheGovernorsTap gives an --apply pass what a move-home needs
// (postern's docs/protocol.md §18): the vault's home file, which also keeps a
// boost's pass from applying anything else; ssh to the old home and this mw
// to run mw home move with, marking each move started beside the inbox's
// attachments; and home_move_bead to write the move on.
func moveHomeOnTheGovernorsTap(inbox *application.PosternInbox, host, attachmentDir string) error {
	dir, err := config.Vault()
	if err != nil {
		return err
	}
	bead, err := config.HomeMoveBead()
	if err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("there is no home directory for mw home move to set the old database aside in: %w", err)
	}
	retired, err := config.RetiredHosts()
	if err != nil {
		return err
	}
	inbox.Retired = retired
	inbox.Home = mwVault(dir, host)
	inbox.HomeMover = homemove.Command{Host: homemove.Host{Vault: dir, Home: home}, Spent: filepath.Dir(attachmentDir)}
	inbox.HomeMoveBead = bead
	return nil
}

// posternTapEvery is how often the follower reads the backend for the Governor's
// taps, and posternTapLockWait how long its pass waits for the inbox lock, which
// a hands step may hold for minutes: it tries again on the next pass.
const (
	posternTapEvery    = 5 * time.Second
	posternTapLockWait = 10 * time.Second
)

// posternTaps is the follower's applier of his one-tap actions: the inbox an
// --apply pass wires, with a lock that does not hold the follower up.
func posternTaps(out io.Writer) (*application.PosternTaps, error) {
	inbox, wired, err := newPosternInbox(out)
	if err != nil {
		return nil, err
	}
	if err := answerTheGovernor(&inbox, wired.backend, wired.keys, wired.governorKey); err != nil {
		return nil, err
	}
	if err := moveHomeOnTheGovernorsTap(&inbox, wired.host, wired.attachmentDir); err != nil {
		return nil, err
	}
	inbox.Lock = hostlock.New(filepath.Dir(wired.attachmentDir), hostlock.WithWait(posternTapLockWait))
	inbox.Pictures = verifyHook(out, "")
	return &application.PosternTaps{Inbox: inbox, Every: posternTapEvery}, nil
}

// verifyHook is the real-time mw verify match: a run for the txids of the
// pictures a pass saved, begun apart from the pass. The follower's pass (who "")
// never waits on it; the --apply pass waits for it before it exits. [verify]
// realtime = false, or a [verify] table that cannot be read, gives none (the
// second said on out). It returns the interface only when there is a hook: a nil
// *VerifyHook in it would not be nil.
func verifyHook(out io.Writer, who string) application.PicturesHook {
	settings, err := config.Verify()
	if err != nil {
		if who == "" {
			who = "mw events follow"
		}
		fmt.Fprintf(out, "%s: no real-time verify match: %v\n", who, err)
		return nil
	}
	if !settings.Realtime {
		return nil
	}
	return &application.VerifyHook{
		Err: out,
		Who: who,
		Match: func(ctx context.Context, txids []string) (application.VerifyResult, error) {
			match, _, err := newVerifyMatch(io.Discard)
			if err != nil {
				return application.VerifyResult{}, err
			}
			return match.Run(ctx, application.VerifyOptions{Txids: txids})
		},
	}
}

// posternThreads is the file mw remembers the channel of each post in, for
// mw postern send --re.
func posternThreads() (*postern.ThreadFile, error) {
	path, err := config.PosternThreadsFile()
	if err != nil {
		return nil, err
	}
	return postern.NewThreadFile(path), nil
}

// posternInboxLockWait is how long a pass waits for another to finish: longer
// than the ten minutes a hands step may run, and the five a voice note's
// transcription may take.
const posternInboxLockWait = 12 * time.Minute

// posternInboxLock is the lock every postern inbox read and apply pass takes
// on this host, kept beside the attachments it writes, so that two passes
// never apply one message together.
func posternInboxLock(attachmentDir string) *hostlock.Lock {
	return hostlock.New(filepath.Dir(attachmentDir), hostlock.WithWait(posternInboxLockWait))
}

// newPosternSendCmd builds `mw postern send`, encrypting from the postern key
// to postern_governor_key and sending through the postern backend at
// postern_backend, by postern_channel.
func newPosternSendCmd() *cobra.Command {
	var class, bead, recommend, thread, topic, beadChannel, channelName, re string
	var chain, newPost, inFactory, long, receipt bool
	var options, attach []string
	var file, whyNow string
	var allow []string
	var allowWhy string

	cmd := &cobra.Command{
		Use:   "send [<text> | --file <path>]",
		Short: "Send a message to the Governor over the postern",
		Long: "send builds a message record, classed --class (default message), and sends it by\n" +
			"postern_channel, printing the txid. The direct channel (the default) hands the record\n" +
			"straight to the postern backend (postern's docs/protocol.md section 9), whose txid is\n" +
			"direct:<sha256>; the chain channel signs a transaction spending the postern key's own\n" +
			"testnet balance to carry it, and broadcasts it. A direct message also carries a short\n" +
			"clear summary naming the bead's title (Answer, Check) or the channel (In <name>, In Factory),\n" +
			"never the text; the chain record carries none.\n\n" +
			"It refuses when postern_governor_key is not set, when --class is not one of message,\n" +
			"decision-needed, landing or alarm, or — on the chain channel only — when the key's\n" +
			"balance would exceed postern_float_sats, naming the excess.\n\n" +
			"--bead, --recommend and --option (repeatable) ask a decision-needed question about a\n" +
			"bead: <text> becomes the question, and postern's docs/protocol.md section 6 question is\n" +
			"sent in its place. Once broadcast, the bead is commented QUESTION with the txid and\n" +
			"marked open, so mw postern inbox knows a reply to it answers this bead. An --option may end\n" +
			"'|<bead>:<state>[,<bead>:<state>...]' (open, landed, verified, closed or held): the card shows the\n" +
			"text alone, and once mw postern inbox --apply applies one of his acts and one option's\n" +
			"expectations all hold, the card is answered with it, by his acts. All three are refused\n" +
			"with any --class but decision-needed.\n\n" +
			"A channel is where the Governor and the Mayor talk: Factory (General, the default), a\n" +
			"bead's, or a named one; a thread is the replies under one post in a channel.\n" +
			"--bead-channel <bead-id> posts in that bead's channel and --channel <name> in a named one,\n" +
			"wrapping <text> in postern's docs/protocol.md section 6 envelope, so mw postern inbox\n" +
			"prints it under that channel rather than Factory. They are mutually exclusive, and refused\n" +
			"alongside --bead: a decision-needed question's own bead is already its channel. Once sent,\n" +
			"a message in a bead's channel is commented on that bead too: MAYOR via postern, txid <id>:\n" +
			"<text>.\n\n" +
			"--re <txid> answers inside a post's thread: <text> goes with its re set to the post's txid,\n" +
			"as mw postern inbox prints it (direct:<sha256>) or bare, so the app shows it in that\n" +
			"post's thread. Give the post's own txid, or the re of a message already in its thread\n" +
			"(mw postern inbox and mw talk wait print it). With no channel flag the reply goes to the ROOT's\n" +
			"channel, as mw postern send, mw postern inbox or mw talk wait saw it or a reply to it — never\n" +
			"silently to Factory; a root mw has not seen is REFUSED and nothing is sent (it may be a talk\n" +
			"turn's txid: answer that with mw talk say --talk <id> --turn <n>); give --bead-channel <id> or\n" +
			"--channel <name> for a root in another channel, or --factory for a root in Factory, which has\n" +
			"no channel flag of its own. A channel flag given with --re must be the root's own channel, else it\n" +
			"is refused, naming the root's: a reply under another channel's flag shows flat. It is refused\n" +
			"with --bead, which asks a question of its own.\n\n" +
			"A send with no --re and no channel flag is refused while the Governor's newest Factory post\n" +
			"has no answer of ours after it, naming his txid and the --re line to use; --new posts\n" +
			"top-level anyway. A card (--class decision-needed) and a send into a channel are not stopped.\n" +
			"--channel general is a named channel, not Factory, and says so.\n\n" +
			"--receipt marks the post as a receipt for the post --re names (\"Got it, reading...\"): mw keeps it\n" +
			"until a later post of ours with --re into the same thread (that post, or its root) is not a\n" +
			"receipt. A post under 25 words that begins \"Got it\" counts as a receipt with no flag. mw postern\n" +
			"owed lists what is still owed, and mw status DAMPERS counts it.\n\n" +
			"--chain also broadcasts the message on chain, beside the direct delivery, for a phone that\n" +
			"cannot reach the backend: the record has no summary, and the postern_float_sats cap applies.\n" +
			"It is added without the flag when the post --re names came by chain (a bare txid, not\n" +
			"direct:<sha256>), or the Governor's newest record, as mw talk wait last heard it, did; a\n" +
			"chain that will not take such a copy is only said. Several files are refused with --chain.\n\n" +
			"--attach <file> (repeatable) encrypts the file to the Governor, uploads it to the\n" +
			"backend's blob store and announces it in the message (sections 8 and 14): any file, at\n" +
			"most 8 MiB, sent under its base name and typed by its extension (.png .jpg .webp .ogg\n" +
			".m4a .mp3 .pdf .txt .md .log ...), else application/octet-stream. Several files are\n" +
			"several messages, <text> the caption on the last.\n" +
			"Refused with --bead. <text> may be left out when a file is attached.\n\n" +
			"--file <path> reads the text from a file instead of the command line, byte for byte,\n" +
			"less the newlines that end it: the shell never sees it, so a dollar sign, a backtick or a\n" +
			"quote in a long or odd post arrives as written, where \"$0.92 spent\" in double quotes\n" +
			"reaches him as \".92 spent\". Write the post to a file with a quoted heredoc\n" +
			"(cat > post.txt <<'EOF') and send that. It is refused with a text argument, with a\n" +
			"file that cannot be read and with one that holds nothing.\n\n" +
			"The text is counted in words, split on white space, a card's question alone (--class\n" +
			"decision-needed), not its options, and not the words inside a fenced code block (```). Over\n" +
			"80 words (a card's question over 60) it prints one warning line to stderr and sends;\n" +
			"over 120 (a card's question too) it refuses and sends nothing: trim, put the detail on\n" +
			"the bead, or give --long, which sends past both limits (--long is the alias of --allow words, and\n" +
			"needs no bead).\n\n" +
			application.PasteRulesHelp(application.PasteSurfaceSend) + "\n" +
			"His review queue (open cards, open demos and unrun hands steps, as mw status DAMPERS counts it)\n" +
			"has a limit, [dampers] review_queue (default 8). A card (--class decision-needed with --bead) asked\n" +
			"while the queue is over it is not sent: the question, every --option and the --recommend are\n" +
			"written on the bead as a comment opening 'QUESTION for Monday:', one line says the bead, the\n" +
			"queue and the limit, and the command succeeds. Monday's mw digest send lists every such question\n" +
			"nobody has answered. --why-now \"<reason>\" sends the card anyway and writes a comment on the bead\n" +
			"opening 'SENT OVER THE LIMIT:' that quotes the reason; an empty reason is refused, and so is\n" +
			"--why-now on anything but a card with --bead. At or under the limit the send is unchanged.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			text := ""
			if len(args) == 1 {
				text = args[0]
			}
			if file != "" {
				if len(args) == 1 {
					return fmt.Errorf("mw postern send: give the text as an argument or with --file, not both: they are two texts")
				}
				body, err := os.ReadFile(file)
				if err != nil {
					return fmt.Errorf("mw postern send: reading the text of --file: %w", err)
				}
				text = strings.TrimRight(string(body), "\r\n")
				if text == "" {
					return fmt.Errorf("mw postern send: --file %s holds nothing to send", file)
				}
			} else if len(args) == 0 && len(attach) == 0 {
				return fmt.Errorf("mw postern send: what should it say? give the text, --file <path>, or --attach a file")
			}
			if cmd.Flags().Changed("why-now") {
				if strings.TrimSpace(whyNow) == "" {
					return fmt.Errorf("mw postern send: --why-now needs a reason: say why this card cannot wait for Monday")
				}
				if class != "decision-needed" || strings.TrimSpace(bead) == "" {
					return fmt.Errorf("mw postern send: --why-now is only accepted with --class decision-needed and --bead: it sends a card over his review-queue limit")
				}
			}
			if thread != "" && beadChannel != "" {
				return fmt.Errorf("mw postern send: --thread is the old name of --bead-channel: give only --bead-channel")
			}
			if topic != "" && channelName != "" {
				return fmt.Errorf("mw postern send: --topic is the old name of --channel: give only --channel")
			}
			request := application.PosternSendRequest{
				Class: class, Text: text, Bead: bead, Recommend: recommend, Options: options,
				Thread: thread + beadChannel, Topic: topic + channelName, Re: re, Attachments: attach, Chain: chain, New: newPost, InFactory: inFactory, Receipt: receipt,
			}
			if err := request.ValidateReplyFlags(); err != nil {
				return err
			}
			allowBead := strings.TrimSpace(request.Bead)
			if allowBead == "" {
				allowBead = strings.TrimSpace(request.Thread)
			}
			pasteVerdict, err := application.PasteCheck{
				Surface: application.PasteSurfaceSend, Text: text, Class: class, Long: long,
				Also:  append(append([]string{}, options...), recommend),
				Allow: allow, Why: allowWhy, Bead: allowBead,
			}.Run()
			if err != nil {
				return err
			}
			for _, warning := range pasteVerdict.Warnings {
				fmt.Fprintln(cmd.ErrOrStderr(), warning)
			}
			keys, err := posternKeys()
			if err != nil {
				return err
			}
			governorKey, err := config.PosternGovernorKey()
			if err != nil {
				return err
			}
			floatSats, err := config.PosternFloatSats()
			if err != nil {
				return err
			}
			channel, err := config.PosternChannel()
			if err != nil {
				return err
			}
			backend, err := posternBackend(keys)
			if err != nil {
				return err
			}
			gateway, _, err := posternGateway()
			if err != nil {
				return err
			}
			threads, err := posternThreads()
			if err != nil {
				return err
			}
			send := application.PosternSend{
				Threads:     threads,
				Postern:     backend,
				Chain:       newChain(backend, keys, cmd.OutOrStdout()),
				Cipher:      posternCipher(keys),
				Keys:        keys,
				Tracker:     gateway,
				Notes:       gateway,
				GovernorKey: governorKey,
				FloatSats:   int64(floatSats),
				Channel:     channel,
				Now:         posternClock,
				Out:         cmd.OutOrStdout(),
			}
			if err := send.CheckAddressing(cmd.Context(), request); err != nil {
				return err
			}
			hold := application.ReviewHold{Queue: reviewQueueReader(gateway), Tracker: gateway, Out: cmd.OutOrStdout(), Err: cmd.ErrOrStderr()}
			verdict := hold.Judge(cmd.Context(), request)
			if verdict.Over && strings.TrimSpace(whyNow) == "" {
				return hold.Hold(cmd.Context(), request, verdict)
			}
			txid, err := send.Run(cmd.Context(), request)
			if err != nil {
				return err
			}
			if err := pasteVerdict.Record(cmd.Context(), gateway); err != nil {
				return err
			}
			if verdict.Over {
				return hold.Overrode(cmd.Context(), request, verdict, whyNow, txid)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&whyNow, "why-now", "", "send a card over his review-queue limit anyway, for this reason (written on the bead as SENT OVER THE LIMIT:)")
	cmd.Flags().StringArrayVar(&attach, "attach", nil, "a file to send with the message, encrypted to the Governor (repeatable)")
	cmd.Flags().StringVar(&file, "file", "", "read the text of the message from this file, byte for byte, so the shell cannot eat a $ or a backtick (refused with a text argument)")
	cmd.Flags().StringVar(&class, "class", "", "the message's class: message, decision-needed, landing or alarm (default message)")
	cmd.Flags().StringVar(&bead, "bead", "", "the bead a decision-needed question is about")
	cmd.Flags().StringVar(&recommend, "recommend", "", "the option a decision-needed question recommends")
	cmd.Flags().StringArrayVar(&options, "option", nil, "an option a decision-needed question offers (repeatable)")
	cmd.Flags().StringVar(&beadChannel, "bead-channel", "", "the bead whose channel this message goes to (refused with --channel or a decision-needed question)")
	cmd.Flags().StringVar(&channelName, "channel", "", "the named channel this message goes to (refused with --bead-channel or a decision-needed question)")
	cmd.Flags().StringVar(&thread, "thread", "", "the old name of --bead-channel")
	cmd.Flags().StringVar(&topic, "topic", "", "the old name of --channel")
	for flag, use := range map[string]string{"thread": "use --bead-channel", "topic": "use --channel"} {
		_ = cmd.Flags().MarkDeprecated(flag, use)
	}
	cmd.Flags().BoolVar(&receipt, "receipt", false, "with --re: this post only receipts the post it answers; mw keeps it, and mw postern owed lists the post, until a post of ours that is not a receipt answers in that thread")
	cmd.Flags().BoolVar(&inFactory, "factory", false, "with --re: the post it answers is in Factory, which has no channel flag; needed only for a post mw has not seen")
	cmd.Flags().BoolVar(&newPost, "new", false, "post top-level in Factory on purpose, though the Governor's newest Factory post has no answer yet")
	cmd.Flags().BoolVar(&long, "long", false, "send past the word limits (80 warns and 120 refuses; a card's question 60 and 120): the alias of --allow words, needing no bead")
	addPasteAllowFlags(cmd, &allow, &allowWhy)
	cmd.Flags().BoolVar(&chain, "chain", false, "also broadcast the message on chain, for a phone that cannot reach the backend")
	cmd.Flags().StringVar(&re, "re", "", "the txid of the post whose thread this message answers in, printed form or bare; with no channel flag the reply goes to its channel (refused with --bead)")
	return cmd
}

// addPasteAllowFlags gives a command --allow and --allow-why, the override of
// the paste rules (application.PasteRules).
func addPasteAllowFlags(cmd *cobra.Command, allow *[]string, why *string) {
	cmd.Flags().StringArrayVar(allow, "allow", nil, "send past this paste rule ("+strings.Join(application.PasteRuleNames(), ", ")+"; repeatable): needs --allow-why and a bead to write the reason on")
	cmd.Flags().StringVar(why, "allow-why", "", "why --allow is right here; written on the bead as 'ALLOWED <rule>: <reason>' (empty is refused)")
}

// reviewQueueReader is where mw postern send counts his review queue from. A
// test swaps it.
var reviewQueueReader = func(gateway *beads.Gateway) application.ReviewQueueReader {
	return reviewQueueOf{gateway: gateway}
}

// reviewQueueOf counts the queue through the [dampers] table's survey, read
// only when a card is about to be sent.
type reviewQueueOf struct{ gateway *beads.Gateway }

func (r reviewQueueOf) ReviewQueue(ctx context.Context) (int, int, error) {
	dir, err := config.Vault()
	if err != nil {
		return 0, 0, err
	}
	host, err := config.Host()
	if err != nil {
		return 0, 0, err
	}
	survey, err := damperSurvey(r.gateway, dir, host)
	if err != nil {
		return 0, 0, err
	}
	return survey.ReviewQueue(ctx)
}

// CloudMakeLines are the cloud make alarms the survey's book holds, said beside
// the queue when a card is about to be sent (mw-gq6.1128). A book that cannot be
// opened says none.
func (r reviewQueueOf) CloudMakeLines(ctx context.Context, now time.Time) []string {
	dir, err := config.Vault()
	if err != nil {
		return nil
	}
	host, err := config.Host()
	if err != nil {
		return nil
	}
	survey, err := damperSurvey(r.gateway, dir, host)
	if err != nil {
		return nil
	}
	return survey.CloudMakeLines(ctx, now)
}

// posternSnapshotClock stamps the written_at a snapshot is built with. A test
// fixes it.
var posternSnapshotClock = time.Now

// newPosternSnapshotCmd builds `mw postern snapshot`: the brief of every live
// epic, encrypted to the Governor's key and written where nginx serves it.
func newPosternSnapshotCmd() *cobra.Command {
	var jsonOut bool

	cmd := &cobra.Command{
		Use:   "snapshot",
		Short: "Write the encrypted snapshot of every live epic for the Governor's app",
		Long: "snapshot builds postern's docs/protocol.md section 7 JSON of every epic open or in\n" +
			"progress: each epic's children still waiting on a decision-needed question\n" +
			"(needs_you), closed in the last 24 hours and not yet marked VERIFIED on a comment\n" +
			"(landed), in progress then open and unblocked by priority (working), and how many\n" +
			"are closed in all (closed_count). A needs_you, working or landed entry carries the\n" +
			"bead's description and newest three comments too, each cut to 4000 runes. It\n" +
			"encrypts that JSON to postern_governor_key and writes it atomically to\n" +
			"postern_snapshot_path (default ~/.local/state/mw/snapshot.bin).\n\n" +
			"--json prints the plaintext instead of writing anything, for inspection.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			// Its reads of the beads are one connection's, not a bd each
			// (mw-gq6.613).
			dir, err := config.Vault()
			if err != nil {
				return err
			}
			defer keepBeadsConnection(dir, cmd.ErrOrStderr())()
			gateway, _, err := posternGateway()
			if err != nil {
				return err
			}
			snapshot := application.PosternSnapshot{
				Tracker: gateway,
				Notes:   gateway,
				Now:     posternSnapshotClock,
				Err:     cmd.ErrOrStderr(),
			}
			if jsonOut {
				doc, err := snapshot.Build(cmd.Context())
				if err != nil {
					return err
				}
				encoded, err := json.Marshal(doc)
				if err != nil {
					return err
				}
				fmt.Fprintln(cmd.OutOrStdout(), string(encoded))
				return nil
			}

			keys, err := posternKeys()
			if err != nil {
				return err
			}
			governorKey, err := config.PosternGovernorKey()
			if err != nil {
				return err
			}
			// Checked here, before Build ever runs: a key file that is not
			// there yet would otherwise surface only once Cipher.Encrypt
			// reads it, after a full — and possibly slow — read of every
			// live epic (mw-tfne4.8).
			if exists, err := keys.Exists(); err != nil {
				return err
			} else if !exists {
				return fmt.Errorf("no postern key at %s: run mw postern key init first", keys.Path())
			}
			path, err := config.PosternSnapshotPath()
			if err != nil {
				return err
			}
			snapshot.Cipher = posternCipher(keys)
			snapshot.File = postern.NewSnapshotFile(path)
			snapshot.GovernorKey = governorKey
			snapshot.Out = cmd.OutOrStdout()
			_, err = snapshot.Run(cmd.Context())
			return err
		},
	}
	cmd.Flags().BoolVar(&jsonOut, "json", false, "print the plaintext snapshot JSON instead of writing the encrypted file")
	return cmd
}

// newPosternServeCmd builds `mw postern serve`: the hand step of setting
// this host's postern config lines and making the snapshot's directory, and
// — given the postern backend's environment file — the backend's own
// POSTERN_ lines, idempotent and printing the way back. Every value it
// writes defaults to what this host's config already says, so a flag is only
// needed to change one.
func newPosternServeCmd() *cobra.Command {
	var backend, snapshotPath, governorKey, backupDir string
	var envFile, addr, viewPath, mwPath, mayorKey string
	var dryRun bool

	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Set this host's postern config lines, and the postern backend's environment",
		Long: "serve writes or replaces postern_backend, postern_snapshot_path and postern_governor_key\n" +
			"in this host's config file — idempotent, so a re-run with the same values changes\n" +
			"nothing — and makes the snapshot's own directory. It backs the config file up first,\n" +
			"unless there is none yet to back up, and prints the backup path and the way back. Each\n" +
			"value defaults to what the config already says (postern_backend's own default is\n" +
			"http://desktop.mw:8787); postern_governor_key has none, so it must be said once.\n\n" +
			"--env-file names the postern backend's environment file (a systemd EnvironmentFile), on\n" +
			"the host the backend runs on. serve then also writes or replaces the backend's own lines\n" +
			"there, every other line left as it was, backed up first the same way:\n" +
			"  POSTERN_ADDR        --addr (default 127.0.0.1:8787; the desktop's is 10.88.0.3:8787)\n" +
			"  POSTERN_VIEW_FILE   --view-path (default postern_view_path, ~/.local/state/postern/view.b64)\n" +
			"  POSTERN_BEAD_CMD    \"<--mw> postern bead\" (--mw defaults to this mw)\n" +
			"  POSTERN_ON_MESSAGE  \"<--mw> postern inbox --apply\"\n" +
			"  POSTERN_MAYOR_KEY   --mayor-key (default this host's postern key's public half)\n" +
			"  POSTERN_ISSUER_KEY  the Governor's key: he issues the licence\n" +
			"and writes postern_view_path into the config beside the three, and makes the view's\n" +
			"directory. Restart the backend afterwards: it reads its environment only when it starts.\n\n" +
			"--dry-run prints everything it would write without touching anything.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			home, err := os.UserHomeDir()
			if err != nil {
				return fmt.Errorf("there is no home directory to write %s in: %w", config.File, err)
			}
			if backend == "" {
				if backend, err = config.PosternBackend(); err != nil {
					return err
				}
			}
			if snapshotPath == "" {
				if snapshotPath, err = config.PosternSnapshotPath(); err != nil {
					return err
				}
			}
			if governorKey == "" {
				if governorKey, err = config.PosternGovernorKey(); err != nil {
					return err
				}
			}
			if envFile != "" {
				if viewPath == "" {
					if viewPath, err = config.PosternViewPath(); err != nil {
						return err
					}
				}
				if mwPath == "" {
					if mwPath, err = os.Executable(); err != nil {
						return fmt.Errorf("finding the mw that is running, for the backend to run: %w", err)
					}
				}
				if mayorKey == "" {
					if mayorKey, err = posternMayorKey(); err != nil {
						return err
					}
				}
			}
			serve := application.PosternServe{
				Files:      postern.NewHandFile(),
				ConfigPath: filepath.Join(home, config.File),
				BackupDir:  backupDir,
				Out:        cmd.OutOrStdout(),
			}
			_, err = serve.Run(cmd.Context(), application.PosternServeRequest{
				Backend: backend, SnapshotPath: snapshotPath, GovernorKey: governorKey, DryRun: dryRun,
				EnvFile: envFile, Addr: addr, ViewPath: viewPath, Mw: mwPath, MayorKey: mayorKey,
			})
			return err
		},
	}
	cmd.Flags().StringVar(&backend, "backend", "", "the postern backend's URL (default: postern_backend)")
	cmd.Flags().StringVar(&snapshotPath, "snapshot-path", "", "where mw postern snapshot writes the encrypted snapshot, a full path (default: postern_snapshot_path)")
	cmd.Flags().StringVar(&governorKey, "governor-key", "", "the Governor's compressed public key, as hex (default: postern_governor_key)")
	cmd.Flags().StringVar(&envFile, "env-file", "", "the postern backend's environment file, a full path, to write its POSTERN_ lines into")
	cmd.Flags().StringVar(&addr, "addr", application.DefaultPosternAddr, "where the backend listens, POSTERN_ADDR")
	cmd.Flags().StringVar(&viewPath, "view-path", "", "the live view the backend serves, POSTERN_VIEW_FILE (default: postern_view_path)")
	cmd.Flags().StringVar(&mwPath, "mw", "", "the full path of the mw the backend runs (default: this mw)")
	cmd.Flags().StringVar(&mayorKey, "mayor-key", "", "the Mayor's postern public key, as hex (default: this host's postern key)")
	cmd.Flags().StringVar(&backupDir, "backup-dir", "", "where the files are backed up before they are changed (default: tidy under your home)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "print what would change without touching anything")
	return cmd
}

// posternMayorKey is the public half of this host's postern key: the Mayor's,
// on the host the Mayor sits on.
func posternMayorKey() (string, error) {
	keys, err := posternKeys()
	if err != nil {
		return "", err
	}
	exists, err := keys.Exists()
	if err != nil {
		return "", err
	}
	if !exists {
		return "", fmt.Errorf("no postern key at %s to name the Mayor's key by: run mw postern key init first, or pass --mayor-key", keys.Path())
	}
	key, _, err := keys.PublicKey()
	return key, err
}

// newPosternNginxCmd builds `mw postern nginx`: the VPS-local hand step of
// ensuring the postern's /api/events and /snapshot locations and its /api
// upstream in the nginx site, backed up, tested and reloaded, printing the
// way back.
func newPosternNginxCmd() *cobra.Command {
	var conf, backupDir string
	var backends []string
	var dryRun bool

	cmd := &cobra.Command{
		Use:   "nginx",
		Short: "Ensure the postern's /api/events and /snapshot locations and /api upstream in the nginx site",
		Long: "nginx ensures a `location = /api/events` block ahead of the general /api/ location — the\n" +
			"backend's event stream, with proxy_buffering and proxy_cache off, proxy_read_timeout 1h,\n" +
			"proxy_http_version 1.1 and the Connection header cleared — and a `location = /snapshot`\n" +
			"block, aliased to postern_snapshot_path, and points the /api upstream(s) at --backend\n" +
			"(default: postern_backend, http://desktop.mw:8787), in the nginx site named by --conf.\n" +
			"Given --backend twice or more, it writes an upstream block over them instead, so nginx\n" +
			"fails over to whichever backend answers and needs no edit on a move — a standby backend\n" +
			"answers 503 before doing anything, so a retried POST is safe. It is\n" +
			"idempotent, so a re-run that would change nothing touches nothing. It backs the site file\n" +
			"up first, writes it, then runs `nginx -t` and, only once that passes, `systemctl reload\n" +
			"nginx`, printing every command and the way back. A failed nginx -t restores the backup, so\n" +
			"a bad edit is never left live.\n\n" +
			"--dry-run prints what it would do without touching anything.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			snapshotPath, err := config.PosternSnapshotPath()
			if err != nil {
				return err
			}
			if len(backends) == 0 {
				backend, err := config.PosternBackend()
				if err != nil {
					return err
				}
				backends = []string{backend}
			}
			nginx := application.PosternNginx{
				Conf:      postern.NewHandFile(),
				ConfPath:  conf,
				BackupDir: backupDir,
				Runner:    postern.NewNginxRunner(),
				Out:       cmd.OutOrStdout(),
			}
			_, err = nginx.Run(cmd.Context(), application.PosternNginxRequest{
				Backends: backends, SnapshotPath: snapshotPath, DryRun: dryRun,
			})
			return err
		},
	}
	cmd.Flags().StringVar(&conf, "conf", "", "the nginx site file to edit (required)")
	cmd.Flags().StringArrayVar(&backends, "backend", nil, "the /api upstream's URL; give it twice or more to fail over between backends (default: postern_backend)")
	cmd.Flags().StringVar(&backupDir, "backup-dir", "", "where the site file is backed up before it is changed (default: tidy under your home)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "print what would change without touching anything")
	_ = cmd.MarkFlagRequired("conf")
	return cmd
}

// newPosternOwedCmd builds `mw postern owed`: the posts of the Governor's that
// have only a receipt of ours, or no reply at all, past ten minutes.
func newPosternOwedCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "owed",
		Short: "List his posts that have only a receipt of ours, or no reply, past ten minutes",
		Long: "owed lists each post of the Governor's whose only reply of ours is a receipt (mw postern send\n" +
			"--receipt, or a short post that begins \"Got it\"), or that has no reply of ours at all, once it has\n" +
			"stood over ten minutes: its txid, how old it is, his first 60 characters and the mw postern send\n" +
			"--re line that answers it. A post of ours that is not a receipt, with --re into the same thread (his\n" +
			"post or its root), clears a receipt. It reads the postern back from its head, 400 records at a\n" +
			"time, to a post 48 hours old (at most 10,000 records; it says so when it stops short). With nothing\n" +
			"owed it prints \"nothing owed\" and exits 0. mw status DAMPERS names the receipts as 'owed'.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			keys, err := posternKeys()
			if err != nil {
				return err
			}
			governorKey, err := config.PosternGovernorKey()
			if err != nil {
				return err
			}
			backend, err := posternBackend(keys)
			if err != nil {
				return err
			}
			gateway, _, err := posternGateway()
			if err != nil {
				return err
			}
			_, err = application.PosternOwed{
				Postern: backend, Cipher: posternCipher(keys), Keys: keys, Notes: gateway,
				GovernorKey: governorKey, Now: posternClock, Out: cmd.OutOrStdout(),
			}.Run(cmd.Context())
			return err
		},
	}
}
