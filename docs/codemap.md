# Code map

## Ports

| Port | In application/ | Adapter (infra/) |
|-|-|-|
| `WorkTracker` | application/worktracker.go | beads |
| TrackerNotes, SweepNotes, BeadGraph, IceNotes, IcedBeads | application/{status,sweep,ice}.go | same, beads/runcache.go |
| Vault{Files,BlockedMarker}, Tracker{Sync,History,Flush}, SyncHaltMarker | application/sync.go | {vault/git,beads/sync}.go, synchalt, flushlog |
| Mailbox, TidyMailbox | application/{mail,tidy}.go | beads/mail.go |
| EpicRules | application/epicrules.go | vault/epicrules.go |
| Pause{Fleet,Book,Timer,Git} | application/pause.go | pause, rig |
| GiveWay{Processes,Panes,Markers,Log} | application/giveway.go | giveway, procs/freeze.go |
| Vault, Harness, SeatBootFiles, RigDocs, BootCommands | seatboot.go, application/seatboot_manifest.go, application/harness.go | {vault,claude,shellcmd}, rig/rigfiles.go |
| Runner, BdProgram | application/runner.go, application/bdretry.go | {tmux,bdprogram} |
| SeatFiles, Windows, SeatHarness, ActingFile | application/seatup.go, application/seathandover.go, application/seattake.go | {vault/{seat,reaplog},tmux/window,claude/claude}.go |
| Transcript*, HostSigns, PeekRemote | application/seatcontext.go, application/peek.go, nudge.go | {claude,peekremote,vault/git.go} |
| Reap{Terminal,Log,Armer} | application/seatreap.go | {tmux/reap,vault/reaplog,reaper/arm}.go |
| WatchProbes | watch.go | watch |
| Doctor*, VPSProbe, RecheckSkipCheck | doctor.go, application/vpsnginx.go, application/recheckskips.go | {doctor,vpsnginx} |
| Network* | application/network.go | network |
| CardLog, ReportSentLog | application/card.go, reportsend.go | {cardlog,reportlog} |
| CloseOutMarks, LiveHeartbeats, UserProcesses (Tester) | application/closeout.go, application/liveheartbeats.go, application/testerleftovers.go | {closeout,procs,benchflag} |
| Worktrees, Rebases, BranchChanges, RigFiles | application/worktrees.go, application/wrongrig.go | rig/{worktree,rigfiles}.go |
| HostLoad, GateLock, Cloud*, BenchmarkBook | application/hostload.go, application/gate.go, application/benchmark.go | {hostload,hostlock/gate.go,ticketq,cloud,vault/{cloudbook,benchmarks}.go} |
| MemberHost | application/member.go | member |
| TickLog, Notifier, HomeMoveHost, OldHome, {Vault,Tracker}Birth | application/{millhandtick,homemove,init}.go | {ticklog,notify/notify,homemove/homemove,vault/birth,beads/init}.go |
| Landing, Checks, SpecChecks, RelatedChecks, NamedChecks, MergeSlot, BranchMergeSlot, SlotHolderReader, Batch*, LandProcesses | application/landing.go, application/mainred.go, application/batchland.go, application/closeoutslot.go | rig/{landing,checks,specs,slot}.go (specs, related skip timing_tests), vault/batch.go, apartproc |
| AfterLanding, SelfUpdate, BuiltMarks, BackendBuilds, UnitRestarter, FormulaInstaller | application/afterlanding.go, application/selfupdate.go, application/checkoutslot.go, application/backendstage.go, application/formulainstall.go | {rig/{afterlanding,built,backend},userunits,vault/formulas}.go |
| EventLog (EventNewestLog), BeadFeed, {Follow,Nudge,GristWatch}Cursor, ShipStates, SubscribeFiles, EventSpringer, EventController, HarnessCount | application/event*.go, status.go | {eventlog,procs,userunits}, vault/subscribe.go, beads/feed.go |
| Postern, hands, Prompts | application/{postern*,hands,prompt}.go | {postern,hands*,homemove} |
| PosternInboxShow (kept messages, --show) | application/posternkeep.go | postern_inbox |
| Chain, StampQueue, StampStore, CommitNotes, RigHeads | application/chain.go, application/chainstamp.go, application/prove.go | {bsv,stampqueue,chainlookup}, rig/worktree.go |
| Grinder, WarmGrinder, GristPoolBoard, GristTalkStore, GrindSource, Grist*, VisionSource | grist.go, application/gristpool.go, application/vision.go, application/gristruns.go, application/personcap.go, griststatus.go, gristsmoke.go | {claude/grind,rig/{grinds,landingof},hostlock/try}.go, grist |
| GristCredits, GristCredit{Key,State}, GristCreditsAdmin | application/gristcredits.go | {grist/credits,claude/grind}.go, cmd/mw/grist_credits.go |
| IdeasOnlyReader, IdeasOnlyFiles | ideasonly.go | {postern/http.go,ideasonly} |
| Suite*, Timing* | application/suite.go, application/suitenightly.go, application/timingnightly.go, application/suitetree.go | {rig/{worktree,checks,timing}.go,vault/{vault,timing}.go,apartproc,hostlock/treehold.go} |
| Scorer, SecretStore, Google*, ContactBook, GhostBlog | application/scorer.go, secrets.go, application/google.go, application/contacts.go | {scorer,sops,google} |

