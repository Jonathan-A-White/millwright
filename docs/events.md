# Events

The factory owns its state machines, defined once in Go in `domain/events`,
and every event is a transition of one of them (mw-6ww.55, Q6 A). The app is
a projector: events in, screens out. This page is the same tables in prose,
and it is where the field names of the `events` record are agreed: postern's
docs/protocol.md section 22 uses exactly these.

<!-- toc -->

- [An event](#an-event)
- [The kinds](#the-kinds)
- [The log](#the-log)
- [Subscriptions](#subscriptions)
  - [A call the follower waits on has a deadline](#a-call-the-follower-waits-on-has-a-deadline)
- [A close-out that could not record](#a-close-out-that-could-not-record)
- [Applying his taps](#applying-his-taps)
- [Springing the jobs](#springing-the-jobs)
- [Control](#control)
- [The machines](#the-machines)
  - [bead](#bead)
  - [card](#card)
  - [talk](#talk)
  - [job](#job)
- [The batch](#the-batch)

<!-- /toc -->

## An event

| Field | JSON | What it holds |
| --- | --- | --- |
| Seq | `seq` | The home's log number: unique within one home's log, increasing from 1 (a fresh home starts again at 1). Order and dedupe by it, never by txid. |
| Ts | `ts` | When it happened, RFC 3339, UTC. |
| Kind | `kind` | One of the kinds below. |
| Bead | `bead` | The bead it is about; empty where the kind has none. |
| Actor | `actor` | Who made the change: a bd actor (`mw@laptop`, `builder@desktop`), or a job as `<job>@<host>`. |
| From | `from` | The state before; empty for a machine's first state, and for a kind with no machine. |
| To | `to` | The state after; empty for a kind with no machine. |
| Detail | `detail` | What changed, per kind below. |
| Lane | `lane` | `normal`, `emergency` or `fallback`: the lane of the batch it came in. |
| Clears | `clears` | The seq of the emergency this event ends; present only when it ends one. An app takes that emergency as resolved. |

Every field but `clears` is always present in the JSON, an empty string where unset. `clears` is
left out of an event that ends no emergency, so an event without it reads as it always did.

## The kinds

| Kind | Machine | Bead | Detail |
| --- | --- | --- | --- |
| `bead_changed` | bead | the bead | what changed: `status`, `comment`, `verified` (a comment marked it verified), a field's name |
| `card_asked` | card (to `asked`) | the bead the card is on | the question's txid |
| `card_answered` | card (to `answered`) | same | the txid its ANSWER comment names: the answer's |
| `card_applied` | card (to `applied`) | same | the question's txid |
| `message` | none | the bead whose channel it is in, else empty | the message's txid |
| `talk_turn` | talk | empty | the turn's txid |
| `hands_ran` | none | the hitl bead | the step's id |
| `mail` | none | the mail bead | its box: the seat it is sent to |
| `job` | job | empty, or the bead the job worked on | the outcome, on `done` or `failed` |
| `handover` | none | empty | `<seat> to <successor window> at <N>`: the old session answers nothing past event N |
| `action_applied` | none | the bead the tap was on | the tap's txid: a Release, Hold, Keep, Close, Verified, Chase, Done or Keep waiting of the Governor's, applied from the inbox |
| `control` | none | the bead for `cancel` and `priority`, else empty | the word and what it takes: `cancel`, `pause-host <host>`, `resume-host <host>`, `cap <host> <n>`, `priority <n>` |
| `verify_folded` | none | the landing | `folded`: the landing's verify need stayed in Needs you for `[postern] verify_days` (default 4) after it closed and is now published folded; one event per bead, the first view that folds it, so the Mayor verifies it from the Governor's use |
| `seat_limited` | none | empty | `<seat> in <window> until <reset time>`, then `: ` and the harness's own words when it said any: a seat's pane found stopped at the usage limit; one event for each seat and reset time, the first look that finds it, so `mw events wait` and the digest see the stop |
| `seat_past_line` | none | empty | `<seat> in <window>: context <tokens> past <line>, <n> unread`: a seat's session was told to hand off at its context line, stopped, and left mail unread; its window was closed and the seat sprung afresh to read it (or, for `mw deputy`, started afresh). One event for each window, so `mw events wait` and the digest see it |
| `owed` | none | empty | `<seat> <txid> <age>: <his first words>`: a post of the Governor's passed `application.OwedGrace` (10 minutes) with no answer of the seat's, or with only a receipt; one event for each post, the first look that finds it (mw-gq6.1806), so `mw events wait --for <seat>` wakes on it. A seat subscribes with `owed` among its kinds and is woken only for its own: the event is the seat's when its first word is the seat |
| `cloud` | none | empty | a cloud box begun (`making cloud1: ...`) and made (`up cloud1: made in 6m`), destroyed (`down cloud1: idle 30m`), one that did not come up (`failed cloud1: ...`), or the month's cap reached (`cap reached: ...`) |

A `bead_changed` event whose from and to are the same state is a change that
left the status alone (a comment, an edited field). Every other event of a
kind with a machine is one of that machine's transitions, and an event of a
kind with none has empty from and to. A seat or a screen subscribes by kind
and bead; `mail` is how a seat hears a bd mail bead sent to it. The scheduled
jobs are the dispatch pass, the millhand tick, mail notify, backup,
self-update and prune (`dispatch@laptop`, `millhand-tick@desktop`, ...).

## The log

The home numbers every event in its log, `mw events` (README, "mw events: follow, emit,
tail"): `mw events follow` writes the beads' events, reading bd's own audit of the beads and
their comments every second, and `mw events emit` a job's. A bead's state is read from its
status and its run label: deferred is held, an in-progress bead is claimed until its run
label says running, landed, or refused (blocked, stopped, stuck). A status move the follower
saw only the two ends of is one event per step of the bead machine between them. Verified
is read from one comment: the first on a bead that begins `VERIFIED` (the Governor's tap, the
Mayor's check; the rule the postern view uses) is a `bead_changed` from the bead's state,
usually `closed`, to `verified`, detail `verified`. A later one on the same bead, a comment
that only mentions VERIFIED, and `NOT VERIFIED` are plain `comment` events.

Every one-tap action of the Governor's that `mw postern inbox --apply` applies (release, hold,
keep, close, verified, chase, ask_done, keep_waiting, and the To do board's todo_add, todo_edit
and todo_move; not a refused one) is also an `action_applied` event on the bead,
written once the action is done, its detail the tap's txid. A hold of a claimed story writes
the `control` cancel first. The bead's own comment names the txid only for release and hold, so
this event is how an app sees any tap took.

The postern view (`mw postern view --json`) carries a top-level `seq`: the log's head, read
before the beads are, so an app that has seen every event up to `seq` finds the view already
showing them. It is left out when there is no log or it is empty, and (like `written_at`) it
does not count when `mw events follow` decides whether the view changed and must be written
again.

The log is trimmed so it stays small. Once a UTC day `mw events follow` (or at any time `mw
events trim`) moves every event that no reader needs again from `log.jsonl` to
`archive/log-<date>.jsonl` beside it, leaving the newest 5,000 whatever the readers say.
An event is past when its seq is at or below every seat's nudge cursor and the control
cursor (`nudge.json`), at or below the last seq shipped (`ship.json`), and before the first
batch still waiting for the chain. Seq numbers do not change, and `mw events tail --since N`
reads the archive when N is older than the log's first kept event. A reader that asks the
log for its whole history (`Since(0)`) now gets only what was kept.

## Subscriptions

A seat hears its events without polling (mw-jrx0s.6). `seats/<seat>/subscribe.toml` in
the vault names the kinds it hears (`kinds = ["mail", "landing", "card_answered",
"message"]`; any kind above, and `landing`, a `bead_changed` that ends in `landed`) and,
for the deputy and the millhand, `spring = true`. `mw events wait --for <seat>` blocks on
the log until one comes; the follower types a nudge into the seat's idle pane, or runs
its up command when its window is down and it is marked spring. A `mail` event is the
seat's only when its detail, the box, is the seat.

The subscribe file is TOML, two keys, both optional but `kinds`:

```toml
kinds = ["mail", "landing", "card_answered", "message"]
spring = true
```

`kinds` is one line of event kinds (hyphens may stand for underscores) or `landing`; a bad
name leaves the seat out and is logged. `spring = true` is for the deputy and the millhand
only: the follower brings the seat up when its window is down. Without a file a seat hears
`mail`. The follower keeps each seat's cursor in `nudge.json` beside the log; a seat first
seen starts at the head.

A seat is handed over on the log (mw-jrx0s.11): the successor boots while the old
session still answers, and `mw seat handover --at <N>` (default: the log's head) emits a
`handover` event and writes the successor's name and N into the seat's acting file. A
`mw events wait --for <seat>` or `mw talk wait` that began before the event, in any
window but the successor's, ends at once on it with "handed over at N"; the successor's
`mw events wait` ends on it with "you hold the seat from N", and one begun `--since N` or
later ignores it. A wait with `handover` among its kinds and no `--since` looks back first: when the
seat's newest handover is to its own window and the seat's acting file names that window at that handover's
event, it says "you hold the seat from N" and ends at once, the handover having landed before it was armed
(mw-gq6.668); a handover the file does not stand at, the old session still acting, is stale and the wait waits (mw-gq6.767). The old session reads and answers up to N, the successor from N on.
`mw seat handover --when-waiting [--limit 10m]` first waits, after the boot ceiling and the successor's window are checked, until a process of the user is `mw events wait --for <seat>` with `handover` among its `--kinds` (the successor's armed wait), and then hands over as above; at the limit it hands nothing over and says which window it would have used and the command to run by hand.

### A call the follower waits on has a deadline

The follower makes its calls one after another in one loop, so one that never returns holds
back everything after it: on 2026-11-02 a `tmux send-keys` into the Mayor's pane sat in
poll for 32 minutes and, with it, the beads' events, the mail events, the nudges and the
phone's view (mw-gq6.884). The rule is that every child process the loop waits on in-line
runs under a deadline and ends at it with an error the follower says on its log and goes on.
Every tmux command, and the `ps` beside it, is run by `runBounded` in `infrastructure/tmux`
under `tmux.CallDeadline` (5 s); the command is killed at it and the call says it "did not
finish in 5s and was stopped". A nudge that ends so is said once ("typing the nudge into
<window>: ..."), the seat's cursor stays where it was, and the next pass tells it again; the
mail is still unread and no event is lost. A new in-line call on a child process (tmux, ssh,
bd, systemctl) is run under a deadline of its own, or off the loop.

## A close-out that could not record

`mw next` retries a bd write that meets a Dolt i/o timeout (mw-gq6.375). A write that fails all
the same is a `job` event, running to failed, actor `close-out@<host>`, the story and what could
not be written as detail; for a stopped story the outcome it meant to record is also kept in the
run as `close-out-unrecorded.json`, and `mw dispatch` writes it down when it finds the pane dead.

A close-out that dies before any of that — its first tracker read failing every retry, say — leaves
only its pane, and the session's line keeps that pane's words in the run as `next-<attempt>.log`
(mw-gq6.487). Finding such a pane dead, with the attempt's result in the run and no ledger line
charging its session, `mw dispatch` names the attempt tooling (`mw cause`) instead of refunding it,
comments the log's last 20 lines on the story and mails the Mayor "Close-out died: <story>".

## Applying his taps

Each pass the follower also applies the Governor's one-tap actions (`PosternTaps`, mw-ev7oyy.31):
at most every 5 s it reads the backend past the inbox's cursor and runs every verified tap of his
that `mw postern inbox --apply` knows (release, hold, priority, thaw, verified, keep, close, the chase
answers, the To do edits) through the same Apply path, so the bead, its comment, the mail, the
`action_applied` event and the `postern.applied.<txid>` note are the same as the inbox writes, and a
tap seen by both is applied once. It leaves everything else unread for a seat: his typed words, answers
to a card, Looks good, voice notes, run (hands) taps and a move-home. A host that is not home applies none.

## Springing the jobs

The follower runs the factory's jobs (mw-jrx0s.14): `dispatch` (a bead_changed to open, or to
landed, of a bead that is no step of a molecule), `millhand-tick` (an emergency-lane event, a
mail whose box is the millhand, a job event `doctor@<host>` ending failed) and `mail-notify` (its
own clock only), each by starting its systemd unit. Every pass is a run of the job machine under
the actor `<job>@<host>`: scheduled, whose detail says why (`bead mw-x opened`, `bead mw-x landed`,
`alarm`, `heartbeat`, `clock`), running, then done, or failed with the failure as its detail. A
job unrun for `[events] heartbeat` is run for `heartbeat`; the pass is in flight at most once,
and an event that springs it meanwhile earns one more pass after it. A failed pass of a job on a clock of a day
or longer (`suite`, `todo-rank`, `sleep`, `digest`, `contribute-back`, `epic-level`) also mails the Mayor, from
`<job>@<host>`, subject `job failed: <job> on <host>`, the failure as the body, at most once in 24
hours per job; the jobs of a shorter clock never do (mw-gq6.531). A pass cut short because the
follower is stopping (a landing of millwright restarts it onto the new build, ending the systemctl
the pass waited on) is not failed: it is `done` with the detail `cut short by the follower
stopping; run again when it is back`, and the first look of the follower that comes back runs it
again, scheduled for `run again after the follower restarted`. The once-a-day jobs (`sleep`, `todo-rank`, `digest`) mark their day begun before they run and take the mark back when a stop cut the pass short, so the run again makes the pass in full; a pass that ends having made nothing is `done` with the reason as its detail (`not made: the pass of 2026-10-17 was already begun`), never with none (mw-gq6.590). The `batch-land` job's `mw land`
and the `suite` job's `mw suite` run in a process apart from the follower (a systemd scope of
their own, state under `~/.local/state/mw/land` and `.../suite`), so a stop leaves them running:
such a pass is `done` with the detail `the follower stopped while it waited; the work runs on
apart from it, and the follower that comes back waits for it`, and the pass run again finds that
process and waits for it rather than beginning another (mw-gq6.470).

The `grist-grind` job runs one pass of the mill (`mw grist grind`) in the follower itself, on a
host whose config has a `[grist]` table and only while that host is home. No event springs it:
the follower reads the postern backend for the records after the newest it has seen four
times a second, on a loop of its own and not once in each cycle of the follower (which is a second
of sleep and the cycle's work), and a new `grist` record for the mill key springs a pass at once,
reason `grist <txid> arrived`. A read that found a grist, or took a second or more, is timed in the
follower's log: when it began, how long it took, and how long after the read before it
(`mw events follow: grist watch: read began 09:00:01.250, took 0.080s, grist <txid> arrived; ...`).
The backend stamps a record with the sender's whole seconds, so the `wake` of `mw grist timing`
counts from the start of the second the app sent in: half a second of it, on average, is that
rounding and no wait of the mill's. When the backend lets the mill key onto its event stream
(`GET /api/events`) the follower holds it open, reads when it announces a record, and reads only
every 30 seconds as a backstop; a refused or dropped stream is said once and the quarter-second
read goes on. A read that fails is tried again after a second. A grist already waiting
when the follower starts springs one pass at once; the mill answers each grist once, so one
already answered costs a pass that finds nothing to do. No clock springs it: the dispatch tick
still answers those. The pass keeps its own pass lock, so one sprung while another runs finds it busy and ends.

The `grist-level` job runs in the follower itself, on a host whose config has a `[grist-apps]`
table and only while that host is home. A bead_changed to landed from any host springs it, reason
`bead mw-x landed`, with the heartbeat as fallback. A pass fetches each app's rig, fast-forwards the
home's checkout onto origin's main when it is clean and on `main`, and makes the grist smoke of what
the commits it brought changed; a checkout it must leave alone is a line of `mw status` and one mail to
the Mayor, and the pass is `done` all the same. Only a pass that could not fetch or move a checkout is `failed`.

A pass levels the apps side by side, one level per checkout at a time, as the landing job lands its
rigs (mw-gq6.816): a slow app's smoke (lampas's can run most of an hour) does not hold back the
levelling of the apps after it by name. A level that fails does not stop the others; the pass then
fails, naming each in the apps' order. The pass takes no gate lock of its own, so the host's gate lock
stays one for every job that takes it.

The `chain-stamp` job (docs/chain-stamps.md) runs in the follower itself, not in a unit, and on its
own clock only: every minute, reason `clock`. `mw next` queues a stamp of each commit it lands in
`~/.local/state/mw/stamps/pending.jsonl` (setting `stamps_dir`, `$MW_STAMPS_DIR`); a pass takes each
pending stamp, seals it, broadcasts it on testnet through the backend as a public chain record and
moves it to `sent.jsonl` beside its txid, then comments `STAMP <txid> for <commit> (testnet)` on the
story. A stamp the backend would not take stays in `pending.jsonl` with its failed tries counted
(`attempts`, no limit) and is tried again on the next pass; the pass is `done` all the same, its
failures said on the follower's stderr. A pass over an empty queue reads nothing but the queue.

The `beads-flush` job (mw-gq6.508) runs in the follower itself, on its own clock only: every 15 minutes,
reason `clock`, and works only while this host is home. A pass is `bd dolt commit` (message `mw flush <time>`),
which commits the beads working set bd's batch auto-commit mode leaves pending; a clean working set is a pass.
It leaves the line in `~/.local/state/mw/beads-flush` (`$MW_BEADS_FLUSH_FILE`) that `mw doctor`'s beads-flush
check reads, and a failed flush is a failed pass.

The `digest` job (events' actor `digest@<host>`) runs in the follower itself, on the home only, reason `clock`:
on Mondays from 11:00 UTC (provisional), once for each day, it runs `mw digest send`. The UTC day is kept in the
note `digest.weekly.last` and marked before the send, so a restart the same Monday sends nothing twice. His tap
on the card's `A: Looks good on all N` (applied by `mw postern inbox --apply`) comments his answer and txid on
each listed demo that is still open and unclaimed, closes it, then closes the digest bead, and mails the Mayor
what was closed and skipped; any other answer changes no demo.

The `todo-remind` job runs in the follower itself, every minute, reason `clock`. A To do card (an open
bead labelled `hitl:todo`) can carry a due time, the metadata `todo_due` in RFC 3339: the Mayor's
`mw todo due <bead> <time>` (`--clear` takes it off) or a todo_edit tap's `due` sets it, and the view
publishes it as `todo_due`. A pass reads the open cards, and for each one whose due time has passed and
that was not yet reminded of that time sends him one Postern push (class `alarm`, on the card's thread,
provisionally) naming the card. The card's `todo_reminded` metadata is set to the `todo_due` it was sent
for before the push goes, so a card is reminded once for each due time it is given; a push that fails
takes the mark off again, fails the pass, and is tried again on the next. A closed card, a card with no
due time and one not yet due are passed over, and a pass with nothing due reads nothing but the cards.

A card can also be starred: a todo_edit tap's `important` sets the metadata `todo_important` to `true` (false
takes it off), and the view publishes it as `todo_important: true`; the reminder does not read it.

A card can carry a size and a Then line too, neither read by the reminder. The metadata `todo_size` is
`quick`, `hour` or `half-day` (the Mayor's `mw todo size <bead> <size>`, `--clear` takes it off, or a
todo_edit tap's `size`; anything else is refused before the write). The metadata `todo_then` is free text
under 200 characters, trimmed (`mw todo then <bead> "<text>"`, or todo_edit's `then`; an empty one clears
it). The view publishes them as `todo_size` and `todo_then`, each absent when empty. When the Governor's
close tap closes a card that has a `todo_then`, mw files the line as one new open card, labelled `hitl` and
`hitl:todo`, on the same list, titled the line and described `Follows <id>: <title>` with the closed
card's `Open:` line copied if it has one, and comments `THEN filed as <new id>: <line>` on the closed card,
which keeps its fields. A card with no Then line closes as before.

A card can carry a row too: `mw todo rank` (README, "Ranking the Governor's To do board") writes the
metadata `todo_row` (`now`, `make-time`, `later` or `let-go`) and `todo_row_why` (one line under 80
characters), and `todo_slipped` (the card's `todo_due`) on a starred card past its due time. The view
publishes `todo_row` and `todo_row_why`, each absent when empty; the reminder reads none of them.

The `sleep` job (mw-1ljpo9.10) runs in the follower itself, on the home only, reason `clock`: no event
springs it. Every pass of the follower asks whether it is due: it is `[events] sleep_hour` UTC (default
07:30) or later, no pass has begun today (the tracker note `sleep.last` holds the UTC day of the last one,
set before the pass runs, so a pass that fails is not repeated until the next day), and this host is home.
A pass is `mw sleep pass`: one fresh agent over the night's bundle, Opus at medium effort, or on a Sunday
Fable at extra high (README, "The sleep pass"). `mw events jobs` lists the jobs the follower runs on a
host, this one with its time.

The `epic-level` job (mw-svhwiaj.12) runs on the home only, reason `a look for epic branches behind main`: once
an hour it lists the `epic/<epic id>` branches at each rig's origin and runs `mw epic level <epic id> --rig <rig>`,
in a process apart from the follower (state under `~/.local/state/mw/epic-level`), for each whose epic is open and
that has had no level this UTC day (the tracker note `epic-level.<rig>.<epic id>`). A conflict or a red run is that
day's level and mails the Mayor by itself; a level that came to no verdict (a busy host, a fetch that failed) fails
the job and is tried again an hour later. An origin that cannot be read is named in the pass's `done` detail.
`[events] epic_level = false` turns the job off.

The `todo-rank` job (mw-ht6gsw.3) runs in the follower itself, on the home only, reason `clock`: one
ranking pass over the To do board (`mw todo rank`) a UTC day, from `rank_hour` of the config's `[todo]`
table (0 to 23, default 7). A kv note holds the day of the last pass, set before the pass begins, so a pass
that fails is logged as a failed job and tried the next night, never twice in one; a host that is not
home does nothing. After a pass that worked, for each open card the pass marked `todo_slipped` whose
`todo_slipped_told` is not that due time, the job posts once in the card's thread (`mw postern send
--bead-channel`) that it is past due, and sets `todo_slipped_told` to the due time before the post goes
(a post that fails takes the mark off again and fails the job, so the next night tries it once more).
On the first pass of a week, the day `week_start` names (default `monday`) in his `tz`, it sends one
decision card on the card's To do list epic listing the `let-go` cards, with the options `A: Keep them
all` and `B: Drop them all` and the note that a tap on a card's own Keep or Drop is finer, and keeps
the cards it listed in the kv note `todo.letgo.<epic>`; no card is sent when none is let go. The inbox's
apply answers it: `A` sets `todo_row` to `later` on each listed card still open and in let-go, and
comments it `KEPT`; `B` closes each with the reason `let-go`. Either needs the Governor's verified tap
and a question that offered the option, as a Release tap does.

The `cloud` job runs the cloud check (`mw cloud check`, docs/vultr-boost.md, "Elastic") in the
follower itself, every minute, reason `clock`, on a host whose config has a `[cloud]` table and
only while it is home. A pass that makes or destroys a box writes a `cloud` event, actor
`cloud@<host>`, for each move; a pass that finds nothing to do writes none.

The weekly loop sitting (mw-gq6.997) is not a job: the Mayor holds it, and at its end runs `mw loop done`
(`--day YYYY-MM-DD` for a sitting held on another day; a day earlier than the one kept, or in the future,
changes nothing). It writes the day to the kv note `loop.sitting`, and no event. `mw status` and
`mw stuck --dampers` read that note: with no sitting kept in the last 8 days they print the DAMPERS line
`ageing · weekly loop sitting overdue: the last was <day>, N days ago`, and with no sitting kept at all,
`no weekly loop sitting recorded`. No hand edit of a ledger marks a sitting done.

## Control

A `control` event is a word to the factory (mw-jrx0s.16), not a thing that happened:
`mw events emit --kind control --detail "pause-host laptop"`, with `--bead <id>` for the words
about a bead. An unknown word, or a bead where the word is about a host, is refused before
anything is written. A seat subscribes to `control` like any kind, and hears every word.

| Word | Bead | Who acts on it |
| --- | --- | --- |
| `cancel` | the story | the follower of the host that holds the claim |
| `pause-host <host>` | none | that host's dispatch passes, until `resume-host <host>` |
| `resume-host <host>` | none | undoes the latest pause |
| `cap <host> <n>` | none | no one yet: carried to the seats that subscribe |
| `priority <n>` | the story | no one yet: carried to the seats that subscribe |

A `cancel` is what the Governor's hold tap on a claimed story writes (actor
`governor@postern`; the story must be in progress and assigned). Each pass the follower
reads the cancels since its cursor, kept as `control` in `nudge.json` beside the log; a
follower with no cursor starts at the head, so a cancel from before it began is history. For
a story claimed on its own host it closes the story's session as the reaper closes a window,
gives the claim back, holds the story, sets its run state to `cancelled`, and comments
`HELD: cancelled by <actor> at <time>`. The worktree and branch stay for a Clerk or `mw retry`. A
cancel of a story that is not claimed, or is claimed on another host, is left and said on the
follower's stderr. Only the home's log is read, so a cancel reaches the host whose follower
reads that log. A pause reaches a Boost by a note: the control pass mirrors a `pause-host <h>`
to the bd kv note `host.<h>.paused` and a `resume-host <h>` clears it, and `mw dispatch` on
`<h>` is paused if its own log or that note says so. `mw status` shows a `PAUSED` line and the
runs cancelled in the last day.

## The machines

"(start)" is before the first state: the empty `from`. Anything not listed
is refused, naming the machine and both states: `the bead machine has no
transition from "landed" to "claimed"`.

### bead

States: held, open, claimed, running, landed, refused, verified, closed.

| From | To |
| --- | --- |
| (start) | held, open |
| held | open, closed |
| open | held, claimed, closed |
| claimed | running, open, held |
| running | landed, refused, open, held |
| refused | open, held, closed |
| landed | verified, closed, open, held |
| verified | closed |
| closed | open, verified |

Claimed is a dispatch's claim, running a session at work, landed and refused
what mw next did, verified the Mayor's check (a VERIFIED comment, even on a closed bead). A bad landing is reopened or
held; a closed bead may be reopened.

### card

States: asked, answered, applied.

| From | To |
| --- | --- |
| (start) | asked |
| asked | answered |
| answered | applied |

A card is answered once: a second answer is refused.

### talk

States: open, turn, answer, ended.

| From | To |
| --- | --- |
| (start) | open |
| open | turn, ended |
| turn | turn, answer, ended |
| answer | turn, ended |

A turn may follow a turn: he may speak again before the Mayor answers.

### job

States: scheduled, running, done, failed.

| From | To |
| --- | --- |
| (start) | scheduled |
| scheduled | running |
| running | done, failed |
| done | scheduled |
| failed | scheduled |

## The batch

One `events` record's plaintext is one batch: the events numbered `from` to
`to`, every one, in seq order, all in the batch's `lane`.

- `normal`: the ~2 s batch, on chain and direct.
- `emergency`: one event sent alone and at once; `from` equals `to`. A writer asks for it
  by putting the event in the log in this lane: `mw events emit --emergency`, `mw talk call`
  (a `message` whose detail is `The Mayor is calling: <reason>`; it ends with a normal-lane event whose `clears` is its seq, written by `mw talk wait` when the Governor answers or 15 minutes pass, or by the next `mw talk call`), and mayor-stale's alarm in `mw doctor` (a
  `job` event, running to failed, actor `doctor@<host>`, the alarm's text as detail; the
  boost-reach, vps-nginx and battery alarms too). When the alarm's condition ends (the Boost answers
  again, the VPS upstream is right again, the Mayor is fresh again, the battery recovers or is plugged in) `mw doctor` writes
  ONE event in the `normal` lane, not an emergency: a `job` event, running to done, actor
  `doctor@<host>`, the way back as detail, whose `clears` is the seq of the emergency it ends. The
  doctor keeps that seq between runs; an alarm whose emergency could not be written has none, and
  its end names no `clears` (or, for the Mayor and the battery, says nothing). A battery that fell to
  Low and then to Critical wrote two emergencies and so clears both, one event each; so does a vps-nginx fault whose words changed. Each
  pass of the follower's sender sends these first: on chain and direct together, before the
  pending fallback batches are retried and without waiting for the 2 s window, and on chain
  even past `chain_daily_cap`. They have an allowance of their own, `[events] emergency_daily_cap`
  (default 20 a UTC day), which `chain_daily_cap` does not count: past it an emergency goes
  direct only, the follower says so, and it is not put on chain later. An emergency's detail is
  at most 2000 bytes (`mw doctor` cuts its alarm's text to fit). The network going metered is one too:
  a `job` event, running to failed, actor `network@<host>`; the way back is one normal-lane event,
  running to done, whose `clears` is its seq. Each is written once per change, not per tick. With the chain unreachable it goes direct in this lane and is
  put on chain later in the `normal` lane, as a fallback batch is. The batches that follow
  leave it out, so the app has it once. `mw status` counts the day's emergencies.
- `fallback`: a batch sent direct only while the chain could not be reached
  or the day's `chain_daily_cap` was spent, re-sent on chain later in the
  `normal` lane with the same seq range and events, so the app dedupes it by
  seq. With `[events] chain = false` every batch is `fallback` and none is
  re-sent. A batch holds at most 50 events and
  what fits a record (about 7 KB of text), the rest following in the next.

```json
{
  "from": 41,
  "to": 43,
  "lane": "normal",
  "events": [
    {
      "seq": 41,
      "ts": "2026-10-01T13:02:07Z",
      "kind": "bead_changed",
      "bead": "mw-jrx0s.4",
      "actor": "mw@laptop",
      "from": "open",
      "to": "claimed",
      "detail": "status",
      "lane": "normal"
    },
    {
      "seq": 42,
      "ts": "2026-10-01T13:02:07Z",
      "kind": "card_answered",
      "bead": "mw-6ww.55",
      "actor": "mw@laptop",
      "from": "asked",
      "to": "answered",
      "detail": "direct:a79d45422283b7f73c07ca4b61c81220ea469c85f5d781bfec668cf3a152e933",
      "lane": "normal"
    },
    {
      "seq": 43,
      "ts": "2026-10-01T13:02:08Z",
      "kind": "job",
      "bead": "",
      "actor": "dispatch@laptop",
      "from": "scheduled",
      "to": "running",
      "detail": "",
      "lane": "normal"
    }
  ]
}
```

`domain/events/testdata/batch.json` is this example, and the package's tests
marshal it byte for byte.
