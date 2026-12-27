Feature: Closing out a finished story and carrying on
  mw next runs when a story's session ends: the dispatch command line chains it
  after the harness exits, whatever the harness exited with. It reads what the
  session reported and, on a good run, checks the work, lands the story's branch
  on its target branch under the rig's merge slot, appends one line to the seat's
  ledger, closes the story and dispatches whatever is ready next. On a bad run
  nothing is landed and nothing is closed: what happened is written on the story
  and in the ledger, and mw stops there.

  Background:
    Given a factory whose vault holds a builder charter and a ledger
    And a rig "millwright" checked out from a bare origin of its own
    And a plan "mw-gq6" whose stories are worked on "vps" and target "main"
    And the story "mw-gq6.1" has been worked in its own worktree

  Scenario: A finished story is landed, ledgered with its fuel, closed, and the next story dispatched
    Given the session of "mw-gq6.1" reported this result:
      """
      {
        "type": "result",
        "subtype": "success",
        "is_error": false,
        "num_turns": 37,
        "duration_ms": 1680000,
        "session_id": "s-1",
        "total_cost_usd": 4.21,
        "usage": {
          "input_tokens": 1200,
          "output_tokens": 18000,
          "cache_read_input_tokens": 280000,
          "cache_creation_input_tokens": 12000
        }
      }
      """
    And the story "mw-gq6.2" is planned and ready to be worked here
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And it landed as a fast-forward
    And the story "mw-gq6.1" is closed
    And the last ledger line holds:
      | mw-gq6.1       |
      | landed on main |
      | opus/high      |
      | 311,200 tokens |
      | 37 turns       |
      | $4.21          |
    And the rig's tests were run 1 times
    And nothing is left of the worktree of "mw-gq6.1"
    And a fresh session is running for "mw-gq6.2"

  # The close-out runs as `{ mw next; } | tee -a next-N.log`; what reads its output
  # must not be ended with the worktree's writers, and a write that fails must not
  # stop the dispatch between its claim and its session (mw-gq6.1580).
  Scenario: A close-out whose output cannot be written still starts a session for the story its dispatch claims
    Given the session of "mw-gq6.1" reported a plain success
    And the story "mw-gq6.2" is planned and ready to be worked here
    And the close-out's output has lost its reader
    When mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is closed
    And a fresh session is running for "mw-gq6.2"
    And no story of this host is left claimed with no session

  Scenario: The ledger is only ever appended to
    Given the ledger already holds a line from an earlier story
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the ledger still holds every line it held before
    And the last ledger line names "mw-gq6.1"

  Scenario: A story refused twice is charged for its session's fuel once
    Given the session of "mw-gq6.1" reported this result:
      """
      {
        "type": "result",
        "subtype": "success",
        "is_error": false,
        "num_turns": 26,
        "duration_ms": 900000,
        "session_id": "s-3",
        "total_cost_usd": 0.44,
        "usage": {
          "input_tokens": 1200,
          "output_tokens": 18000,
          "cache_read_input_tokens": 280000,
          "cache_creation_input_tokens": 12000
        }
      }
      """
    And the rig's tests fail, saying "remote: fatal error in commit_refs"
    When mw closes out "mw-gq6.1"
    And mw closes out "mw-gq6.1" a second time
    Then the ledger holds 2 lines for "mw-gq6.1"
    And the first ledger line for "mw-gq6.1" holds:
      | not landed     |
      | 311,200 tokens |
      | session s-3    |
    And the last ledger line holds:
      | not landed      |
      | already charged |
      | session s-3     |
    And the last ledger line holds no token figure
    And the ledger still holds, unchanged, what the first close-out left in it
    And mw status counts today's fuel as 311,200 tokens

  Scenario: A story refused and then landed is charged for its session's fuel once
    Given the session of "mw-gq6.1" reported this result:
      """
      {
        "type": "result",
        "subtype": "success",
        "is_error": false,
        "num_turns": 26,
        "duration_ms": 900000,
        "session_id": "s-3",
        "total_cost_usd": 0.44,
        "usage": {
          "input_tokens": 1200,
          "output_tokens": 18000,
          "cache_read_input_tokens": 280000,
          "cache_creation_input_tokens": 12000
        }
      }
      """
    And the rig's tests fail, saying "remote: fatal error in commit_refs"
    When mw closes out "mw-gq6.1"
    Given the rig's tests pass
    When mw closes out "mw-gq6.1" a second time
    Then the story "mw-gq6.1" is closed
    And the ledger holds 2 lines for "mw-gq6.1"
    And the last ledger line holds:
      | landed on main  |
      | already charged |
      | session s-3     |
    And the last ledger line holds no token figure
    And mw status counts today's fuel as 311,200 tokens

  Scenario: A failing test leaves the story open and blocked, and nothing is landed
    Given the session of "mw-gq6.1" reported a plain success
    And the rig's tests fail, saying "undefined: Ledger"
    And the story "mw-gq6.2" is planned and ready to be worked here
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is not closed
    And the story "mw-gq6.1" is held blocked
    And the story "mw-gq6.1" carries a comment quoting: undefined: Ledger
    And the worktree of "mw-gq6.1" is still there
    And the last ledger line holds:
      | mw-gq6.1                  |
      | not landed (tests-fail):  |
    And the report says it stopped for "tests-fail"
    And no fresh session was started

  Scenario: A vitest failure ending in a DOM dump names the failing tests, and the whole output is kept
    Given the session of "mw-gq6.1" reported a plain success
    And the rig's tests fail with a vitest run whose last lines are a DOM dump
    And the story "mw-gq6.2" is planned and ready to be worked here
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is held blocked
    And exactly one mail was sent, to "mayor" from "mw@vps"
    And that mail's body holds:
      | Failing tests (2): |
      | FAIL src/review.test.tsx > Review > shows the due count |
      | × Review > shows the due count |
    And that mail names the failing tests before the last lines of the tests
    And the story "mw-gq6.1" carries a comment quoting: FAIL src/review.test.tsx > Review > shows the due count
    And the last ledger line holds:
      | mw-gq6.1 |
      | failing: FAIL src/review.test.tsx > Review > shows the due count |
    And the run of "mw-gq6.1" keeps the whole output of the tests in gate.log
    And mw committed to the vault exactly:
      | seats/builder/ledger.md            |
      | seats/builder/rigs/millwright.md   |
      | runs/mw-gq6.1/result.json          |
      | runs/mw-gq6.1/gate.log             |

  Scenario: Tests that could not be run are not reported as failing, and nothing is landed
    Given the session of "mw-gq6.1" reported a plain success
    And the rig's tests cannot be run, saying "make: go: No such file or directory"
    And the story "mw-gq6.2" is planned and ready to be worked here
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is not closed
    And the story "mw-gq6.1" is held blocked
    And the story "mw-gq6.1" carries a comment quoting: could not be run
    And the story "mw-gq6.1" carries a comment quoting: make: go: No such file or directory
    And the story "mw-gq6.1" carries no comment quoting: tests fail
    And the worktree of "mw-gq6.1" is still there
    And the last ledger line holds:
      | mw-gq6.1                            |
      | not landed (tests-not-run):         |
      | could not be run                    |
    And the report says it stopped for "tests-not-run"
    And no fresh session was started

  Scenario: An errored session is recorded truthfully and nothing is landed
    Given the session of "mw-gq6.1" reported this result:
      """
      {
        "type": "result",
        "subtype": "error_during_execution",
        "is_error": true,
        "num_turns": 4,
        "duration_ms": 30000,
        "session_id": "s-2",
        "total_cost_usd": 0.12,
        "result": "the session ran out of fuel",
        "usage": {"input_tokens": 10, "output_tokens": 20, "cache_read_input_tokens": 23000}
      }
      """
    And the story "mw-gq6.2" is planned and ready to be worked here
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is not closed
    And the story "mw-gq6.1" is held blocked
    And the story "mw-gq6.1" carries a comment quoting: the session ran out of fuel
    And the last ledger line holds:
      | mw-gq6.1                       |
      | not landed (session-failed):   |
      | 23,030 tokens                  |
    And the report says it stopped for "session-failed"
    And the worktree of "mw-gq6.1" is still there
    And no fresh session was started
    And the rig's tests were run 0 times

  # mw-gq6.434: the harness's usage limit is not the work's failure.
  Scenario: A session the usage limit stopped is held as that, its attempt not to be counted
    Given the session of "mw-gq6.1" reported this result:
      """
      {
        "type": "result",
        "subtype": "success",
        "is_error": true,
        "num_turns": 1,
        "duration_ms": 4000,
        "result": "You've hit your weekly limit · resets Oct 16, 9am (America/New_York)"
      }
      """
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is not closed
    And the story "mw-gq6.1" is held blocked
    And the report says it stopped for "usage-limit"
    And the story "mw-gq6.1" carries a comment quoting: is not counted
    And the rig's tests were run 0 times

  # mw-gq6.471: a limit that leaves no result JSON is the harness's stop all
  # the same, read by the one reader of the limit notice.
  Scenario: A session the usage limit stopped before it wrote its JSON is a harness stop, not a missing result
    Given the session of "mw-gq6.1" reported this result:
      """
      Claude AI usage limit reached|1792155600
      """
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is held blocked
    And the report says it stopped for "usage-limit"
    And the story "mw-gq6.1" carries a comment quoting: is not counted
    And the story "mw-gq6.1" carries a comment quoting: until 2026-10-16T13:00:00Z
    And the rig's tests were run 0 times

  Scenario: A session the usage limit stopped with an empty result is read as a harness stop from its pane
    Given the session of "mw-gq6.1" left an empty result
    And the pane of "mw-gq6.1" last printed "You’ve hit your weekly limit · resets Oct 16, 9am (America/New_York)"
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is held blocked
    And the report says it stopped for "usage-limit"
    And the story "mw-gq6.1" carries a comment quoting: is not counted
    And the rig's tests were run 0 times
    And mw committed to the vault exactly:
      | seats/builder/ledger.md            |
      | seats/builder/rigs/millwright.md   |
      | runs/mw-gq6.1/result.json          |
      | runs/mw-gq6.1/harness-stop.txt     |

  Scenario: A session that left no result at all is not taken for a success
    Given the session of "mw-gq6.1" left no result at all
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is not closed
    And the story "mw-gq6.1" is held blocked
    And the report says it stopped for "no-result"
    And the last ledger line holds:
      | not landed (no-result): |
    And no fresh session was started

  Scenario: A session's result file is there but empty says what mw next looked at
    Given the session of "mw-gq6.1" left an empty result
    And the pane of "mw-gq6.1" last printed "still rebasing when it stopped"
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is not closed
    And the story "mw-gq6.1" is held blocked
    And the report says it stopped for "no-result"
    And the story "mw-gq6.1" carries a comment quoting: runs/mw-gq6.1/result.json
    And the story "mw-gq6.1" carries a comment quoting: byte(s), last modified
    And the story "mw-gq6.1" carries a comment quoting: still rebasing when it stopped

  Scenario: A branch with no commits on it is not landed
    Given the story "mw-gq6.9" has been worked in its own worktree, committing nothing
    And the session of "mw-gq6.9" reported a plain success
    When mw closes out "mw-gq6.9"
    Then nothing was landed on "main"
    And the story "mw-gq6.9" is not closed
    And the story "mw-gq6.9" is held blocked
    And the report says it stopped for "no-commits"
    And the last ledger line holds:
      | not landed (no-commits): |
    And the rig's tests were run 0 times

  Scenario: A branch with no commits but a dirty worktree says the session left work uncommitted
    Given the story "mw-gq6.9" has been worked in its own worktree, committing nothing
    And the session of "mw-gq6.9" left these uncommitted in its worktree:
      | README.md          |
      | notes/half-done.md |
      | the-feature.go     |
    And the session of "mw-gq6.9" reported a plain success
    When mw closes out "mw-gq6.9"
    Then nothing was landed on "main"
    And the story "mw-gq6.9" is not closed
    And the story "mw-gq6.9" is held blocked
    And the worktree of "mw-gq6.9" is still there
    And the rig's tests were run 0 times
    And the comment on "mw-gq6.9" and the report say uncommitted work was left, listing:
      | README.md          |
      | notes/half-done.md |
      | the-feature.go     |
    And the report says it stopped for "uncommitted-work"
    And the last ledger line holds:
      | mw-gq6.9                      |
      | not landed (uncommitted-work): |
      | uncommitted work              |
      | the-feature.go   |

  Scenario: A commit signed by an AI is not landed
    Given the session of "mw-gq6.1" reported a plain success
    And a commit on the branch of "mw-gq6.1" carries "Co-Authored-By: Claude Sonnet 5 <noreply@anthropic.com>"
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is not closed
    And the story "mw-gq6.1" is held blocked
    And the story "mw-gq6.1" carries a comment quoting: Co-Authored-By: Claude Sonnet 5
    And the comment on "mw-gq6.1" and the report name that commit
    And the worktree of "mw-gq6.1" is still there
    And the report says it stopped for "signed-commit"
    And the last ledger line holds:
      | mw-gq6.1                      |
      | not landed (signed-commit):   |
    And the rig's tests were run 0 times
    And no fresh session was started

  Scenario: A commit that says it was generated with an AI is not landed either
    Given the session of "mw-gq6.1" reported a plain success
    And a commit on the branch of "mw-gq6.1" carries "Generated with [Claude Code](https://claude.com/claude-code)"
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is held blocked
    And the comment on "mw-gq6.1" and the report name that commit
    And the worktree of "mw-gq6.1" is still there

  # mw-gq6.517: a stray `go build` output, mw, rode to main in a commit. A branch
  # that adds an executable at the repo root, or a file over 2 MB, is turned away
  # before the merge, for the session to amend.
  Scenario: A branch that adds a build binary at the repo root is not landed
    Given the session of "mw-gq6.1" reported a plain success
    And a commit on the branch of "mw-gq6.1" adds an executable "mw" at the repo root
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is not closed
    And the story "mw-gq6.1" is held blocked
    And the story "mw-gq6.1" carries a comment quoting: mw is an executable at the repo root
    And the report says it stopped for "tracked-binary"
    And the last ledger line holds:
      | not landed (tracked-binary): |
    And the rig's tests were run 0 times
    And no fresh session was started

  Scenario: A branch that adds a file over 2 MB is not landed
    Given the session of "mw-gq6.1" reported a plain success
    And a commit on the branch of "mw-gq6.1" adds the file "assets/footage.dat" of 3 MB
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is held blocked
    And the story "mw-gq6.1" carries a comment quoting: assets/footage.dat is 3145728 bytes
    And the report says it stopped for "tracked-binary"
    And the rig's tests were run 0 times

  Scenario: A branch that adds a large fixture under testdata lands
    Given the session of "mw-gq6.1" reported a plain success
    And a commit on the branch of "mw-gq6.1" adds the file "parser/testdata/big.json" of 3 MB
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin

  # mw-gq6.772: an example that passed only the fake mill can fail live, so a
  # branch that adds or changes a grind example is landed only when the closing
  # comment carries a live `mw grist eval <app> <kind> --example <name>` line
  # with PASS for it.
  Scenario: A branch that adds a grind example with no live eval line in the closing comment is handed back
    Given the session of "mw-gq6.1" reported a plain success
    And a commit on the branch of "mw-gq6.1" adds the grind example "grinds/examples/bible-talk/verse-text-ask.json"
    And a formula was poured for "mw-gq6.1" and every step, the closing-comment step too, is closed
    And the comment "Internal: nothing for the Governor to look at. For the rig memory: nothing" was written on "mw-gq6.1" after its newest commit
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is not closed
    And the report says it stopped for "grist-example-unproved"
    And the printed report says "bible-talk/verse-text-ask"
    And the rig's tests were run 0 times

  Scenario: A branch that adds a grind example with a passing live eval line in the closing comment lands
    Given the session of "mw-gq6.1" reported a plain success
    And a commit on the branch of "mw-gq6.1" adds the grind example "grinds/examples/bible-talk/verse-text-ask.json"
    And a formula was poured for "mw-gq6.1" and every step, the closing-comment step too, is closed
    And the comment "mw grist eval lampas bible-talk --example verse-text-ask: PASS. Internal: nothing for the Governor to look at. For the rig memory: nothing" was written on "mw-gq6.1" after its newest commit
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin

  # mw-gq6.838: an example the branch deletes has no grind to evaluate it with
  # (the verse-ask grind's retirement), so it is not asked for a PASS line.
  Scenario: A branch that deletes a grind example is not asked for a live eval line
    Given the session of "mw-gq6.1" reported a plain success
    And the target branch of the rig holds the grind example "grinds/examples/bible-talk/verse-text-ask.json", and the branch of "mw-gq6.1" is rebased onto it
    And a commit on the branch of "mw-gq6.1" deletes the grind example "grinds/examples/bible-talk/verse-text-ask.json"
    And a formula was poured for "mw-gq6.1" and every step, the closing-comment step too, is closed
    And the comment "Retired the grind. Internal: nothing for the Governor to look at. For the rig memory: nothing" was written on "mw-gq6.1" after its newest commit
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And the printed report says "bible-talk/verse-text-ask deleted, not evaluated"

  # mw-gq6.740: `npm install github:<owner>/<repo>#<sha>` writes git+ssh:// into
  # package-lock.json, which a machine with no GitHub key cannot install. A branch
  # that adds such a line is turned away, naming the file, the count and the sed.
  Scenario: A branch that adds a git+ssh line to a lockfile is not landed
    Given the session of "mw-gq6.1" reported a plain success
    And a commit on the branch of "mw-gq6.1" writes "package-lock.json" holding 2 git+ssh lines
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is not closed
    And the story "mw-gq6.1" is held blocked
    And the story "mw-gq6.1" carries a comment quoting: package-lock.json has 2 added line(s) with git+ssh://
    And the story "mw-gq6.1" carries a comment quoting: sed -i 's#git+ssh://git@github.com/#git+https://github.com/#g' package-lock.json
    And the report says it stopped for "lockfile-ssh"
    And the rig's tests were run 0 times

  Scenario: A branch that adds a git+https line to a lockfile lands
    Given the session of "mw-gq6.1" reported a plain success
    And a commit on the branch of "mw-gq6.1" writes "package-lock.json" holding 0 git+ssh lines
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin

  Scenario: A branch that leaves the git+ssh lines the target already holds lands
    Given the target branch of the rig holds "package-lock.json" with 2 git+ssh lines, and the branch of "mw-gq6.1" is rebased onto it
    And the session of "mw-gq6.1" reported a plain success
    And a commit on the branch of "mw-gq6.1" appends a line to "package-lock.json"
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin

  # mw-gq6.1713: mw-1l901so.2 landed one chapter under a marker that said so. A
  # branch that adds such a line is not landed unless the closing comment has an
  # 'Accepted gap:' line.
  Scenario: A branch that adds a line saying the work is unfinished is not landed
    Given the session of "mw-gq6.1" reported a plain success
    And a commit on the branch of "mw-gq6.1" adds the line "// <marker>: only John 3" to "grinds/enduringword.go"
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is not closed
    And the story "mw-gq6.1" carries a comment quoting: grinds/enduringword.go:3
    And the report says it stopped for "unfinished-mark"
    And the rig's tests were run 0 times

  Scenario: A branch that adds such a line lands when the closing comment accepts the gap
    Given the session of "mw-gq6.1" reported a plain success
    And a commit on the branch of "mw-gq6.1" adds the line "// <marker>: only John 3" to "grinds/enduringword.go"
    And a formula was poured for "mw-gq6.1" and every step, the closing-comment step too, is closed
    And the comment "Built John 3 only.\nAccepted gap: the Mayor files the other chapters as .4.\nInternal: nothing for the Governor to look at\nFor the rig memory:\nnothing" was written on "mw-gq6.1" after its newest commit
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin

  Scenario: A formula step the session never closed stops the close-out
    Given the session of "mw-gq6.1" reported a plain success
    And a formula was poured for "mw-gq6.1" and one of its steps is still open
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is not closed
    And the story "mw-gq6.1" is open, unclaimed and carries no run state label
    And the story "mw-gq6.1" carries a comment quoting: formula step
    And the report says it stopped for "open-steps"
    And the last ledger line holds:
      | not landed (open-steps): |

  # mw-gq6.398: the Builder wrote its closing comment and left only the step that
  # says so open. The comment is the proof the step asks for, so mw closes it.
  Scenario: A story whose only open step is the closing-comment step, with the closing comment written after its last commit, lands
    Given the session of "mw-gq6.1" reported a plain success
    And a formula was poured for "mw-gq6.1" and only the closing-comment step is still open
    And a closing comment with "HOW TO CHECK IT" and "For the rig memory:" was written on "mw-gq6.1" after its newest commit
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And the story "mw-gq6.1" is closed
    And the last ledger line holds:
      | closed the closing-comment step: the comment is on the story |

  Scenario: A story with the closing-comment step open and no closing comment still stops for open steps
    Given the session of "mw-gq6.1" reported a plain success
    And a formula was poured for "mw-gq6.1" and only the closing-comment step is still open
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is not closed
    And the report says it stopped for "open-steps"

  Scenario: A closing comment written before the last commit does not close the closing-comment step
    Given the session of "mw-gq6.1" reported a plain success
    And a formula was poured for "mw-gq6.1" and only the closing-comment step is still open
    And a closing comment with "HOW TO CHECK IT" and "For the rig memory:" was written on "mw-gq6.1" before its newest commit
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the report says it stopped for "open-steps"

  # mw-gq6.630: a Builder can close the closing-comment step and leave a comment
  # that is not one ('•', mw-5r3p30.634): the close-out asks for the comment
  # itself, not for the step to be closed, and hands the story back to be mended.
  # A comment that long is not a stub; a stub is held (mw-gq6.1045, below).
  Scenario: A story whose closing-comment step is closed but whose only comment after its newest commit is not a closing comment is handed back
    Given the session of "mw-gq6.1" reported a plain success
    And a formula was poured for "mw-gq6.1" and every step, the closing-comment step too, is closed
    And the comment "Built it, and the tests pass, but I forgot the closing sections." was written on "mw-gq6.1" after its newest commit
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is not closed
    And the report says it stopped for "no-closing-comment"
    And the printed report says "no closing comment"
    And the story "mw-gq6.1" carries a comment quoting: takes it as attempt 1
    And the worktree of "mw-gq6.1" is still there

  # mw-gq6.1045: 'bd comments add <id> - <<EOF' posts a literal '-' (bd has no
  # stdin dash). The session ended believing it had closed; a new attempt would
  # redo finished work, so the story is held for the Mayor, with the reason.
  Scenario: A story whose only comment after its newest commit is a one-byte stub is held, not given another attempt
    Given the session of "mw-gq6.1" reported a plain success
    And a formula was poured for "mw-gq6.1" and every step, the closing-comment step too, is closed
    And the comment "-" was written on "mw-gq6.1" after its newest commit
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is not closed
    And the story "mw-gq6.1" is held, not open
    And the report says it stopped for "closing-comment-stub"
    And the printed report says "the newest comment is '-' (1 byte): bd comments add takes -f <file>, not -"
    And the story "mw-gq6.1" carries a comment quoting: bd comments add takes -f <file>, not -
    And the story "mw-gq6.1" carries a comment quoting: HELD: the formula of mw-gq6.1 is finished
    And the worktree of "mw-gq6.1" is still there

  Scenario: A bullet left as the closing comment is a stub too
    Given the session of "mw-gq6.1" reported a plain success
    And a formula was poured for "mw-gq6.1" and every step, the closing-comment step too, is closed
    And the comment "•" was written on "mw-gq6.1" after its newest commit
    When mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is held, not open
    And the report says it stopped for "closing-comment-stub"

  Scenario: A story with no comment at all and every step closed is handed back for its closing comment
    Given the session of "mw-gq6.1" reported a plain success
    And a formula was poured for "mw-gq6.1" and every step, the closing-comment step too, is closed
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the report says it stopped for "no-closing-comment"

  # mw-gq6.711: a closing comment that says an acceptance criterion holds only in
  # part, is not met or was not run is not a landing: Refused, the story handed back.
  Scenario: A closing comment that says an acceptance criterion holds only in part is refused
    Given the session of "mw-gq6.1" reported a plain success
    And a formula was poured for "mw-gq6.1" and every step, the closing-comment step too, is closed
    And the comment "AC1 holds. AC2 holds only in small part. Internal: nothing for the Governor to look at. For the rig memory: nothing" was written on "mw-gq6.1" after its newest commit
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is not closed
    And the report says it stopped for "unmet-criterion"
    And the printed report says "AC2 holds only in small part"

  Scenario: A story with every step closed and a real closing comment after its newest commit lands
    Given the session of "mw-gq6.1" reported a plain success
    And a formula was poured for "mw-gq6.1" and every step, the closing-comment step too, is closed
    And a closing comment with "HOW TO CHECK IT" and "For the rig memory:" was written on "mw-gq6.1" after its newest commit
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And the story "mw-gq6.1" is closed

  Scenario: Any other open step still stops the close-out, closing comment or not
    Given the session of "mw-gq6.1" reported a plain success
    And a formula was poured for "mw-gq6.1" and one of its steps is still open
    And a closing comment with "HOW TO CHECK IT" and "For the rig memory:" was written on "mw-gq6.1" after its newest commit
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is not closed
    And the report says it stopped for "open-steps"

  # mw-gq6.1436: a story the Mayor closed out by comment, whose claim was given
  # back and whose fresh formula is all open, lands on his word with no session.
  Scenario: A story with open steps and a closing comment lands on the Mayor's word, --met-by-mayor
    Given the session of "mw-gq6.1" reported a plain success
    And a formula was poured for "mw-gq6.1" and one of its steps is still open
    And a closing comment with "HOW TO CHECK IT" and "For the rig memory:" was written on "mw-gq6.1" after its newest commit
    And mw next is run with --met-by-mayor "read the closing comment and ran the tests"
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And the story "mw-gq6.1" is closed

  # mw-gq6.1498: the story was given back open by its refusal, and the Mayor's
  # close-out waits (for the gate lock). A dispatch that runs meanwhile, here or
  # on another host, must not take it again as a fresh attempt.
  Scenario: A story under a waiting --no-dispatch landing on the Mayor's word is not dispatched again, and no attempt is spent
    Given the story "mw-gq6.1" was started once
    And the claim on "mw-gq6.1" was given back by its refused close-out
    And the session of "mw-gq6.1" reported a plain success
    And a formula was poured for "mw-gq6.1" and one of its steps is still open
    And a closing comment with "HOW TO CHECK IT" and "For the rig memory:" was written on "mw-gq6.1" after its newest commit
    And mw next is run with --met-by-mayor "read the closing comment and ran the tests"
    And a dispatch tick runs once the close-out of "mw-gq6.1" has left its mark
    When mw closes out "mw-gq6.1"
    Then that dispatch started nothing and named "mw-gq6.1" as being landed by the Mayor
    And the work of "mw-gq6.1" is on "main" at the rig's origin
    And the story "mw-gq6.1" is closed

  # mw-gq6.1656: a close-out forwarded to a Boost races that Boost's dispatch. The
  # dispatch read the story before the close-out's mark was written; it must look
  # again just before it claims, and pass the story over.
  Scenario: A dispatch that read the story before the closing-out mark passes it over at the claim, and no attempt is spent
    Given the story "mw-gq6.1" was started once
    And the claim on "mw-gq6.1" was given back by its refused close-out
    And the session of "mw-gq6.1" reported a plain success
    And a formula was poured for "mw-gq6.1" and one of its steps is still open
    And mw next is run with --met-by-mayor "read the closing comment and ran the tests"
    And a dispatch tick that read "mw-gq6.1" before its mark runs once the close-out of "mw-gq6.1" has left its mark
    When mw closes out "mw-gq6.1"
    Then that dispatch started nothing and named "mw-gq6.1" as being landed by the Mayor
    And the story "mw-gq6.1" still records attempt 1 and carries no closing-out mark

  # mw-gq6.1656: the other half. A close-out of attempt 1 that finds attempt 2
  # started while it ran must stop and touch nothing of attempt 2: not its
  # formula, not its session.
  Scenario: A closing-out that finds a newer attempt started while it ran stops, judges no steps and closes no session
    Given the story "mw-gq6.1" was started once
    And the session of "mw-gq6.1" reported a plain success
    And a formula was poured for "mw-gq6.1" and one of its steps is still open
    And attempt 2 of "mw-gq6.1" is started once the close-out has read the story
    When mw closes out "mw-gq6.1"
    Then the report says it stopped for "attempt-moved"
    And the report's reason names attempts 1 and 2
    And the session of "mw-gq6.1" was not closed
    And the formula poured for "mw-gq6.1" is still open

  Scenario: A story whose Mayor's landing ended is not held by it, and its attempts are as they were
    Given the story "mw-gq6.1" was started once
    And the session of "mw-gq6.1" reported a plain success
    And a formula was poured for "mw-gq6.1" and one of its steps is still open
    And mw next is run with --met-by-mayor "read the closing comment and ran the tests"
    When mw closes out "mw-gq6.1"
    Then the report says it stopped for "open-steps"
    And the story "mw-gq6.1" still records attempt 1 and carries no closing-out mark

  Scenario: A story with open steps and no closing comment is still refused with the Mayor's word, and the refusal names his flags
    Given the session of "mw-gq6.1" reported a plain success
    And a formula was poured for "mw-gq6.1" and one of its steps is still open
    And mw next is run with --met-by-mayor "read the closing comment and ran the tests"
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the report says it stopped for "open-steps"
    And the story "mw-gq6.1" carries a comment quoting: --rescoped-by-mayor

  # mw-gq6.341: a session that wrote its work and left a step open is not waiting
  # for a person. The claim is given back with the stop, so the next dispatch
  # tick takes the story as attempt 2 and keeps the first attempt's branch.
  Scenario: A story stopped for open steps is taken again by the next dispatch as attempt 2
    Given the story "mw-gq6.1" was started once
    And the session of "mw-gq6.1" reported a plain success
    And a formula was poured for "mw-gq6.1" and one of its steps is still open
    When mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is not closed
    And the story "mw-gq6.1" is open, unclaimed and carries no run state label
    And the report says it stopped for "open-steps"
    And the story "mw-gq6.1" carries a comment quoting: takes it as attempt 2
    And the worktree of "mw-gq6.1" is still there
    When the next dispatch tick runs with the leftovers kept
    Then one session was started again, for "mw-gq6.1"
    And the story "mw-gq6.1" records attempt 2
    And the first attempt's branch of "mw-gq6.1" is kept

  # mw-1ljpo9.6: a session that never finishes is stopped by its harness at the
  # turn cap (--max-turns). It is not waiting for a person: the claim is given
  # back with the note, and the next attempt keeps its branch.
  Scenario: A session stopped at its turn cap is given back, and its branch kept for the next attempt
    Given the story "mw-gq6.1" was started once
    And the session of "mw-gq6.1" reported this result:
      """
      {
        "type": "result",
        "subtype": "error_max_turns",
        "is_error": true,
        "num_turns": 121,
        "duration_ms": 5400000,
        "session_id": "s-cap",
        "total_cost_usd": 14.20,
        "usage": {"input_tokens": 10, "output_tokens": 20, "cache_read_input_tokens": 23000}
      }
      """
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is not closed
    And the report says it stopped for "turn-cap"
    And the story "mw-gq6.1" is open, unclaimed and carries no run state label
    And the story "mw-gq6.1" carries a comment quoting: capped at 121 turns
    And the story "mw-gq6.1" carries a comment quoting: takes it as attempt 2
    And the last ledger line holds:
      | not landed (turn-cap): |
    And the worktree of "mw-gq6.1" is still there
    When the next dispatch tick runs with the leftovers kept
    Then one session was started again, for "mw-gq6.1"
    And the story "mw-gq6.1" records attempt 2
    And the first attempt's branch of "mw-gq6.1" is kept

  # mw-gq6.595: the close-out turns of a Builder count against the cap, so a story
  # whose closing comment is written and whose gate is green can be cut at the cap.
  # That is done work: it lands, and the ledger says it was cut at the cap.
  Scenario: A session stopped at its turn cap after its closing comment, with the rig's tests green, lands
    Given the story "mw-gq6.1" was started once
    And the session of "mw-gq6.1" reported this result:
      """
      {"type": "result", "subtype": "error_max_turns", "is_error": true, "num_turns": 121, "session_id": "s-cap"}
      """
    And a closing comment with "Internal: nothing for the Governor to look at" and "For the rig memory:" was written on "mw-gq6.1" after its newest commit
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And the story "mw-gq6.1" is closed
    And the last ledger line holds:
      | landed on main            |
      | landed after the turn cap |

  Scenario: A session stopped at its turn cap after its closing comment, with the rig's tests failing, is still given back
    Given the story "mw-gq6.1" was started once
    And the session of "mw-gq6.1" reported this result:
      """
      {"type": "result", "subtype": "error_max_turns", "is_error": true, "num_turns": 121, "session_id": "s-cap"}
      """
    And a closing comment with "Internal: nothing for the Governor to look at" and "For the rig memory:" was written on "mw-gq6.1" after its newest commit
    And the rig's tests fail, saying "FAIL: TestSomething"
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is not closed
    And the report says it stopped for "turn-cap"
    And the story "mw-gq6.1" carries a comment quoting: capped at 121 turns

  Scenario: A session stopped at its turn cap whose closing comment came before its newest commit is still given back
    Given the story "mw-gq6.1" was started once
    And the session of "mw-gq6.1" reported this result:
      """
      {"type": "result", "subtype": "error_max_turns", "is_error": true, "num_turns": 121, "session_id": "s-cap"}
      """
    And a closing comment with "Internal: nothing for the Governor to look at" and "For the rig memory:" was written on "mw-gq6.1" before its newest commit
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is not closed
    And the report says it stopped for "turn-cap"

  # mw-gq6.393: the give-back that follows an open-steps stop met a passing fault
  # of the beads server on the desktop and the story kept its claim. A give-back
  # that fails that way is tried again, as the reads and the other writes are.
  Scenario: The claim give-back of an open-steps stop meets a passing fault and is tried again
    Given the story "mw-gq6.1" was started once
    And the session of "mw-gq6.1" reported a plain success
    And a formula was poured for "mw-gq6.1" and one of its steps is still open
    And the next 2 give-backs of the claim on "mw-gq6.1" fail, saying: dolt server unreachable
    When mw closes out "mw-gq6.1"
    Then the report says it stopped for "open-steps"
    And the story "mw-gq6.1" is open and unclaimed
    And the story "mw-gq6.1" carries a comment quoting: takes it as attempt 2
    And the printed report says "give-back of the claim on mw-gq6.1 failed (dolt server unreachable), retried"

  Scenario: The claim give-back of an open-steps stop keeps meeting the fault and says so
    Given the story "mw-gq6.1" was started once
    And the session of "mw-gq6.1" reported a plain success
    And a formula was poured for "mw-gq6.1" and one of its steps is still open
    And the next 9 give-backs of the claim on "mw-gq6.1" fail, saying: dolt server unreachable
    When mw closes out "mw-gq6.1"
    Then the report says it stopped for "open-steps"
    And the story "mw-gq6.1" keeps its claim
    And the story "mw-gq6.1" carries a comment quoting: the claim was not given back
    And the printed report says "dolt server unreachable"

  # mw-gq6.438: the formula a story's session worked is closed when the
  # close-out settles what became of the story, so no step of an ended session
  # is left open to pad every open count.
  Scenario: A landed story's formula is closed with it
    Given the session of "mw-gq6.1" reported a plain success
    And a formula was poured for "mw-gq6.1" and its session closed 3 of its 3 steps
    And a closing comment with "Internal: nothing for the Governor to look at" and "For the rig memory:" was written on "mw-gq6.1" after its newest commit
    When mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is closed
    And nothing of the formula poured for "mw-gq6.1" is left open, its root and 0 steps closed saying "mw-gq6.1 landed"
    And the printed report says "formula closed f-mol-1"

  Scenario: A refused story's formula is closed, the steps its session left open with it
    Given the session of "mw-gq6.1" reported a plain success
    And a formula was poured for "mw-gq6.1" and its session closed 1 of its 3 steps
    When mw closes out "mw-gq6.1"
    Then the report says it stopped for "open-steps"
    And the story "mw-gq6.1" is not closed
    And nothing of the formula poured for "mw-gq6.1" is left open, its root and 2 steps closed saying "mw-gq6.1 was not landed (open-steps)"

  Scenario: A story refused for failing tests has its formula closed too
    Given the session of "mw-gq6.1" reported a plain success
    And a formula was poured for "mw-gq6.1" and its session closed 3 of its 3 steps
    And a closing comment with "Internal: nothing for the Governor to look at" and "For the rig memory:" was written on "mw-gq6.1" after its newest commit
    And the rig's tests fail, saying "undefined: Ledger"
    When mw closes out "mw-gq6.1"
    Then the report says it stopped for "tests-fail"
    And nothing of the formula poured for "mw-gq6.1" is left open, its root and 0 steps closed saying "mw-gq6.1 was not landed (tests-fail)"

  Scenario: The target branch moved on the origin while the story was worked
    Given the other host landed its own work on "main" while "mw-gq6.1" was worked
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And the other host's work is still on "main" at the rig's origin
    And it landed as a merge commit
    And the rig's tests were run 2 times
    And the story "mw-gq6.1" is closed

  # mw-svhwiaj.53: mw check has run the tests at the commit the worktree is at, and
  # the merged result, which is what lands, is tested whole whatever they say.
  Scenario: A story mw check passed is tested once more, on the merged result, when the target has moved
    Given the session of "mw-gq6.1" reported a plain success
    When a session checks "mw-gq6.1"
    Then the check passes
    Given the other host landed its own work on "main" while "mw-gq6.1" was worked
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And the other host's work is still on "main" at the rig's origin
    And it landed as a merge commit
    And the rig's tests were run 2 times
    And the last ledger line holds:
      | tested by mw check at                   |
      | the merged result was tested by mw next |
    And the last ledger line does not say "mw next re-ran the rig's tests"

  Scenario: A story mw check passed that fails once the moved target is merged in is not landed
    Given the rig's tests fail only once "main" is merged in
    And the session of "mw-gq6.1" reported a plain success
    When a session checks "mw-gq6.1"
    Then the check passes
    Given the other host landed its own work on "main" while "mw-gq6.1" was worked
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is not closed
    And the last ledger line holds:
      | not landed (merged-tests-fail): |

  Scenario: A story mw check passed is tested in its worktree when the target has not moved
    Given the session of "mw-gq6.1" reported a plain success
    When a session checks "mw-gq6.1"
    And mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And it landed as a fast-forward
    And the rig's tests were run 2 times
    And the last ledger line does not say "tested by mw check"

  Scenario: The push is rejected once and then succeeds
    Given the other host lands its own work the moment mw first tries to push
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And the other host's work is still on "main" at the rig's origin
    And mw pushed twice and forced nothing
    And the story "mw-gq6.1" is closed

  Scenario: A push that fails once on a transient fault at the remote succeeds on the next try
    Given the origin fails the first push with a transient fault at the remote, then accepts it, saying:
      """
      remote: fatal error in commit_refs
      ! [remote rejected] HEAD -> main (failure)
      """
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And mw pushed twice and forced nothing
    And the run of "mw-gq6.1" holds no landing error
    And the story "mw-gq6.1" is closed

  Scenario: A push that keeps failing on a transient fault at the remote is landing-failed once its tries run out
    Given the origin fails every push with a transient fault at the remote, saying:
      """
      remote: fatal error in commit_refs
      ! [remote rejected] HEAD -> main (failure)
      """
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is held blocked
    And the story "mw-gq6.1" is not closed
    And the report says it stopped for "landing-failed"
    And the run of "mw-gq6.1" holds a landing error with every line the origin said
    And the landing error of "mw-gq6.1" says it was tried 4 times

  Scenario: A branch that conflicts only in a file the rig lists is merged by the trim-safe driver, tested together, and lands
    Given the rig's file in the vault lists "ATTRIBUTION.md" to be merged by union
    And the other host landed the file "ATTRIBUTION.md" holding "the other host credits this" on "main"
    And "mw-gq6.1" wrote the file "ATTRIBUTION.md" holding "the story credits that"
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And the file "ATTRIBUTION.md" on "main" at the rig's origin holds the lines "the other host credits this" and "the story credits that"
    And it landed as a merge commit
    And the rig's tests were run 2 times
    And the story "mw-gq6.1" is closed
    And that mail's body holds:
      | trim-merged: ATTRIBUTION.md |

  Scenario: A branch that conflicts only in a generated file the rig lists has the file's generator run on the merge, tested together, and lands
    Given the rig's file in the vault regenerates "docs/gen.txt" by "echo regenerated > docs/gen.txt"
    And the other host landed the file "docs/gen.txt" holding "the other host's row" on "main"
    And "mw-gq6.1" wrote the file "docs/gen.txt" holding "the story's row"
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And the file "docs/gen.txt" on "main" at the rig's origin holds the lines "regenerated" and "regenerated"
    And it landed as a merge commit
    And the rig's tests were run 2 times
    And the story "mw-gq6.1" is closed
    And that mail's body holds:
      | regenerated docs/gen.txt by echo regenerated > docs/gen.txt |

  Scenario: A branch that conflicts in a file the rig does not list is sent back as before
    Given the rig's file in the vault lists "CLAUDE.md" to be merged by union
    And the other host landed the file "ATTRIBUTION.md" holding "the other host credits this" on "main"
    And "mw-gq6.1" wrote the file "ATTRIBUTION.md" holding "the story credits that"
    And the session of "mw-gq6.1" was the first that dispatch started for it
    And the session of "mw-gq6.1" reported a plain success
    And mw next is running in the session of "mw-gq6.1"
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is recorded as sent back to rebase
    And the last ledger line holds:
      | not landed (merge-conflict): |

  Scenario: A branch that conflicts in a listed file and an unlisted one is sent back whole
    Given the rig's file in the vault lists "ATTRIBUTION.md" to be merged by union
    And the other host landed a change to the same file as "mw-gq6.1" on "main"
    And the other host landed the file "ATTRIBUTION.md" holding "the other host credits this" on "main"
    And "mw-gq6.1" wrote the file "ATTRIBUTION.md" holding "the story credits that"
    And the session of "mw-gq6.1" was the first that dispatch started for it
    And the session of "mw-gq6.1" reported a plain success
    And mw next is running in the session of "mw-gq6.1"
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is recorded as sent back to rebase
    And the last ledger line holds:
      | not landed (merge-conflict): |

  Scenario: A branch that conflicts with the moved target is sent back once to a fresh Builder to rebase
    Given the other host landed a change to the same file as "mw-gq6.1" on "main"
    And the session of "mw-gq6.1" was the first that dispatch started for it
    And the session of "mw-gq6.1" reported a plain success
    And mw next is running in the session of "mw-gq6.1"
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is not closed
    And a fresh session is running for "mw-gq6.1" in its worktree, told to rebase onto "origin/main"
    And the story "mw-gq6.1" is recorded as sent back to rebase
    And the story "mw-gq6.1" carries a comment quoting: send-back 1 of 3
    And the report says "mw-gq6.1" was sent back to rebase
    And the last ledger line holds:
      | not landed (merge-conflict): |
      | sent back to rebase          |
    And the worktree of "mw-gq6.1" is still there
    And 2 sessions were ever started for "mw-gq6.1"
    And the attempts counted on "mw-gq6.1" come to 2

  Scenario: A branch that conflicts with the moved target is sent back without a run of the rig's tests
    Given the other host landed a change to the same file as "mw-gq6.1" on "main"
    And the session of "mw-gq6.1" was the first that dispatch started for it
    And the session of "mw-gq6.1" reported a plain success
    And mw next is running in the session of "mw-gq6.1"
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is recorded as sent back to rebase
    And the rig's tests were run 0 times

  Scenario: A conflicted branch on a host with no room is handed back without a run of the rig's tests
    Given the other host landed a change to the same file as "mw-gq6.1" on "main"
    And the session of "mw-gq6.1" was the first that dispatch started for it
    And the session of "mw-gq6.1" reported a plain success
    And mw next is running in the session of "mw-gq6.1"
    And the host has 1500 MB of memory free
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" carries a comment quoting: handed mw-gq6.1 back (host-busy)
    And the rig's tests were run 0 times
    And 1 sessions were ever started for "mw-gq6.1"
    Given the host has 8000 MB of memory free
    When mw closes out "mw-gq6.1" a second time
    Then a fresh session is running for "mw-gq6.1" in its worktree, told to rebase onto "origin/main"
    And the story "mw-gq6.1" is recorded as sent back to rebase
    And the rig's tests were run 0 times
    And 2 sessions were ever started for "mw-gq6.1"

  Scenario: A story sent back to rebase lands once its branch is rebased cleanly
    Given the other host landed a change to the same file as "mw-gq6.1" on "main"
    And the session of "mw-gq6.1" reported a plain success
    And mw next is running in the session of "mw-gq6.1"
    When mw closes out "mw-gq6.1"
    Given the session sent back rebases the branch of "mw-gq6.1" onto "origin/main" and commits the resolution
    When mw closes out "mw-gq6.1" a second time
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And the file of "mw-gq6.1" on "main" at the rig's origin keeps the other host's line too
    And it landed as a fast-forward
    And the story "mw-gq6.1" is closed
    And 2 sessions were ever started for "mw-gq6.1"

  Scenario: A second conflict stops with a plain message and starts no third session
    Given the other host landed a change to the same file as "mw-gq6.1" on "main"
    And the session of "mw-gq6.1" reported a plain success
    And mw next is running in the session of "mw-gq6.1"
    When mw closes out "mw-gq6.1"
    Given the session sent back for "mw-gq6.1" ends without rebasing
    When mw closes out "mw-gq6.1" a second time
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is held blocked
    And the report says it stopped for "merge-conflict"
    And the story "mw-gq6.1" carries a comment quoting: it was sent back once to rebase already
    And the worktree of "mw-gq6.1" is still there
    And 2 sessions were ever started for "mw-gq6.1"

  Scenario: A conflict against the same target head as the last send-back stops at once, saying the head has not moved
    Given the other host landed a change to the same file as "mw-gq6.1" on "main"
    And the session of "mw-gq6.1" was the first that dispatch started for it
    And the session of "mw-gq6.1" reported a plain success
    And mw next is running in the session of "mw-gq6.1"
    When mw closes out "mw-gq6.1"
    Given the session sent back for "mw-gq6.1" ends without rebasing
    When mw closes out "mw-gq6.1" a second time
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is held blocked
    And the report says it stopped for "merge-conflict"
    And the story "mw-gq6.1" carries a comment quoting: has not moved since
    And the sends back to rebase counted on "mw-gq6.1" come to 1
    And 2 sessions were ever started for "mw-gq6.1"

  Scenario: A conflicted branch is sent back again each time the target moved, three times in all, and a fourth conflict stops
    Given the other host landed a change to the same file as "mw-gq6.1" on "main"
    And the session of "mw-gq6.1" was the first that dispatch started for it
    And the session of "mw-gq6.1" reported a plain success
    And mw next is running in the session of "mw-gq6.1"
    When mw closes out "mw-gq6.1"
    Then the sends back to rebase counted on "mw-gq6.1" come to 1
    Given the session sent back for "mw-gq6.1" ends without rebasing
    And the other host lands another change on "main"
    When mw closes out "mw-gq6.1" a second time
    Then a fresh session is running for "mw-gq6.1" in its worktree, told to rebase onto "origin/main"
    And the sends back to rebase counted on "mw-gq6.1" come to 2
    Given the session sent back for "mw-gq6.1" ends without rebasing
    And the other host lands another change on "main"
    When mw closes out "mw-gq6.1" a third time
    Then a fresh session is running for "mw-gq6.1" in its worktree, told to rebase onto "origin/main"
    And the sends back to rebase counted on "mw-gq6.1" come to 3
    Given the session sent back for "mw-gq6.1" ends without rebasing
    And the other host lands another change on "main"
    When mw closes out "mw-gq6.1" a fourth time
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is held blocked
    And the report says it stopped for "merge-conflict"
    And the story "mw-gq6.1" carries a comment quoting: sent back to rebase 3 times already
    And a mail with the subject "Blocked: The story mw-gq6.1" holds:
      | sent back to rebase 3 times already |
      | a person's to resolve               |
    And the sends back to rebase counted on "mw-gq6.1" come to 3
    And 4 sessions were ever started for "mw-gq6.1"

  Scenario: A branch that merges cleanly but fails the rig's tests together is sent back once to fix them
    Given the other host landed its own work on "main" while "mw-gq6.1" was worked
    And the rig's tests fail only once "main" is merged in
    And the session of "mw-gq6.1" was the first that dispatch started for it
    And the session of "mw-gq6.1" reported a plain success
    And mw next is running in the session of "mw-gq6.1"
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is not closed
    And the worktree of "mw-gq6.1" already has "main" merged in
    And a fresh session is running for "mw-gq6.1" in its worktree, told to fix the merged tests
    And the story "mw-gq6.1" is recorded as sent back to fix the merged tests
    And the story "mw-gq6.1" carries a comment quoting: sent back once, as attempt 2
    And the report says "mw-gq6.1" was sent back to fix the merged tests
    And the last ledger line holds:
      | not landed (merged-tests-fail): |
      | sent back as attempt 2          |
    And the worktree of "mw-gq6.1" is still there
    And 2 sessions were ever started for "mw-gq6.1"
    And the attempts counted on "mw-gq6.1" come to 2

  Scenario: A story sent back to fix the merged tests lands once the fix is committed
    Given the other host landed its own work on "main" while "mw-gq6.1" was worked
    And the rig's tests fail only once "main" is merged in
    And the session of "mw-gq6.1" reported a plain success
    And mw next is running in the session of "mw-gq6.1"
    When mw closes out "mw-gq6.1"
    Given the session sent back fixes the merged tests of "mw-gq6.1" and commits the fix
    When mw closes out "mw-gq6.1" a second time
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And the story "mw-gq6.1" is closed
    And 2 sessions were ever started for "mw-gq6.1"

  Scenario: A second merged-tests-fail stops with a plain message and starts no third session
    Given the other host landed its own work on "main" while "mw-gq6.1" was worked
    And the rig's tests fail only once "main" is merged in
    And the session of "mw-gq6.1" reported a plain success
    And mw next is running in the session of "mw-gq6.1"
    When mw closes out "mw-gq6.1"
    Given the session sent back for "mw-gq6.1" ends without fixing the merged tests
    When mw closes out "mw-gq6.1" a second time
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is held blocked
    And the report says it stopped for "merged-tests-fail"
    And the story "mw-gq6.1" carries a comment quoting: second merged-tests-fail
    And the last ledger line holds:
      | not landed (merged-tests-fail): |
      | second merged-tests-fail        |
    And the worktree of "mw-gq6.1" is still there
    And 2 sessions were ever started for "mw-gq6.1"

  # mw-gq6.645: the tests that failed on the merged result are run by name on the
  # target branch alone, before the story is blamed.
  Scenario: A merged result that fails only because main fails the same test holds the story on a new held bug
    Given the other host landed its own work on "main" while "mw-gq6.1" was worked
    And the rig's tests fail, saying "--- FAIL: TestTogether (0.01s)", only once "main" is merged in
    And the rig has a named-tests command that fails on main alone, saying "--- FAIL: TestTogether"
    And the session of "mw-gq6.1" was the first that dispatch started for it
    And the session of "mw-gq6.1" reported a plain success
    And mw next is running in the session of "mw-gq6.1"
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is not closed
    And the named-tests command was run once, given: TestTogether
    And the story "mw-gq6.1" is held on main's red, waiting on a new held bug naming "TestTogether"
    And the report says "mw-gq6.1" was held on main's red, not sent back
    And a mail with the subject "Main is red: The story mw-gq6.1" holds:
      | main is red: TestTogether, carried by |
    And the last ledger line holds:
      | not landed (main-red): |
      | main alone fails TestTogether too (checked in |
      | TestTogether: fails on main too |
    And the story "mw-gq6.1" carries a comment quoting: Main is red
    And the worktree of "mw-gq6.1" is still there
    And 1 sessions were ever started for "mw-gq6.1"
    And the attempts counted on "mw-gq6.1" come to 1

  # mw-gq6.1395: main's failure on a host that is not the home may be the host's (a
  # tool a cloud box lacks), so the home is asked to run them by name too.
  Scenario: A failure main has on a host that is not the home, and the home passes, is held as that host's gap
    Given the vault names "laptop" as the home
    And the other host landed its own work on "main" while "mw-gq6.1" was worked
    And the rig's tests fail, saying "--- FAIL: TestRunBook (0.01s)", only once "main" is merged in
    And the rig has a named-tests command that fails on main alone, saying "--- FAIL: TestRunBook\n    runbook_test.go:41: no ffmpeg"
    And the home "laptop" passes the failing tests when they are run by name there
    And the session of "mw-gq6.1" was the first that dispatch started for it
    And the session of "mw-gq6.1" reported a plain success
    And mw next is running in the session of "mw-gq6.1"
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is not closed
    And "laptop" was asked to run by name: TestRunBook
    And the story "mw-gq6.1" is held as a host gap of "vps", waiting on a new held bug pathed to that host naming "TestRunBook"
    And no bug for main's red was filed
    And the report says "mw-gq6.1" was held as a host gap, not as main's red
    And a mail with the subject "Host gap: The story mw-gq6.1" holds:
      | host gap: vps: runbook_test.go:41: no ffmpeg |
      | laptop passes TestRunBook by name |
    And the last ledger line holds:
      | not landed (host-gap): |
      | TestRunBook: fails on vps only |
    And the attempts counted on "mw-gq6.1" come to 1

  Scenario: A failure main has on a host that is not the home, and the home fails it too, is main's red
    Given the vault names "laptop" as the home
    And the other host landed its own work on "main" while "mw-gq6.1" was worked
    And the rig's tests fail, saying "--- FAIL: TestTogether (0.01s)", only once "main" is merged in
    And the rig has a named-tests command that fails on main alone, saying "--- FAIL: TestTogether"
    And the home "laptop" fails the failing tests when they are run by name there, saying "--- FAIL: TestTogether"
    And the session of "mw-gq6.1" was the first that dispatch started for it
    And the session of "mw-gq6.1" reported a plain success
    And mw next is running in the session of "mw-gq6.1"
    When mw closes out "mw-gq6.1"
    Then "laptop" was asked to run by name: TestTogether
    And the story "mw-gq6.1" is held on main's red, waiting on a new held bug naming "TestTogether"
    And the report says "mw-gq6.1" was held on main's red, not sent back

  Scenario: A failure main has on a host that is not the home, when the home cannot be asked, is main's red as before
    Given the vault names "laptop" as the home
    And the other host landed its own work on "main" while "mw-gq6.1" was worked
    And the rig's tests fail, saying "--- FAIL: TestTogether (0.01s)", only once "main" is merged in
    And the rig has a named-tests command that fails on main alone, saying "--- FAIL: TestTogether"
    And the home "laptop" cannot be reached
    And the session of "mw-gq6.1" was the first that dispatch started for it
    And the session of "mw-gq6.1" reported a plain success
    And mw next is running in the session of "mw-gq6.1"
    When mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is held on main's red, waiting on a new held bug naming "TestTogether"
    And the last ledger line holds:
      | the failing tests were not run on laptop, so main's failure on vps is not told from the host's own gap |

  Scenario: A failure main has on the home itself is main's red and no other host is asked
    Given the vault names "vps" as the home
    And the other host landed its own work on "main" while "mw-gq6.1" was worked
    And the rig's tests fail, saying "--- FAIL: TestTogether (0.01s)", only once "main" is merged in
    And the rig has a named-tests command that fails on main alone, saying "--- FAIL: TestTogether"
    And the session of "mw-gq6.1" was the first that dispatch started for it
    And the session of "mw-gq6.1" reported a plain success
    And mw next is running in the session of "mw-gq6.1"
    When mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is held on main's red, waiting on a new held bug naming "TestTogether"
    And no other host was asked to run the failing tests

  Scenario: A merged result that fails a test an open bug names holds the story on that bug and files none
    Given the other host landed its own work on "main" while "mw-gq6.1" was worked
    And an open bug "Scorer fixtures raise wave.Error" names the failing test "TestTogether"
    And the rig's tests fail, saying "--- FAIL: TestTogether (0.01s)", only once "main" is merged in
    And the rig has a named-tests command that fails on main alone, saying "--- FAIL: TestTogether"
    And the session of "mw-gq6.1" was the first that dispatch started for it
    And the session of "mw-gq6.1" reported a plain success
    And mw next is running in the session of "mw-gq6.1"
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is held on main's red, waiting on the open bug "Scorer fixtures raise wave.Error"
    And the report says "mw-gq6.1" was held on main's red, not sent back
    And 1 sessions were ever started for "mw-gq6.1"
    And the attempts counted on "mw-gq6.1" come to 1

  # mw-gq6.1906: a held (deferred) bug that merely names the test is no carrier.
  Scenario: A merged result that fails a test only a held bug names is held on a new bug, not on the held one
    Given the other host landed its own work on "main" while "mw-gq6.1" was worked
    And a held bug "Layout of the every-book checks" names the failing test "TestTogether"
    And the rig's tests fail, saying "--- FAIL: TestTogether (0.01s)", only once "main" is merged in
    And the rig has a named-tests command that fails on main alone, saying "--- FAIL: TestTogether"
    And the session of "mw-gq6.1" was the first that dispatch started for it
    And the session of "mw-gq6.1" reported a plain success
    And mw next is running in the session of "mw-gq6.1"
    When mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is held on main's red, waiting on a new held bug naming "TestTogether"

  # mw-gq6.1906: a story titled for main's red is preferred to an older one that names the test.
  Scenario: A merged result that fails a test two open bugs name is held on the one titled for main's red
    Given the other host landed its own work on "main" while "mw-gq6.1" was worked
    And an open bug "Scorer fixtures raise wave.Error" names the failing test "TestTogether"
    And an open bug "[bug] main is red: TestTogether fails" names the failing test "TestTogether"
    And the rig's tests fail, saying "--- FAIL: TestTogether (0.01s)", only once "main" is merged in
    And the rig has a named-tests command that fails on main alone, saying "--- FAIL: TestTogether"
    And the session of "mw-gq6.1" was the first that dispatch started for it
    And the session of "mw-gq6.1" reported a plain success
    And mw next is running in the session of "mw-gq6.1"
    When mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is held on main's red, waiting on the open bug titled "[bug] main is red: TestTogether fails" and no bug was filed

  # mw-gq6.1908: a carrier that waits on the held story would never be released, so
  # the story would never run its close-out again.
  Scenario: A merged result that fails a test an open bug names, which waits on the story itself, is not held on that bug
    Given the other host landed its own work on "main" while "mw-gq6.1" was worked
    And an open bug "Scorer fixtures raise wave.Error" names the failing test "TestTogether"
    And that open bug waits on the story "mw-gq6.1"
    And the rig's tests fail, saying "--- FAIL: TestTogether (0.01s)", only once "main" is merged in
    And the rig has a named-tests command that fails on main alone, saying "--- FAIL: TestTogether"
    And the session of "mw-gq6.1" was the first that dispatch started for it
    And the session of "mw-gq6.1" reported a plain success
    And mw next is running in the session of "mw-gq6.1"
    When mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is held on main's red, waiting on a new held bug naming "TestTogether"
    And the story "mw-gq6.1" does not wait on that open bug
    And the story "mw-gq6.1" carries a comment quoting: was not taken as the carrier
    And that open bug carries a comment quoting: waits on mw-gq6.1
    And a mail with the subject "Main is red: The story mw-gq6.1" holds:
      | was not taken as the carrier |

  # mw-gq6.1911: a wait the tracker refuses leaves the story waiting on nothing, so it
  # is not held on main's red: held with no wait it is parked for good.
  Scenario: A merged result that fails a test an open bug names, when the tracker refuses the wait on that bug, is not held
    Given the other host landed its own work on "main" while "mw-gq6.1" was worked
    And an open bug "Scorer fixtures raise wave.Error" names the failing test "TestTogether"
    And the tracker refuses to make a story wait on another, saying "adding the blocker would create a cycle"
    And the rig's tests fail, saying "--- FAIL: TestTogether (0.01s)", only once "main" is merged in
    And the rig has a named-tests command that fails on main alone, saying "--- FAIL: TestTogether"
    And the session of "mw-gq6.1" was the first that dispatch started for it
    And the session of "mw-gq6.1" reported a plain success
    And mw next is running in the session of "mw-gq6.1"
    When mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is not held on main's red
    And the story "mw-gq6.1" does not wait on that open bug
    And the report says "mw-gq6.1" could not be made to wait on that open bug

  # mw-gq6.2209: a test only slow under load passes alone on both trees, so it is
  # no verdict on the story: the gate is run again and the story lands.
  Scenario: A merged result whose failing test passes alone on main and on the merged tree is run again and lands
    Given the other host landed its own work on "main" while "mw-gq6.1" was worked
    And the rig's tests fail, saying "--- FAIL: TestTogether (0.01s)", only the first time "main" is merged in
    And the rig has a named-tests command that passes on main alone
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And the story "mw-gq6.1" is closed
    And the named-tests command was run on main alone and on the merged tree, given: TestTogether
    And the last ledger line holds:
      | and so does the merged tree alone |
      | passed alone on the merged tree |

  Scenario: A merged result that fails a test main passes alone is sent back as before
    Given the other host landed its own work on "main" while "mw-gq6.1" was worked
    And the rig's tests fail, saying "--- FAIL: TestTogether (0.01s)", only once "main" is merged in
    And the rig has a named-tests command that passes on main alone and fails on the merged tree of "mw-gq6.1", saying "--- FAIL: TestTogether"
    And the session of "mw-gq6.1" was the first that dispatch started for it
    And the session of "mw-gq6.1" reported a plain success
    And mw next is running in the session of "mw-gq6.1"
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the named-tests command was run on main alone and on the merged tree, given: TestTogether
    And a fresh session is running for "mw-gq6.1" in its worktree, told to fix the merged tests
    And the story "mw-gq6.1" is recorded as sent back to fix the merged tests
    And the report says "mw-gq6.1" was sent back to fix the merged tests
    And the last ledger line holds:
      | not landed (merged-tests-fail): |
      | main alone passes TestTogether (checked in |
      | TestTogether: branch only |
    And the attempts counted on "mw-gq6.1" come to 2

  Scenario: A merged result that fails a test in a package the story did not touch is not put down to the story (mw-gq6.861)
    Given the other host landed its own work on "main" while "mw-gq6.1" was worked
    And the rig's tests fail, saying "--- FAIL: TestTogether (0.01s)\nFAIL\texample.com/rig/contrib", only once "main" is merged in
    And the rig has a named-tests command that passes on main alone and fails on the merged tree of "mw-gq6.1", saying "--- FAIL: TestTogether"
    And the session of "mw-gq6.1" was the first that dispatch started for it
    And the session of "mw-gq6.1" reported a plain success
    And mw next is running in the session of "mw-gq6.1"
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the last ledger line holds:
      | main alone passes TestTogether (checked in |
      | the failing tests are outside the story's files (example.com/rig/contrib |
    And the last ledger line does not say "the failure is the story's"

  Scenario: A push the origin refuses with a many-line error keeps the whole error beside the run
    Given the session of "mw-gq6.1" reported a plain success
    And the origin refuses every push, saying:
      """
      refusing to update refs/heads/main
      the branch is protected
      required status checks are expected
      contact an administrator
      fatal error in commit_refs
      """
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is not closed
    And the ledger holds exactly one line for "mw-gq6.1"
    And that ledger line holds only the first line of what the origin said
    And the report says it stopped for "landing-failed"
    And the run of "mw-gq6.1" holds a landing error with every line the origin said
    And the comment on "mw-gq6.1" quotes every line the origin said
    And git was asked to merge once and to push once
    And mw committed to the vault exactly:
      | seats/builder/ledger.md            |
      | seats/builder/rigs/millwright.md   |
      | runs/mw-gq6.1/result.json          |
      | runs/mw-gq6.1/landing-error.txt    |

  Scenario: A story claimed here with no session behind it is not left looking like work in flight
    Given the story "mw-gq6.3" is claimed here with no session behind it
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is closed
    And the story "mw-gq6.3" is recorded as stopped
    And the story "mw-gq6.3" carries a comment quoting: claimed here with no session behind it
    And the story "mw-gq6.3" is not closed

  Scenario: A story whose landing was refused is left as blocked, not overwritten as abandoned
    Given the story "mw-gq6.3" is claimed here, its landing was refused and its session has ended
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is closed
    And the story "mw-gq6.3" is still recorded as blocked
    And the story "mw-gq6.3" holds no comment it did not hold before
    And the story "mw-gq6.3" is not closed

  Scenario: A close the tracker refuses after the landing leaves the story landed but open, and the next run closes it
    Given the session of "mw-gq6.1" reported a plain success
    And the tracker refuses to close "mw-gq6.1", saying: assignee is root, actor is mw@vps; reclaim or use --force
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And the story "mw-gq6.1" is not closed
    And the close-out says the story is landed but still open
    And the last ledger line names "mw-gq6.1"
    And nothing is left of the worktree of "mw-gq6.1"
    Given the tracker will take a close of "mw-gq6.1" again
    When mw closes out "mw-gq6.1" a second time
    Then the story "mw-gq6.1" is closed
    And the ledger holds exactly one line for "mw-gq6.1"
    And git was asked to merge once and to push once
    And the rig's tests were run 1 times

  Scenario: A close that beads refuses for a story it still waits on names the story and how to end the wait
    Given the session of "mw-gq6.1" reported a plain success
    And the story "mw-gq6.2" is planned and ready to be worked here
    And the story "mw-gq6.1" is made to wait on "mw-gq6.2"
    And the tracker refuses to close "mw-gq6.1", saying: cannot close blocked issue mw-gq6.1: blocked by mw-gq6.2
    When mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is not closed
    And the close-out says the story is landed but still open
    And the close-out names "mw-gq6.2" as what "mw-gq6.1" waits on, and says to remove that wait

  Scenario: A landing whose run=landed write failed is found already landed by the next run, and only closed
    Given the session of "mw-gq6.1" reported a plain success
    And the tracker cannot record the run state, saying: the database is locked
    And the tracker refuses to close "mw-gq6.1", saying: assignee is root, actor is mw@vps; reclaim or use --force
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And the story "mw-gq6.1" is not closed
    Given the tracker can record the run state again
    And the tracker will take a close of "mw-gq6.1" again
    When mw closes out "mw-gq6.1" a second time
    Then the story "mw-gq6.1" is closed
    And the close-out says the story was landed by an earlier run
    And the ledger holds exactly one line for "mw-gq6.1"
    And the ledger holds no "not landed" line for "mw-gq6.1"
    And the story "mw-gq6.1" is not recorded as blocked
    And git was asked to merge once and to push once
    And the rig's tests were run 1 times

  Scenario: What mw and the session wrote in the vault is committed, so the sync that follows can run
    Given the session of "mw-gq6.1" reported a plain success
    And the run of "mw-gq6.1" left its boot file beside the result
    And the story "mw-gq6.2" is planned and ready to be worked here
    When mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is closed
    And mw committed to the vault exactly:
      | seats/builder/ledger.md          |
      | seats/builder/rigs/millwright.md |
      | runs/mw-gq6.1/result.json        |
    And that vault commit names "mw-gq6.1" and signs nothing
    And the vault commit does not hold "runs/mw-gq6.1/boot.md"
    And the hosts were brought level
    And a fresh session is running for "mw-gq6.2"

  Scenario: Any other uncommitted vault file still stops the sync, and the story is landed and closed all the same
    Given the session of "mw-gq6.1" reported a plain success
    And the vault holds work of its own that nobody committed, to "seats/mayor/ledger.md"
    And the story "mw-gq6.2" is planned and ready to be worked here
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And the story "mw-gq6.1" is closed
    And the close-out says the hosts could not be brought level, naming "seats/mayor/ledger.md"
    And no fresh session was started

  Scenario: A close-out that lands nothing commits the line it wrote saying so
    Given the session of "mw-gq6.1" reported a plain success
    And the rig's tests fail, saying "still red here"
    When mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is not closed
    And mw committed to the vault exactly:
      | seats/builder/ledger.md          |
      | seats/builder/rigs/millwright.md |
      | runs/mw-gq6.1/result.json        |
      | runs/mw-gq6.1/gate.log           |

  Scenario: A session that left no result is not landed, and the close-out says the run record was missing
    Given the session of "mw-gq6.1" left no result at all
    When mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is not closed
    And mw committed to the vault exactly:
      | seats/builder/ledger.md          |
      | seats/builder/rigs/millwright.md |
    And the report says the run record of "mw-gq6.1" was missing

  Scenario: A ledger line an earlier run could not commit is committed by the run that closes the story
    Given the session of "mw-gq6.1" reported a plain success
    And the vault refuses a commit, saying: another git process seems to be running
    And the tracker refuses to close "mw-gq6.1", saying: assignee is root, actor is mw@vps; reclaim or use --force
    When mw closes out "mw-gq6.1"
    Then the close-out says the story is landed but still open
    And the close-out notes that the vault could not be committed
    Given the vault takes a commit again
    And the tracker will take a close of "mw-gq6.1" again
    When mw closes out "mw-gq6.1" a second time
    Then the story "mw-gq6.1" is closed
    And the ledger holds exactly one line for "mw-gq6.1"
    And mw committed to the vault exactly:
      | seats/builder/ledger.md          |
      | seats/builder/rigs/millwright.md |
      | runs/mw-gq6.1/result.json        |

  Scenario: A re-run that finds the run record gone still commits the rest, and says so
    Given the session of "mw-gq6.1" reported a plain success
    And the vault refuses a commit, saying: another git process seems to be running
    And the tracker refuses to close "mw-gq6.1", saying: assignee is root, actor is mw@vps; reclaim or use --force
    When mw closes out "mw-gq6.1"
    Then the close-out says the story is landed but still open
    Given the vault takes a commit again
    And the tracker will take a close of "mw-gq6.1" again
    And the session of "mw-gq6.1" left no result at all
    When mw closes out "mw-gq6.1" a second time
    Then the story "mw-gq6.1" is closed
    And mw committed to the vault exactly:
      | seats/builder/ledger.md          |
      | seats/builder/rigs/millwright.md |
    And the report says the run record of "mw-gq6.1" was missing

  Scenario: The merge slot is given back once the landing is done
    Given the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the merge slot of the rig is free again

  Scenario: A close-out that lands nothing gives the merge slot back too
    Given the session of "mw-gq6.1" reported a plain success
    And the rig's tests fail, saying "still red"
    When mw closes out "mw-gq6.1"
    Then the merge slot of the rig is free again

  Scenario: A landed and closed story leaves no session behind
    Given the session of "mw-gq6.1" reported a plain success
    And the terminal still holds the exited session of "mw-gq6.1"
    When mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is closed
    And the terminal holds no session of "mw-gq6.1"

  Scenario: A refused story's session is still there
    Given the session of "mw-gq6.1" reported a plain success
    And the rig's tests fail, saying "still red"
    And the terminal still holds the exited session of "mw-gq6.1"
    When mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is not closed
    And the session of "mw-gq6.1" is still on the terminal, exited

  Scenario: A landed story mails the Mayor once, with the commit and the fuel
    Given the session of "mw-gq6.1" reported this result:
      """
      {
        "type": "result",
        "subtype": "success",
        "is_error": false,
        "num_turns": 37,
        "duration_ms": 1680000,
        "session_id": "s-1",
        "total_cost_usd": 4.21,
        "usage": {
          "input_tokens": 1200,
          "output_tokens": 18000,
          "cache_read_input_tokens": 280000,
          "cache_creation_input_tokens": 12000
        }
      }
      """
    When mw closes out "mw-gq6.1"
    Then exactly one mail was sent, to "mayor" from "mw@vps"
    And that mail's subject is "Landed: The story mw-gq6.1"
    And that mail's body names the commit that landed on "main"
    And that mail's body holds:
      | 311,200 tokens |
      | $4.21          |

  Scenario: A Landed mail leaves out the lines the ledger and the run keep, and names where the whole report is
    Given the session of "mw-gq6.1" reported this result:
      """
      {
        "type": "result",
        "subtype": "success",
        "is_error": false,
        "num_turns": 37,
        "duration_ms": 1680000,
        "session_id": "s-1",
        "total_cost_usd": 4.21,
        "usage": {
          "input_tokens": 1200,
          "output_tokens": 18000,
          "cache_read_input_tokens": 280000,
          "cache_creation_input_tokens": 12000
        }
      }
      """
    And the story "mw-gq6.1" carries the closing comment "Done.\nFor the rig memory: nothing"
    When mw closes out "mw-gq6.1"
    Then that mail's subject is "Landed: The story mw-gq6.1"
    And that mail's body names the commit that landed on "main"
    And that mail's body holds:
      | 311,200 tokens                   |
      | For the rig memory (millwright): |
    And that mail's body does not say "The story mw-gq6.1"
    And that mail's body does not say "committed in the vault"
    And that mail's body does not say "the story is closed"
    And that mail's last line is: The whole report is in runs/mw-gq6.1/ and in the seat's ledger.

  Scenario: A demo that lands is left open and waits for the Governor's Looks good
    Given the story "mw-gq6.1" is labelled "demo"
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And the demo "mw-gq6.1" waits for the Governor, though it landed
    And the story "mw-gq6.1" carries a comment quoting: A demo: left open for the Governor's 'Looks good'.
    And the last ledger line names "mw-gq6.1"
    And the session of "mw-gq6.1" is closed
    And exactly one mail was sent, to "mayor" from "mw@vps"
    And that mail's subject is "Landed: The story mw-gq6.1"
    And that mail's body holds:
      | left open (a demo) |

  Scenario: A story titled DEMO with no label waits for the Governor too
    Given the story "mw-gq6.1" is titled "DEMO catch it first"
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the demo "mw-gq6.1" waits for the Governor, though it landed
    And the story "mw-gq6.1" carries a comment quoting: A demo: left open for the Governor's 'Looks good'.

  Scenario: A Landed mail carries the closing comment's rig-memory proposals as mw memory lines to paste
    Given the builder seat keeps a facts folder for the rig "millwright"
    And the session of "mw-gq6.1" reported a plain success
    And the story "mw-gq6.1" carries the closing comment "Done.\nFor the rig memory:\ngotcha [bd]: Point every bd call at the vault with -C.\nretire old-note: The script it described is gone."
    When mw closes out "mw-gq6.1"
    Then exactly one mail was sent, to "mayor" from "mw@vps"
    And that mail's subject is "Landed: The story mw-gq6.1"
    And that mail's body holds:
      | For the rig memory (millwright):                                                                                                   |
      | mw memory add millwright --kind gotcha --subject 'bd' --make-room --source mw-gq6.1 -- 'Point every bd call at the vault with -C.' |
      | mw memory retire millwright old-note --reason 'The script it described is gone.'                                                   |

  Scenario: A Landed mail for a flat-file rig says to place the proposals by hand, not as mw memory lines
    Given the session of "mw-gq6.1" reported a plain success
    And the story "mw-gq6.1" carries the closing comment "Done.\nFor the rig memory:\ngotcha [bd]: Point every bd call at the vault with -C.\nretire old-note: The script it described is gone."
    When mw closes out "mw-gq6.1"
    Then exactly one mail was sent, to "mayor" from "mw@vps"
    And that mail's body holds:
      | For the rig memory (millwright):                                                                                          |
      | place by hand in seats/builder/rigs/millwright.md: gotcha [bd]: Point every bd call at the vault with -C. (mw-gq6.1) |
      | edit by hand in seats/builder/rigs/millwright.md: retire old-note: The script it described is gone. (mw-gq6.1)       |

  Scenario: A proposal mw cannot parse is flagged in the Landed mail and the story still lands
    Given the session of "mw-gq6.1" reported a plain success
    And the story "mw-gq6.1" carries the closing comment "Done.\nFor the rig memory:\nremember the vault"
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And the story "mw-gq6.1" is closed
    And that mail's subject is "Landed: The story mw-gq6.1"
    And that mail's body holds:
      | MALFORMED: remember the vault |

  Scenario: A closing comment that proposes nothing says nothing in the Landed mail
    Given the session of "mw-gq6.1" reported a plain success
    And the story "mw-gq6.1" carries the closing comment "Done.\nFor the rig memory: nothing"
    When mw closes out "mw-gq6.1"
    Then that mail's body holds:
      | For the rig memory (millwright): |
      | nothing                          |

  Scenario: A bug's Landed mail carries its common error as an mw errors line to paste
    Given the story "mw-gq6.1" is titled "[bug] The gloss is the neighbour's"
    And the session of "mw-gq6.1" reported a plain success
    And the error register in the vault holds the class "gloss-from-a-neighbour"
    And the story "mw-gq6.1" carries the closing comment "Done.\nFor common errors:\ngloss-from-a-neighbour: aligned by position\nFor the rig memory: nothing"
    When mw closes out "mw-gq6.1"
    Then that mail's subject is "Landed: [bug] The gloss is the neighbour's"
    And that mail's body holds:
      | For common errors (millwright):                                    |
      | mw errors checked gloss-from-a-neighbour millwright found:mw-gq6.1 |
      | For the rig memory (millwright):                                   |

  Scenario: A bug's Landed mail says when its closing comment names no common error
    Given the story "mw-gq6.1" is titled "[bug] The gloss is the neighbour's"
    And the session of "mw-gq6.1" reported a plain success
    And the story "mw-gq6.1" carries the closing comment "Done.\nFor the rig memory: nothing"
    When mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is closed
    And that mail's body holds:
      | For common errors (millwright): not given |

  Scenario: A refused story mails the Mayor the whole reason
    Given the session of "mw-gq6.1" reported a plain success
    And the rig's tests fail, saying "remote: fatal error in commit_refs"
    When mw closes out "mw-gq6.1"
    Then exactly one mail was sent, to "mayor" from "mw@vps"
    And that mail's subject is "Refused: The story mw-gq6.1"
    And that mail's body holds:
      | the rig's tests fail in the worktree |
      | remote: fatal error in commit_refs   |
    And that mail's last line is: mw cause mw-gq6.1 <class> "<why>"

  Scenario: A story that could not go ahead mails the Mayor that it is blocked
    Given the session of "mw-gq6.1" left no result at all
    When mw closes out "mw-gq6.1"
    Then exactly one mail was sent, to "mayor" from "mw@vps"
    And that mail's subject is "Blocked: The story mw-gq6.1"
    And that mail's body holds:
      | the session left no result |
    And that mail's last line is: mw cause mw-gq6.1 <class> "<why>"

  Scenario: A mailbox that will not take the mail changes nothing about the landing
    Given the session of "mw-gq6.1" reported a plain success
    And the mailbox refuses every message, saying: the mail database is locked
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And the story "mw-gq6.1" is closed
    And the close-out returned no error
    And stderr says the Mayor could not be mailed, quoting: the mail database is locked

  Scenario: A close-out that finds nothing to do mails nobody
    Given the story "mw-gq6.1" has already been closed
    When mw closes out "mw-gq6.1"
    Then no mail was sent

  Scenario: A story landed by one run and closed by the next is mailed about once
    Given the session of "mw-gq6.1" reported a plain success
    And the tracker refuses to close "mw-gq6.1", saying: assignee is root, actor is mw@vps; reclaim or use --force
    When mw closes out "mw-gq6.1"
    Then the close-out says the story is landed but still open
    And the Mayor was mailed that the close of "mw-gq6.1" was lost after 4 tries, and has read it
    Given the tracker will take a close of "mw-gq6.1" again
    When mw closes out "mw-gq6.1" a second time
    Then the story "mw-gq6.1" is closed
    And exactly one mail was sent, to "mayor" from "mw@vps"
    And that mail's subject is "Landed: The story mw-gq6.1"

  Scenario: A landing brings this host's own checkout of the rig up to the main it pushed
    Given the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And the rig checkout is at the commit that landed on "main"
    And the report says the rig checkout was fast-forwarded

  Scenario: A rig checkout with uncommitted work is left as it was, and the report says so
    Given the rig checkout has an uncommitted file "notes-to-self.md"
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And the story "mw-gq6.1" is closed
    And the rig checkout is left where it was, with "notes-to-self.md" untouched
    And the report says the rig checkout was left, quoting: notes-to-self.md

  Scenario: A rig checkout on another branch is left as it was, and the report says so
    Given the rig checkout is on a branch of its own, "wip"
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And the story "mw-gq6.1" is closed
    And the rig checkout is left where it was, on "wip"
    And the report says the rig checkout was left, quoting: it is on wip, not main

  Scenario: A landing queues one chain stamp for the commit that landed
    Given the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And one stamp is queued for the commit that landed on "main", for the story "mw-gq6.1"
    And the story "mw-gq6.1" is closed

  Scenario: A landing whose push fails queues no chain stamp
    Given the origin refuses every push, saying:
      """
      remote: error: GH013: Repository rule violations found
      """
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And no stamp is queued

  Scenario: A stamp queue that cannot take the stamp is said and changes nothing about the landing
    Given the stamp queue refuses to take a stamp, saying: the disk is full
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And the story "mw-gq6.1" is closed
    And no stamp is queued
    And the report says: chain stamp: not queued: the disk is full

  Scenario: A rig's own after-landing command runs once, in the rig checkout, once the landing has moved it
    Given the rig names a command to run after a landing
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And the rig checkout is at the commit that landed on "main"
    And the rig's after-landing command ran once, in the rig checkout, at the commit that landed on "main"
    And the report says: after landing: <the command>: ok
    And the story "mw-gq6.1" is closed

  Scenario: An after-landing command runs when the rig checkout was already level with the landed commit (mw-gq6.484)
    Given the rig names a command to run after a landing
    And something else brings the rig checkout level with the origin the moment a push reaches it
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And the rig checkout is at the commit that landed on "main"
    And the rig's after-landing command ran once, in the rig checkout, at the commit that landed on "main"
    And the report says: after landing: <the command>: ok
    And the report does not say: not brought up

  Scenario: An after-landing command that fails is said, and the story is landed and closed all the same
    Given the rig names a command to run after a landing, which prints "make: *** No rule to make target 'build'" and exits 2
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And the story "mw-gq6.1" is closed exactly as it is without an after-landing command
    And the rig's after-landing command ran once, in the rig checkout, at the commit that landed on "main"
    And the report says: after landing: <the command>: exit status 2: make: *** No rule to make target 'build'
    And the comment on "mw-gq6.1" says: after landing: <the command>: exit status 2: make: *** No rule to make target 'build'
    And exactly one mail was sent, to "mayor" from "mw@vps"
    And that mail's subject is "Landed: The story mw-gq6.1"
    And that mail's body says: after landing: <the command>: exit status 2: make: *** No rule to make target 'build'
    And the close-out returned no error

  Scenario: An after-landing command that fails keeps its whole output in the run, and the report, the ledger and the mail name the file (mw-gq6.479)
    Given the rig names a command to run after a landing, which prints 400 numbered lines and exits 1
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is closed exactly as it is without an after-landing command
    And the run of "mw-gq6.1" keeps the whole output of the after-landing command in after-landing.log, from "line 1 of 400" to "line 400 of 400"
    And the report says: after landing: <the command>: exit status 1: line 398 of 400 / line 399 of 400 / line 400 of 400; the whole output is in runs/mw-gq6.1/after-landing.log
    And the last ledger line holds:
      | the whole output is in runs/mw-gq6.1/after-landing.log |
    And that mail's body says: the whole output is in runs/mw-gq6.1/after-landing.log
    And the comment on "mw-gq6.1" says: the whole output is in runs/mw-gq6.1/after-landing.log
    And mw committed to the vault exactly:
      | seats/builder/ledger.md          |
      | seats/builder/rigs/millwright.md |
      | runs/mw-gq6.1/result.json        |
      | runs/mw-gq6.1/after-landing.log  |

  Scenario: A landing whose after-landing command passes checks the live page and writes DEPLOYED-CHECKED on the story, never VERIFIED (mw-t5shinh.2)
    Given the rig's main holds a package.json and a package-lock.json at version "0.1.0"
    And the rig's file in the vault holds the line "version_files = ['package.json', 'package-lock.json']"
    And the rig names a command to run after a landing
    And the rig's live site serves a page that holds the version "0.1.1"
    And the rig's live site answers its healthz
    And the work of "mw-gq6.1" is rebased onto that main
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is closed
    And "mw-gq6.1" carries one comment that begins "DEPLOYED-CHECKED by mw on vps"
    And that DEPLOYED-CHECKED comment says: version 0.1.1 was found on the page
    And that DEPLOYED-CHECKED comment says: the page <the site> answered 200
    And that DEPLOYED-CHECKED comment says: healthz <the healthz> answered 200
    And that DEPLOYED-CHECKED comment says: No seat has read this
    And that DEPLOYED-CHECKED comment does not say: VERIFIED
    And the live site was asked for its page 1 time
    And the report says: live check: <the site>: version 0.1.1 found

  Scenario: A live page that serves an older version makes a DEPLOYED-CHECKED that says the landed version was not found, and the story still closes (mw-t5shinh.2)
    Given the rig's main holds a package.json and a package-lock.json at version "0.1.0"
    And the rig's file in the vault holds the line "version_files = ['package.json', 'package-lock.json']"
    And the rig names a command to run after a landing
    And the rig's live site serves a page that holds the version "0.1.0"
    And the work of "mw-gq6.1" is rebased onto that main
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is closed
    And "mw-gq6.1" carries one comment that begins "DEPLOYED-CHECKED by mw on vps"
    And that DEPLOYED-CHECKED comment says: version 0.1.1 was not found on the page
    And that DEPLOYED-CHECKED comment does not say: VERIFIED
    And the report says: live check: <the site>: version 0.1.1 not found

  Scenario: A live site that does not answer within the bound makes a DEPLOYED-CHECKED that says the page could not be read, and the story still closes (mw-t5shinh.2)
    Given the rig's main holds a package.json and a package-lock.json at version "0.1.0"
    And the rig's file in the vault holds the line "version_files = ['package.json', 'package-lock.json']"
    And the rig names a command to run after a landing
    And the rig's live site does not answer
    And the live check is bounded at 300 milliseconds
    And the work of "mw-gq6.1" is rebased onto that main
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is closed
    And "mw-gq6.1" carries one comment that begins "DEPLOYED-CHECKED by mw on vps"
    And that DEPLOYED-CHECKED comment says: the page <the site> could not be read
    And that DEPLOYED-CHECKED comment does not say: VERIFIED
    And the report says: live check: <the site>: the page could not be read

  Scenario: A failed after-landing command writes no DEPLOYED-CHECKED, and the live site is not asked (mw-t5shinh.2)
    Given the rig's main holds a package.json and a package-lock.json at version "0.1.0"
    And the rig's file in the vault holds the line "version_files = ['package.json', 'package-lock.json']"
    And the rig names a command to run after a landing, which prints "make: *** No rule to make target 'build'" and exits 2
    And the rig's live site serves a page that holds the version "0.1.1"
    And the work of "mw-gq6.1" is rebased onto that main
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is closed
    And the comment on "mw-gq6.1" says: after landing: <the command>: exit status 2: make: *** No rule to make target 'build'
    And "mw-gq6.1" carries no DEPLOYED-CHECKED comment
    And the live site was asked for its page 0 times

  Scenario: A rig with no site_url and no healthz_url gets no DEPLOYED-CHECKED, for nothing live was checked (mw-t5shinh.2)
    Given the rig names a command to run after a landing
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is closed
    And "mw-gq6.1" carries no DEPLOYED-CHECKED comment

  Scenario: An after-landing command that went well keeps its output in the run too, and the report does not point at it (mw-gq6.479)
    Given the rig names a command to run after a landing
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the report says: after landing: <the command>: ok
    And the report does not say: the whole output is in
    And the run of "mw-gq6.1" keeps the whole output of the after-landing command in after-landing.log, from "$ " to "after landing: "
    And mw committed to the vault exactly:
      | seats/builder/ledger.md          |
      | seats/builder/rigs/millwright.md |
      | runs/mw-gq6.1/result.json        |
      | runs/mw-gq6.1/after-landing.log  |

  Scenario: Shots that fail after a good deploy read as deployed, with the shots not published and why (mw-gq6.479)
    Given the rig names a command to run after a landing, which deploys and then fails a shot, saying "✘ 12 [shots] › tests/e2e/banner.spec.ts:13:1 › the banner sits on the channel"
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is closed exactly as it is without an after-landing command
    And the report says: after landing: <the command>: deployed; shots not published: exit status 1, failing: ✘ 12 [shots] › tests/e2e/banner.spec.ts:13:1 › the banner sits on the channel
    And the last ledger line holds:
      | deployed; shots not published: exit status 1, failing: ✘ 12 [shots] |
    And that mail's body says: deployed; shots not published: exit status 1
    And the comment on "mw-gq6.1" says: the deploy went out, but the shots were not published

  Scenario: An after-landing command that outlives its time limit is stopped, and said, and the story is landed all the same
    Given the rig names a command to run after a landing, which runs far too long
    And after-landing commands are stopped after 300 milliseconds
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And the story "mw-gq6.1" is closed exactly as it is without an after-landing command
    And the report says: after landing: <the command>: stopped after 600ms, still running
    And the story "mw-gq6.1" carries a comment quoting: stopped after 600ms
    And the close-out returned no error

  Scenario: An after-landing command stopped at its limit is said loudly, first, in the mail to the Mayor
    Given the rig names a command to run after a landing, which runs far too long
    And after-landing commands are stopped after 300 milliseconds
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is closed exactly as it is without an after-landing command
    And exactly one mail was sent, to "mayor" from "mw@vps"
    And that mail's subject is "Landed: The story mw-gq6.1"
    And that mail's first line is: after landing STOPPED at the limit: the site may be half-deployed
    And that mail's body says: after landing: <the command>: stopped after 600ms, still running
    And that mail's body says: [after_landing_limit]

  Scenario: An after-landing command that fails once on a passing network fault is run again, and the mail says it was retried
    Given the rig names a command to run after a landing, which fails the first time on a name-resolution fault, exit 255, and then succeeds
    And after-landing commands are run again after 50 milliseconds
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And the rig's after-landing command ran twice, in the rig checkout, at the commit that landed on "main"
    And the report says: after landing: <the command>: retried once after 50ms
    And the report says: after landing: <the command>: ok
    And the story "mw-gq6.1" carries no comment quoting: after landing
    And exactly one mail was sent, to "mayor" from "mw@vps"
    And that mail's body says: after landing: <the command>: retried once after 50ms
    And that mail's body says: after landing: <the command>: ok
    And the close-out returned no error

  Scenario: An after-landing command that fails twice on a passing network fault reports the failure as it always did
    Given the rig names a command to run after a landing, which prints "ssh: Could not resolve hostname allmymind.org: Temporary failure in name resolution" and exits 255
    And after-landing commands are run again after 50 milliseconds
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is closed exactly as it is without an after-landing command
    And the rig's after-landing command ran twice, in the rig checkout, at the commit that landed on "main"
    And the report says: after landing: <the command>: retried once after 50ms
    And the report says: after landing: <the command>: exit status 255: ssh: Could not resolve hostname allmymind.org: Temporary failure in name resolution
    And the comment on "mw-gq6.1" says: after landing: <the command>: exit status 255: ssh: Could not resolve hostname allmymind.org: Temporary failure in name resolution
    And that mail's body says: after landing: <the command>: exit status 255: ssh: Could not resolve hostname allmymind.org: Temporary failure in name resolution

  Scenario: An after-landing command that fails for any other reason is not run again
    Given the rig names a command to run after a landing, which prints "make: *** No rule to make target 'build'" and exits 2
    And after-landing commands are run again after 50 milliseconds
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the rig's after-landing command ran once, in the rig checkout, at the commit that landed on "main"
    And the report says: after landing: <the command>: exit status 2: make: *** No rule to make target 'build'

  Scenario: An after-landing command waits for the rig's after-landing lock, so that it never runs beside another deploy
    Given the rig names a command to run after a landing
    And another deploy of the rig holds its after-landing lock for 400 milliseconds
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the rig's after-landing command ran once, in the rig checkout, at the commit that landed on "main"
    And the rig's after-landing command did not start until the other deploy let go
    And the report says: after landing: <the command>: ok

  Scenario: An after-landing command that fails and is not stopped has no loud first line
    Given the rig names a command to run after a landing, which prints "boom" and exits 2
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then exactly one mail was sent, to "mayor" from "mw@vps"
    And that mail's first line is: next on vps: mw-gq6.1

  Scenario: A landing whose build succeeded restarts the follower on the new build, and says so
    Given the rig names a command to run after a landing
    And this host runs the follower, mw-view-follow.service
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is closed
    And mw-view-follow.service was try-restarted once
    And the report says: restarted mw-view-follow.service on the new build
    And exactly one mail was sent, to "mayor" from "mw@vps"
    And that mail's body says: restarted mw-view-follow.service on the new build

  Scenario: A landing whose build failed restarts nothing
    Given the rig names a command to run after a landing, which prints "boom" and exits 2
    And this host runs the follower, mw-view-follow.service
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is closed
    And no user unit was try-restarted

  Scenario: A landing on a host that names no build command restarts nothing
    Given another rig, and not this one, names a command to run after a landing
    And this host runs the follower, mw-view-follow.service
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is closed
    And no user unit was try-restarted

  Scenario: A restart that fails is said loudly in the report, the comment and the mail, and the story is landed all the same
    Given the rig names a command to run after a landing
    And this host runs the follower, mw-view-follow.service, which fails to restart, saying: Job failed
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And the story "mw-gq6.1" is closed
    And the report says: mw-view-follow.service could not be restarted on the new build and still runs the old mw: Job failed
    And the comment on "mw-gq6.1" says: mw-view-follow.service could not be restarted on the new build and still runs the old mw: Job failed
    And exactly one mail was sent, to "mayor" from "mw@vps"
    And that mail's first line is: a user unit could not be restarted on the new build: the old mw is still running there
    And that mail's body says: mw-view-follow.service could not be restarted on the new build and still runs the old mw: Job failed
    And the close-out returned no error

  Scenario: An after-landing command does not run when the rig checkout was left on another branch
    Given the rig checkout is on a branch of its own, "wip"
    And the rig names a command to run after a landing
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And the story "mw-gq6.1" is closed
    And the rig's after-landing command did not run
    And the report says: after landing: <the command>: not run, the rig checkout was left as it was: it is on wip, not main
    And exactly one mail was sent, to "mayor" from "mw@vps"
    And that mail's first line is: after landing NOT RUN: <the command>: not run, the rig checkout was left as it was: it is on wip, not main

  Scenario: An after-landing command does not run when the rig checkout has uncommitted work
    Given the rig checkout has an uncommitted file "notes-to-self.md"
    And the rig names a command to run after a landing
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is closed
    And the rig's after-landing command did not run
    And the report says: after landing: <the command>: not run, the rig checkout was left as it was: it has 1 uncommitted path(s): notes-to-self.md

  Scenario: A rig the after-landing table does not name has nothing run, and the report says so
    Given another rig, and not this one, names a command to run after a landing
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is closed
    And the rig's after-landing command did not run
    And the report says: after landing: none: this host names no command for millwright
    And the story "mw-gq6.1" carries no comment quoting: after landing
    And exactly one mail was sent, to "mayor" from "mw@vps"
    And that mail's body says: after landing: none: this host names no command for millwright

  Scenario: A landing that changed the backend stages it on the home and writes its swap as a hands step
    Given this host names a backend for the rig, built in "server", and is the home
    And the work of "mw-gq6.1" also changes "server/route.txt"
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And the story "mw-gq6.1" is closed
    And the backend was staged for the commit that landed on "main", built from that commit
    And a new open hitl bead under "mw-gq6" holds one hands step that swaps it, with the check, backup, install, restart, four tries and way back
    And one message was sent on that bead's channel
    And the close-out returned no error

  Scenario: A landing that left the backend alone stages nothing and files nothing
    Given this host names a backend for the rig, built in "server", and is the home
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is closed
    And no backend was built, no bead filed and no message sent
    And the close-out returned no error

  Scenario: A landing that changed the backend on a host that is not home leaves it for the home's next tick
    Given this host names a backend for the rig, built in "server", and "laptop" is the home
    And the work of "mw-gq6.1" also changes "server/route.txt"
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is closed
    And the landing is left as a note for the home "laptop" and nothing was built
    And the close-out returned no error

  Scenario: A rig that names version_files has the patch raised at landing, in a commit of its own
    Given the rig's main holds a package.json and a package-lock.json at version "0.1.0"
    And the rig's file in the vault names the version files "package.json" and "package-lock.json"
    And the work of "mw-gq6.1" is rebased onto that main
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And "main" at the rig's origin holds version "0.1.1" in "package.json" and "package-lock.json"
    And the tip of "main" at the rig's origin is the commit "Version 0.1.1 (mw-gq6.1)"
    And "package-lock.json" on "main" differs from its old self only in its two version fields
    And exactly one mail was sent, to "mayor" from "mw@vps"
    And that mail's body holds:
      | version 0.1.1 |
    And the story "mw-gq6.1" is closed
    And the last ledger line holds:
      | version 0.1.1 |

  Scenario: A key in the rig's file that this mw does not know never stops a landing, and the mail names it
    Given the rig's main holds a package.json and a package-lock.json at version "0.1.0"
    And the rig's file in the vault names the version files "package.json" and "package-lock.json"
    And the rig's file in the vault also holds the line "some_future_key = true"
    And the work of "mw-gq6.1" is rebased onto that main
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And "main" at the rig's origin holds version "0.1.1" in "package.json" and "package-lock.json"
    And the story "mw-gq6.1" is closed
    And that mail's body holds:
      | rigs/millwright.toml has a key this mw does not know: some_future_key (rebuild mw on vps) |

  Scenario: A malformed value of a key this mw does know still stops the landing
    Given the rig's main holds a package.json and a package-lock.json at version "0.1.0"
    And the rig's file in the vault holds the line "version_files = package.json"
    And the rig's file in the vault also holds the line "some_future_key = true"
    And the work of "mw-gq6.1" is rebased onto that main
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is not closed
    And the report says it stopped for "landing-failed"

  Scenario: A story whose branch raised the minor itself lands with that version untouched
    Given the rig's main holds a package.json and a package-lock.json at version "0.1.0"
    And the rig's file in the vault names the version files "package.json" and "package-lock.json"
    And the work of "mw-gq6.1" is rebased onto that main
    And the story "mw-gq6.1" raised the version to "0.2.0" itself
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And "main" at the rig's origin holds version "0.2.0" in "package.json" and "package-lock.json"
    And no commit on "main" at the rig's origin says "Version" except the story's own
    And that mail's body does not say "version 0.2.1"

  Scenario: A story whose path says bump=minor has the minor raised at landing, after main moved by two patch bumps
    Given the rig's main holds a package.json and a package-lock.json at version "0.1.0"
    And the rig's file in the vault names the version files "package.json" and "package-lock.json"
    And the story "mw-gq6.1" says bump=minor in its path
    And the other host landed patch bumps to "0.1.1" and then "0.1.2" on "main" while "mw-gq6.1" was worked
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And "main" at the rig's origin holds version "0.2.0" in "package.json" and "package-lock.json"
    And the tip of "main" at the rig's origin is the commit "Version 0.2.0 (mw-gq6.1)"
    And that mail's body holds:
      | version 0.2.0 |

  Scenario: A rig without version_files lands exactly as before
    Given the rig's main holds a package.json and a package-lock.json at version "0.1.0"
    And the work of "mw-gq6.1" is rebased onto that main
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And it landed as a fast-forward
    And "main" at the rig's origin holds version "0.1.0" in "package.json" and "package-lock.json"
    And no commit on "main" at the rig's origin says "Version" except the story's own
    And the tip of "main" at the rig's origin is the commit "The work of mw-gq6.1"

  Scenario: A rejected push is retried from the new base and the version is raised once
    Given the rig's main holds a package.json and a package-lock.json at version "0.1.0"
    And the rig's file in the vault names the version files "package.json" and "package-lock.json"
    And the work of "mw-gq6.1" is rebased onto that main
    And the other host lands a story and its version bump the moment mw first tries to push
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And mw pushed twice and forced nothing
    And "main" at the rig's origin holds version "0.1.2" in "package.json" and "package-lock.json"
    And "main" at the rig's origin has exactly 1 commits saying "Version 0.1.2 (mw-gq6.1)"
    And "main" at the rig's origin has exactly 0 commits saying "Version 0.1.1 (mw-gq6.1)"
    And "main" at the rig's origin has exactly 1 commits saying "Version 0.1.1 (mw-other.1)"

  # A rig whose file names changelog_files has each landing's What's new: line
  # written into the app's changelog, in the same commit that raises the version.
  Scenario: A landing writes the closing comment's What's new line into both changelog files, in the Version commit
    Given the rig's main holds a package.json and a package-lock.json at version "0.1.2"
    And the rig's file in the vault names the version files "package.json" and "package-lock.json"
    And the rig's file in the vault also names the changelog files "public/changelog.json" and "CHANGELOG.md"
    And the work of "mw-gq6.1" is rebased onto that main
    And the story "mw-gq6.1" carries the closing comment "Done.\nWhat's new: Fixed: Listen stops at the verse's end\nFor the rig memory: nothing"
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And the tip of "main" at the rig's origin is the commit "Version 0.1.3 (mw-gq6.1)"
    And "main" at the rig's origin has exactly 1 commits saying "Version 0.1.3 (mw-gq6.1)"
    And "main" at the rig's origin has exactly 0 commits saying "What's new 0.1.3 (mw-gq6.1)"
    And the tip of "main" at the rig's origin changed "public/changelog.json" and "CHANGELOG.md"
    And "public/changelog.json" at the top of "main" at the rig's origin is the entry "0.1.3", "2026-09-18", "mw-gq6.1", "fixed", "Listen stops at the verse's end"
    And "CHANGELOG.md" on "main" at the rig's origin reads:
      """
      # What's new

      ## 0.1.3
      _2026-09-18_
      - Fixed: Listen stops at the verse's end
      """

  Scenario: A later landing goes above the earlier entries, and the newest What's new line is the one used
    Given the rig's main holds a package.json and a package-lock.json at version "0.1.2"
    And the rig's file in the vault names the version files "package.json" and "package-lock.json"
    And the rig's file in the vault also names the changelog files "public/changelog.json" and "CHANGELOG.md"
    And the rig's main already holds a changelog with the entry "0.1.2" saying "Verses repeat"
    And the work of "mw-gq6.1" is rebased onto that main
    And the story "mw-gq6.1" carries the closing comment "What's new: New: Not this one"
    And the story "mw-gq6.1" carries the closing comment "What's new: New: Pick a verse to hear it"
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And "public/changelog.json" at the top of "main" at the rig's origin is the entry "0.1.3", "2026-09-18", "mw-gq6.1", "new", "Pick a verse to hear it"
    And "public/changelog.json" at the rig's origin lists the versions "0.1.3" then "0.1.2"
    And "CHANGELOG.md" on "main" at the rig's origin reads:
      """
      # What's new

      ## 0.1.3
      _2026-09-18_
      - New: Pick a verse to hear it

      ## 0.1.2
      _2026-09-01_
      - New: Verses repeat
      """

  Scenario: Without a What's new line the title is the note, minus its tags
    Given the rig's main holds a package.json and a package-lock.json at version "0.1.2"
    And the rig's file in the vault names the version files "package.json" and "package-lock.json"
    And the rig's file in the vault also names the changelog files "public/changelog.json" and "CHANGELOG.md"
    And the work of "mw-gq6.1" is rebased onto that main
    And the story "mw-gq6.1" is titled "[millwright] Verses scroll to the top"
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then "public/changelog.json" at the top of "main" at the rig's origin is the entry "0.1.3", "2026-09-18", "mw-gq6.1", "new", "Verses scroll to the top"

  Scenario: Without a What's new line a bug's title is the note, as Fixed
    Given the rig's main holds a package.json and a package-lock.json at version "0.1.2"
    And the rig's file in the vault names the version files "package.json" and "package-lock.json"
    And the rig's file in the vault also names the changelog files "public/changelog.json" and "CHANGELOG.md"
    And the work of "mw-gq6.1" is rebased onto that main
    And the story "mw-gq6.1" is titled "[bug] Listen stops early"
    And the story "mw-gq6.1" is labelled "bug"
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then "public/changelog.json" at the top of "main" at the rig's origin is the entry "0.1.3", "2026-09-18", "mw-gq6.1", "fixed", "Listen stops early"

  Scenario: What's new: none raises the version and writes no entry
    Given the rig's main holds a package.json and a package-lock.json at version "0.1.2"
    And the rig's file in the vault names the version files "package.json" and "package-lock.json"
    And the rig's file in the vault also names the changelog files "public/changelog.json" and "CHANGELOG.md"
    And the work of "mw-gq6.1" is rebased onto that main
    And the story "mw-gq6.1" carries the closing comment "Tests only.\nWhat's new: none"
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the tip of "main" at the rig's origin is the commit "Version 0.1.3 (mw-gq6.1)"
    And "main" at the rig's origin holds version "0.1.3" in "package.json" and "package-lock.json"
    And the tip of "main" at the rig's origin changed no changelog file
    And "public/changelog.json" and "CHANGELOG.md" are absent from "main" at the rig's origin

  # A rig whose file names a changelog_check has it run, before the story's own
  # gate, on the story's branch with the What's new line written into the
  # changelog as the landing will write it, so that a test of the shown text
  # fails the story and not the batch (mw-gq6.1610).
  Scenario: A What's new line the rig's changelog check refuses fails the story's own close-out
    Given the rig's main holds a package.json and a package-lock.json at version "0.1.2"
    And the rig's file in the vault names the version files "package.json" and "package-lock.json"
    And the rig's file in the vault also names the changelog files "public/changelog.json" and "CHANGELOG.md"
    And the rig's file in the vault names the changelog check "! grep -qw maths public/changelog.json"
    And the work of "mw-gq6.1" is rebased onto that main
    And the story "mw-gq6.1" carries the closing comment "Done.\nWhat's new: New: A maths topic"
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is not closed
    And the story "mw-gq6.1" carries a comment quoting: with the story's What's new line written into public/changelog.json, CHANGELOG.md
    And "public/changelog.json" and "CHANGELOG.md" are absent from "main" at the rig's origin

  Scenario: A What's new line the rig's changelog check accepts lands as before
    Given the rig's main holds a package.json and a package-lock.json at version "0.1.2"
    And the rig's file in the vault names the version files "package.json" and "package-lock.json"
    And the rig's file in the vault also names the changelog files "public/changelog.json" and "CHANGELOG.md"
    And the rig's file in the vault names the changelog check "! grep -qw maths public/changelog.json"
    And the work of "mw-gq6.1" is rebased onto that main
    And the story "mw-gq6.1" carries the closing comment "Done.\nWhat's new: New: A math topic"
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And "public/changelog.json" at the top of "main" at the rig's origin is the entry "0.1.3", "2026-09-18", "mw-gq6.1", "new", "A math topic"

  Scenario: A rig without changelog_files writes no changelog
    Given the rig's main holds a package.json and a package-lock.json at version "0.1.2"
    And the rig's file in the vault names the version files "package.json" and "package-lock.json"
    And the work of "mw-gq6.1" is rebased onto that main
    And the story "mw-gq6.1" carries the closing comment "What's new: New: Pick a verse to hear it"
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the tip of "main" at the rig's origin is the commit "Version 0.1.3 (mw-gq6.1)"
    And "public/changelog.json" and "CHANGELOG.md" are absent from "main" at the rig's origin

  # mw-gq6.334: a Builder may seed the changelog entry for its own story. The
  # landing renames that entry to the version it lands at, never adds a second.
  Scenario: A story's own seeded changelog entry is renamed to the landing version, not written twice
    Given the rig's main holds a package.json and a package-lock.json at version "0.1.0"
    And the rig's file in the vault names the version files "package.json" and "package-lock.json"
    And the rig's file in the vault also names the changelog files "public/changelog.json" and "CHANGELOG.md"
    And the work of "mw-gq6.1" is rebased onto that main
    And the story "mw-gq6.1" seeded a changelog entry "0.1.0" saying "Pick a verse to hear it"
    And the story "mw-gq6.1" carries the closing comment "What's new: New: Pick a verse to hear it"
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the tip of "main" at the rig's origin is the commit "Version 0.1.1 (mw-gq6.1)"
    And "main" at the rig's origin holds version "0.1.1" in "package.json" and "package-lock.json"
    And "public/changelog.json" at the top of "main" at the rig's origin is the entry "0.1.1", "2026-09-18", "mw-gq6.1", "new", "Pick a verse to hear it"
    And "public/changelog.json" at the rig's origin lists exactly 1 entry
    And "CHANGELOG.md" on "main" at the rig's origin reads:
      """
      # What's new

      ## 0.1.1
      _2026-09-18_
      - New: Pick a verse to hear it
      """

  Scenario: A rig's first landing, whose story adds the version files and a 0.1.0 entry, still has the patch raised
    Given the rig's file in the vault names the version files "package.json" and "package-lock.json"
    And the rig's file in the vault also names the changelog files "public/changelog.json" and "CHANGELOG.md"
    And the story "mw-gq6.1" added the version files at "0.1.0"
    And the story "mw-gq6.1" seeded a changelog entry "0.1.0" saying "Pick a verse to hear it"
    And the story "mw-gq6.1" carries the closing comment "What's new: New: Pick a verse to hear it"
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the tip of "main" at the rig's origin is the commit "Version 0.1.1 (mw-gq6.1)"
    And "main" at the rig's origin holds version "0.1.1" in "package.json" and "package-lock.json"
    And "public/changelog.json" at the top of "main" at the rig's origin is the entry "0.1.1", "2026-09-18", "mw-gq6.1", "new", "Pick a verse to hear it"
    And "public/changelog.json" at the rig's origin lists exactly 1 entry
    And "CHANGELOG.md" on "main" at the rig's origin reads:
      """
      # What's new

      ## 0.1.1
      _2026-09-18_
      - New: Pick a verse to hear it
      """

  Scenario: A story that raised the version itself and seeded its entry has it kept once
    Given the rig's main holds a package.json and a package-lock.json at version "0.1.2"
    And the rig's file in the vault names the version files "package.json" and "package-lock.json"
    And the rig's file in the vault also names the changelog files "public/changelog.json" and "CHANGELOG.md"
    And the work of "mw-gq6.1" is rebased onto that main
    And the story "mw-gq6.1" raised the version to "0.2.0" itself
    And the story "mw-gq6.1" seeded a changelog entry "0.2.0" saying "A whole new reading view"
    And the story "mw-gq6.1" carries the closing comment "What's new: New: A whole new reading view"
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then "main" at the rig's origin holds version "0.2.0" in "package.json" and "package-lock.json"
    And "public/changelog.json" at the rig's origin lists exactly 1 entry
    And "CHANGELOG.md" on "main" at the rig's origin reads:
      """
      # What's new

      ## 0.2.0
      _2026-09-18_
      - New: A whole new reading view
      """

  Scenario: A story that raised the version itself has its entry under that version, in a What's new commit
    Given the rig's main holds a package.json and a package-lock.json at version "0.1.2"
    And the rig's file in the vault names the version files "package.json" and "package-lock.json"
    And the rig's file in the vault also names the changelog files "public/changelog.json" and "CHANGELOG.md"
    And the work of "mw-gq6.1" is rebased onto that main
    And the story "mw-gq6.1" raised the version to "0.2.0" itself
    And the story "mw-gq6.1" carries the closing comment "What's new: New: A whole new reading view"
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the tip of "main" at the rig's origin is the commit "What's new 0.2.0 (mw-gq6.1)"
    And "main" at the rig's origin holds version "0.2.0" in "package.json" and "package-lock.json"
    And "public/changelog.json" at the top of "main" at the rig's origin is the entry "0.2.0", "2026-09-18", "mw-gq6.1", "new", "A whole new reading view"
    And "CHANGELOG.md" on "main" at the rig's origin reads:
      """
      # What's new

      ## 0.2.0
      _2026-09-18_
      - New: A whole new reading view
      """

  Scenario: A rig's changed-specs command is run on the specs the story added, after the gate
    Given the rig has a changed-specs command that logs the specs it is given
    And the story "mw-gq6.1" also added the spec "tests/e2e/talk-fit.spec.ts"
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And the story "mw-gq6.1" is closed
    And the rig's tests were run 1 times
    And the changed-specs command was run once, given: tests/e2e/talk-fit.spec.ts

  Scenario: A story that touched no spec runs no changed-specs command
    Given the rig has a changed-specs command that logs the specs it is given
    And the story "mw-gq6.1" also added the file "tests/unit/helper.test.ts"
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is closed
    And the changed-specs command was not run

  Scenario: A rig with no changed-specs command lands a story that added a spec as it always did
    Given the story "mw-gq6.1" also added the spec "tests/e2e/talk-fit.spec.ts"
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the work of "mw-gq6.1" is on "main" at the rig's origin
    And the story "mw-gq6.1" is closed
    And the changed-specs command was not run

  Scenario: A failing changed spec refuses the landing as tests-fail, naming the spec
    Given the rig has a changed-specs command that fails, saying "1 failed: talk-fit.spec.ts:26"
    And the story "mw-gq6.1" also added the spec "tests/e2e/talk-fit.spec.ts"
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is not closed
    And the story "mw-gq6.1" is held blocked
    And the report says it stopped for "tests-fail"
    And the story "mw-gq6.1" carries a comment quoting: tests/e2e/talk-fit.spec.ts
    And the story "mw-gq6.1" carries a comment quoting: 1 failed: talk-fit.spec.ts:26

  # mw-gq6.943: a changed-specs stop that names failing tests says, as the gate's
  # stop does (mw-gq6.929), which of them fail on main too.
  Scenario: A failing changed spec is labelled as failing on main too or on the branch only, and the stop is the same
    Given the rig has a changed-specs command that fails, naming the tests "--- FAIL: TestA" and "--- FAIL: TestB"
    And the rig has a named-tests command that fails on main alone, saying "--- FAIL: TestA"
    And the story "mw-gq6.1" also added the spec "tests/e2e/talk-fit.spec.ts"
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is not closed
    And the story "mw-gq6.1" is held blocked
    And the report says it stopped for "tests-fail"
    And the named-tests command was run on the story's tree alone and then on main, given: TestA TestB
    And the story "mw-gq6.1" carries a comment quoting: TestA: fails on main too
    And the story "mw-gq6.1" carries a comment quoting: TestB: branch only
    And the last ledger line holds:
      | not landed (tests-fail): |
      | TestA: fails on main too |
      | TestB: branch only       |

  Scenario: A changed spec that fails only on the merged result refuses that landing
    Given the other host landed its own work on "main" while "mw-gq6.1" was worked
    And the rig has a changed-specs command that fails only once "main" is merged in
    And the story "mw-gq6.1" also added the spec "tests/e2e/talk-fit.spec.ts"
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then nothing was landed on "main"
    And the story "mw-gq6.1" is not closed
    And the story "mw-gq6.1" carries a comment quoting: tests/e2e/talk-fit.spec.ts