Fakes: application/apptest/fake*.go.
Outside commands whose output is collected are bounded by infrastructure/boundcmd (group kill, WaitDelay); its WithStderr and WithSaid end a failed one's error in the first line of what it said.

## Use cases

Files: [codemap-detail.md](codemap-detail.md).

| Use case | Command | features/*.feature |
|-|-|-|
| File, Release, Ice, Thaw, Stuck (--inversions: DAMPERS), Retry, Cause, Note, Path*, Toc (nextfiles.go: toc-stale) | see Commands in detail | {file*,release,retry*,cause,note,path_set,toc} |
| Show, Peek, Prove, StampHead, Tester[File], FactoryReport[Send], Invest[Book], Loop | see Commands in detail | {show,peek,prove,stamp,tester,report*,invest} |
| Dispatch, Next, BatchLand, AfterLandingRun, BdRetry, StepGuard | see Commands in detail | {dispatch,next,batch_land,after_*,bd_*,epic_*} |
| Check*, Status, CloudCheck, CloudMake, Brief | see Commands in detail | {check,status,cloud,brief} |
| Sweep, Tidy, Sync, Nudge, Mail, Home[Move] | see Commands in detail | {sweep,tidy,sync,mail,home} |
| Suite, SuiteFiler, NightlySuite, NightlyTiming, ContributeBack | see Commands in detail | {suite*,timing_nightly,contribute_back} |
| Config* | cmd/mw/config.go | config_* |
| Pause, Resume, Usage, GiveWay | cmd/mw/pause.go, cmd/mw/resume.go, cmd/mw/usage.go | {pause,giveway} |
| IdeasOnly* | cmd/mw/ideasonly.go | ideas_only, postern_inbox_apply, talk_wait |
| Member[Remove] ([docs/family.md](family.md)) | cmd/mw/member.go | member |
| Seat* | cmd/mw/seat.go | seat_* |
| Talk*, TalkShow | cmd/mw/talk.go | talk_* |
| Millhand, Deputy, MillhandTick | cmd/mw/millhand.go, cmd/mw/deputy.go, cmd/mw/millhandtick.go | {millhand*,deputy} |
| Secrets*, Google*, Contacts, Gdrive (`mw gdrive doc read|append`), Hands*, Ask, Watch, Doctor | see Commands in detail | {secrets,hands,ask,watch,doctor} |
| SeatBoot{,Set}, SeatRead, Memory[Log], Errors, Init | see Commands in detail | {seat_boot,init,memory,errors} |
| Postern* (+clear), Digest + Factory loop (LoopSource) | see Commands in detail | postern_* |
| Event* | cmd/mw/events.go | event_follow |
| Prompt*, Cards, Grill, Todo* | see Commands in detail | {prompt,card,todo*} |
| Grist* | cmd/mw/grist.go, cmd/mw/gristsmoke.go, cmd/mw/grist_talks.go | {grist*,scorer} |
| Triage*, Queue, Fold (+supersede), Sleep, Verify (+lint-checkit), mw needs sweep | see Commands in detail | verify_* |

cmd/mw/root.go, cmd/mw/version.go

changelog_files: infra/rig/version.go > domain/changelog.go; union_merge_files: rig/landing.go

scripts/check-codemap.sh
