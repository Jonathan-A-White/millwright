Feature: mw land lands a batch rig's queue under one gate run
  On a rig whose file says landing = "batch", mw next queues each story that
  passes its close-out (features/next_batch.feature). mw land <rig> lands the
  queue (plans/0117, Land Rush 3): in a landing worktree detached at the
  target branch as the origin has it, it merges the queued branches oldest
  first by the rig's union rules, raises the version once, runs the rig's tests
  once on the batch under the gate lock and the calm rule, and only when that
  run is green does it push the target branch, as a fast-forward. Each story is then closed run=landed with a ledger line
  naming the batch; one whose claim another host holds is closed by this host
  taking the claim over, which a comment on the story records. A branch that conflicts is set aside, and
  the rest of the batch lands without it (the set-aside branch stays queued when it
  merges onto the main that batch landed, and is handed back at once when it does not); a red gate pushes nothing: the batch is then held, every story in it
  stays queued, and one mail tells the Mayor each story and why. A batch that
  asks the Mayor for nothing sends none: one that landed and handed back all it
  set aside, or one whose fixer the harness stopped until a set time. What the
  batch did is kept under runs/batch/<rig>/<n>/.

  Background:
    Given a factory whose vault holds a builder charter and a ledger
    And a rig "millwright" checked out from a bare origin of its own
    And a plan "mw-gq6" whose stories are worked on "vps" and target "main"
    And the rig lands its stories in batches

  Scenario: Three queued branches land in one push after one gate run
    Given these stories are queued for batch landing:
      | mw-gq6.1 |
      | mw-gq6.2 |
      | mw-gq6.3 |
    When mw lands the batch of the rig
    Then the batch landed on "main" in one push, forcing nothing
    And the rig's tests were run once on the batch
    And these stories are on "main" at the rig's origin, closed and recorded as landed, each with a ledger line naming batch 1:
      | mw-gq6.1 |
      | mw-gq6.2 |
      | mw-gq6.3 |
    And the batch records of batch 1 hold the merge order, the gate log and the outcome "landed"
    And metrics/factory.jsonl holds a line for batch 1 of the rig: 3 stories, 1 gate run, no fixer, outcome "green"
    And the Mayor was sent no mail saying the batch was held

  Scenario: A demo that a batch lands waits for the Governor's Looks good and is not closed (mw-gq6.616)
    Given the demo "mw-gq6.1", naming the files key "docs/demo-phone-steps.md", is queued for batch landing
    And these stories are queued for batch landing:
      | mw-gq6.2 |
    When mw lands the batch of the rig
    Then the batch landed on "main" in one push, forcing nothing
    And the demo "mw-gq6.1" waits for the Governor, though it landed
    And the story "mw-gq6.1" carries a comment quoting: A demo: left open for the Governor's 'Looks good'.
    And the batch's ledger holds a line landing "mw-gq6.1"
    And these stories are on "main" at the rig's origin, closed and recorded as landed, each with a ledger line naming batch 1:
      | mw-gq6.2 |

  Scenario: A story of the batch whose closing comment says an AC is not met lands marked and files a held bug (mw-gq6.602)
    Given these stories are queued for batch landing:
      | mw-gq6.1 |
    And the story "mw-gq6.1" has the acceptance:
      """
      1. The first thing works.
      2. The second thing works.
      """
    And the story "mw-gq6.1" carries the closing comment "Done.\nAC 2 NOT met: the harness refused the step.\nFor the rig memory: nothing"
    When mw lands the batch of the rig
    Then the batch landed on "main" in one push, forcing nothing
    And that mail's subject is "Landed, AC 2 NOT met: The story mw-gq6.1"
    And exactly 1 bug was filed under "mw-gq6"
    And the filed bug is titled "[bug] mw-gq6.1 landed without its AC 2: The second thing works."
    And the filed bug is held and labelled "bug" and "friction"

  Scenario: A batch's Landed mail leaves out the ledger's cells and names the batch's run folder
    Given these stories are queued for batch landing:
      | mw-gq6.1 |
    When mw lands the batch of the rig
    Then the batch landed on "main" in one push, forcing nothing
    And that mail's subject is "Landed: The story mw-gq6.1"
    And that mail's body holds:
      | landed by mw land in batch 1 |
    And that mail's body does not say "committed in the vault"
    And that mail's body does not say "the story is closed"
    And that mail's body does not say "| 20"
    And that mail's last line is: The whole report is in runs/batch/millwright/1/ and in the seat's ledger.

  Scenario: The after-landing command runs once for a batch whose rig checkout was already level with the batch commit (mw-gq6.484)
    Given the rig names a command to run after a landing
    And something else brings the rig checkout level with the origin the moment a push reaches it
    And these stories are queued for batch landing:
      | mw-gq6.1 |
      | mw-gq6.2 |
    When mw lands the batch of the rig
    Then the batch landed on "main" in one push, forcing nothing
    And the rig's after-landing command ran once, in the rig checkout, at the commit that landed on "main"
    And the batch report says: after landing: <the command>: ok
    And the batch report does not say: not brought up

  Scenario: The ledger lines of a batch are committed in the vault before the after-landing command runs (mw-gq6.493)
    Given the vault is a real git clone
    And the rig names a command to run after a landing, which looks at what the vault holds uncommitted
    And these stories are queued for batch landing:
      | mw-gq6.1 |
      | mw-gq6.2 |
    When mw lands the batch of the rig
    Then the batch landed on "main" in one push, forcing nothing
    And the rig's after-landing command found no modified tracked file in the vault
    And the vault holds no modified tracked file
    And the batch report says: record  runs/mw-gq6.2/after-landing.log
    And the vault's git history holds "runs/mw-gq6.2/after-landing.log", unmodified

  Scenario: The ledger line of a landed story is committed at once, even when mw is told to stop (mw-gq6.502)
    Given the vault is a real git clone
    And these stories are queued for batch landing:
      | mw-gq6.1 |
      | mw-gq6.2 |
    When mw lands the batch of the rig, stopped as soon as the first ledger line is written
    Then the vault held no modified tracked file as each story was closed
    And the vault holds no modified tracked file

  Scenario: The Landed mails, the log and the merge slot do not wait for the grist smoke (mw-gq6.626)
    Given the batch's landing changes the rig's grist, and its smoke looks at the world as it runs
    And these stories are queued for batch landing:
      | mw-gq6.1 |
      | mw-gq6.2 |
    When mw lands the batch of the rig
    Then the batch landed on "main" in one push, forcing nothing
    And the Landed mail of each of these stories was already sent when the smoke began:
      | mw-gq6.1 |
      | mw-gq6.2 |
    And the rig's merge slot was free while the smoke ran
    And mw land had printed a line for each step before the smoke began: "mw land: landed", "mw land: closed mw-gq6.2", "mw land: mailed Landed: mw-gq6.2"
    And mw land prints the smoke's result after the mails

  Scenario: The rig's next landing begins while the last one's grist smoke still runs (mw-apvyg8j)
    Given the batch's landing changes the rig's grist, and its smoke fails, begun apart and not ended until the scenario ends it
    And these stories are queued for batch landing:
      | mw-gq6.1 |
    When mw lands the batch of the rig
    Then the batch landed on "main" in one push, forcing nothing
    And the smoke of batch 1 was begun apart and had not run when mw land ended
    And mw land said the smoke was begun apart
    Given these stories are queued for batch landing:
      | mw-gq6.2 |
    When mw lands the batch of the rig
    Then the batch landed on "main" in one push, forcing nothing
    And the smoke of batch 2 was begun apart and had not run when mw land ended
    When the smokes begun apart end
    Then the smoke of each batch was made and the Mayor was mailed that the smoke of batch 2 failed

  Scenario: A grist smoke that fails after a batch lands mails the Mayor, naming the batch (mw-gq6.626)
    Given the batch's landing changes the rig's grist, and its smoke fails
    And these stories are queued for batch landing:
      | mw-gq6.1 |
    When mw lands the batch of the rig
    Then the batch landed on "main" in one push, forcing nothing
    And the Mayor is mailed that the grist smoke of the batch failed
    And mw land says "tutor/hello"

  Scenario: A story claimed on another host is closed by this host once its batch lands, and the takeover is noted on it
    Given the tracker acts as "mw@laptop", this host's mw
    And these stories are queued for batch landing:
      | mw-gq6.1 |
      | mw-gq6.2 |
    And "mw-gq6.2" is claimed by "builder@cloud1", on another host
    When mw lands the batch of the rig
    Then the batch landed on "main" in one push, forcing nothing
    And these stories are on "main" at the rig's origin, closed and recorded as landed, each with a ledger line naming batch 1:
      | mw-gq6.1 |
      | mw-gq6.2 |
    And the comment on "mw-gq6.2" says: mw@laptop took the claim over from builder@cloud1 to close it

  # mw-gq6.1833: .4 conflicts with .1, which lands, so it conflicts with the main
  # the batch landed too: it is handed back at once, not queued for a second
  # set-aside that is sure to come.
  Scenario: A fourth branch that conflicts is set aside and handed back at once while the other three land
    Given these stories are queued for batch landing:
      | mw-gq6.1 |
      | mw-gq6.2 |
      | mw-gq6.3 |
    And "mw-gq6.4" is queued for batch landing, writing "mw-gq6.1.md" with words of its own
    When mw lands the batch of the rig
    Then the batch set "mw-gq6.4" aside, naming "mw-gq6.1.md" in its conflict
    And the story "mw-gq6.4" is handed back to a Builder at once, off the batch queue, for its conflict with the main the batch landed
    And the Mayor was sent no mail saying the batch was held
    And these stories are on "main" at the rig's origin, closed and recorded as landed, each with a ledger line naming batch 1:
      | mw-gq6.1 |
      | mw-gq6.2 |
      | mw-gq6.3 |
    And the rig's tests were run once on the batch

  Scenario: A red gate pushes nothing, and the whole batch is held and mailed
    Given these stories are queued for batch landing:
      | mw-gq6.1 |
      | mw-gq6.2 |
      | mw-gq6.3 |
    And the rig's tests fail, saying "the batch is red"
    When mw lands the batch of the rig
    Then "main" at the rig's origin is where it was before the batch
    And these stories are still queued for batch landing, none of them closed:
      | mw-gq6.1 |
      | mw-gq6.2 |
      | mw-gq6.3 |
    And the batch is held, and the Mayor's mail names every story in it and says "the batch is red"
    And the batch records of batch 1 hold the merge order, the gate log and the outcome "held"
    And metrics/factory.jsonl holds a line for batch 1 of the rig: 3 stories, 1 gate run, no fixer, outcome "held"

  Scenario: The batch's gate runs the rig's changed-specs command once, on the union of the specs its stories added, after the tests (mw-gq6.627)
    Given "mw-gq6.1" is queued for batch landing, having also added the spec "tests/e2e/unlock-room.spec.ts"
    And "mw-gq6.2" is queued for batch landing, having also added the spec "tests/e2e/ipa-course.spec.ts"
    And these stories are queued for batch landing:
      | mw-gq6.3 |
    And the rig has a changed-specs command that logs the specs it is given
    When mw lands the batch of the rig
    Then the batch landed on "main" in one push, forcing nothing
    And the rig's tests were run once on the batch
    And the changed-specs command was run once, given the specs: tests/e2e/ipa-course.spec.ts tests/e2e/unlock-room.spec.ts
    And the gate log of batch 1 shows the tests' command, then the changed-specs command, with the text "tests/e2e/unlock-room.spec.ts"

  Scenario: A failing changed spec fails the batch's gate as failing tests do, and pushes nothing (mw-gq6.627)
    Given "mw-gq6.1" is queued for batch landing, having also added the spec "tests/e2e/unlock-room.spec.ts"
    And these stories are queued for batch landing:
      | mw-gq6.2 |
    And the rig has a changed-specs command that fails, saying "1 failed: unlock-room.spec.ts:12"
    When mw lands the batch of the rig
    Then "main" at the rig's origin is where it was before the batch
    And these stories are still queued for batch landing, none of them closed:
      | mw-gq6.1 |
      | mw-gq6.2 |
    And the batch is held, and the Mayor's mail names every story in it and says "1 failed: unlock-room.spec.ts:12"
    And the gate log of batch 1 shows the tests' command, then the changed-specs command, with the text "1 failed: unlock-room.spec.ts:12"
    And metrics/factory.jsonl holds a line for batch 1 of the rig: 2 stories, 1 gate run, no fixer, outcome "held"

  Scenario: A batch that added no spec runs no changed-specs command (mw-gq6.627)
    Given these stories are queued for batch landing:
      | mw-gq6.1 |
    And the rig has a changed-specs command that logs the specs it is given
    When mw lands the batch of the rig
    Then the batch landed on "main" in one push, forcing nothing
    And the changed-specs command was not run

  Scenario: A spec the rig's timing_tests name is left out of the changed-specs command, and the gate log says so (mw-gq6.682)
    Given "mw-gq6.1" is queued for batch landing, having also added the spec "tests/e2e/turn-pages-trace.spec.ts"
    And "mw-gq6.2" is queued for batch landing, having also added the spec "tests/e2e/ipa-course.spec.ts"
    And the rig's timing_tests name the spec "tests/e2e/turn-pages-trace.spec.ts"
    And the rig has a changed-specs command that logs the specs it is given
    When mw lands the batch of the rig
    Then the batch landed on "main" in one push, forcing nothing
    And the changed-specs command was run once, given the specs: tests/e2e/ipa-course.spec.ts
    And the gate log of batch 1 says "left out: timing test, runs nightly: tests/e2e/turn-pages-trace.spec.ts"

  Scenario: A rig with no changed-specs command lands a batch that added a spec as it always did (mw-gq6.627)
    Given "mw-gq6.1" is queued for batch landing, having also added the spec "tests/e2e/unlock-room.spec.ts"
    When mw lands the batch of the rig
    Then the batch landed on "main" in one push, forcing nothing
    And the rig's tests were run once on the batch
    And the changed-specs command was not run

  Scenario: --dry-run prints the batch it would make and changes nothing
    Given these stories are queued for batch landing:
      | mw-gq6.1 |
      | mw-gq6.2 |
    When mw lands the batch of the rig with --dry-run
    Then the dry run names "mw-gq6.1" then "mw-gq6.2" in the order it would merge them
    And "main" at the rig's origin is where it was before the batch
    And these stories are still queued for batch landing, none of them closed:
      | mw-gq6.1 |
      | mw-gq6.2 |
    And the rig's tests were not run on the batch
    And no batch record was kept
    And metrics/factory.jsonl holds no line for the rig
    And the Mayor was sent no mail saying the batch was held

  Scenario: A batch whose after-landing command passes asks the live site for its page once and writes a DEPLOYED-CHECKED on each story (mw-t5shinh.2)
    Given the rig's main holds a package.json and a package-lock.json at version "1.4.2"
    And the rig's file in the vault also holds the line "version_files = ['package.json', 'package-lock.json']"
    And the rig names a command to run after a landing
    And the rig's live site serves a page that holds the version "1.4.3"
    And these stories are queued for batch landing:
      | mw-gq6.1 |
      | mw-gq6.2 |
    When mw lands the batch of the rig
    Then the batch landed on "main" in one push, forcing nothing
    And "mw-gq6.1" carries one comment that begins "DEPLOYED-CHECKED by mw on"
    And "mw-gq6.2" carries one comment that begins "DEPLOYED-CHECKED by mw on"
    And that DEPLOYED-CHECKED comment says: version 1.4.3 was found on the page
    And that DEPLOYED-CHECKED comment does not say: VERIFIED
    And the live site was asked for its page 1 time

  Scenario: The batch raises the version once, with one changelog entry per story
    Given the rig's main holds a package.json and a package-lock.json at version "1.4.2"
    And the rig's file in the vault also holds the line "version_files = ['package.json', 'package-lock.json']"
    And the rig's file in the vault also names the changelog files "public/changelog.json" and "CHANGELOG.md"
    And these stories are queued for batch landing:
      | mw-gq6.1 |
      | mw-gq6.2 |
    When mw lands the batch of the rig
    Then the batch landed on "main" in one push, forcing nothing
    And "main" at the rig's origin holds version "1.4.3" in "package.json" and "package-lock.json"
    And "main" at the rig's origin has exactly 1 commits saying "Version 1.4.3 (batch 1 of millwright)"
    And "public/changelog.json" at the rig's origin lists the versions "1.4.3" then "1.4.3"
    And the newest entry of "public/changelog.json" at the rig's origin is for "mw-gq6.2", the next for "mw-gq6.1"
    And "CHANGELOG.md" on "main" at the rig's origin has one "## 1.4.3" heading and one date line under it

  Scenario: A batch that waited for the merge slot while the batch before it landed the same stories writes no What's new line again (mw-gq6.514)
    Given the rig's main holds a package.json and a package-lock.json at version "1.4.2"
    And the rig's file in the vault also holds the line "version_files = ['package.json', 'package-lock.json']"
    And the rig's file in the vault also names the changelog files "public/changelog.json" and "CHANGELOG.md"
    And these stories are queued for batch landing:
      | mw-gq6.1 |
      | mw-gq6.2 |
    And another mw land of the rig lands the queue while this one waits for the merge slot
    When mw lands the batch of the rig
    Then "main" at the rig's origin has exactly 1 commits saying "Version 1.4.3 (batch 1 of millwright)"
    And "main" at the rig's origin has exactly 0 commits saying "What's new 1.4.3 (batch 2 of millwright)"
    And "public/changelog.json" at the rig's origin lists the versions "1.4.3" then "1.4.3"
    And "CHANGELOG.md" on "main" at the rig's origin has one "## 1.4.3" heading and one date line under it

  Scenario: A batch landing on a changelog that lists a version's lines twice, each under a heading of its own, tidies it and says so (mw-gq6.514)
    Given the rig's main holds a package.json and a package-lock.json at version "1.4.2"
    And the rig's file in the vault also holds the line "version_files = ['package.json', 'package-lock.json']"
    And the rig's file in the vault also names the changelog files "public/changelog.json" and "CHANGELOG.md"
    And the rig's main holds a changelog that lists "mw-old.1" and "mw-old.2" twice under "1.4.2", each line under a heading of its own
    And these stories are queued for batch landing:
      | mw-gq6.1 |
    When mw lands the batch of the rig
    Then the batch landed on "main" in one push, forcing nothing
    And "public/changelog.json" at the rig's origin lists exactly 3 entry
    And "CHANGELOG.md" on "main" at the rig's origin reads:
      """
      # What's new

      ## 1.4.3
      _2026-09-18_
      - New: The story mw-gq6.1

      ## 1.4.2
      _2026-09-01_
      - New: Old two
      - New: Old one
      """
    And mw land says "public/changelog.json held a second entry for 1.4.2 mw-old.2: it is taken out"
    And mw land says "CHANGELOG.md had 1.4.2 under more than one heading: its blocks are folded into one"

  # Land Rush 5: a batch that was set aside or red is given one fixer, a Builder
  # session in the batch's landing worktree, and mw runs the rig's tests on the
  # batch again itself once the fixer has ended: the fixer's word is not the gate.

  Scenario: A red batch starts exactly one fixer, told every branch, the tests' tail and what it may not do, and lands once mw's own run is green
    Given the rig's file in the vault also holds the line "batch_fixer_model = 'haiku'"
    And the rig's file in the vault also holds the line "batch_fixer_turns = 12"
    And these stories are queued for batch landing:
      | mw-gq6.1 |
      | mw-gq6.2 |
      | mw-gq6.3 |
    And the rig's tests fail on the batch, saying "the batch is red", until "FIXED" is committed
    And mw land may start a fixer, which commits "FIXED" and says it touched "mw-gq6.2"
    When mw lands the batch of the rig
    Then exactly one fixer was started, for batch 1, in a landing worktree holding the work of every story in it
    And the fixer was started on the model "haiku" with at most 12 turns
    And the fixer's prompt names the branch of every story in the batch and the tests' last words "the batch is red"
    And the fixer's prompt says it may not push, revert a branch, drop a story's change, or delete, skip or loosen a test without saying so on that story
    And the batch landed on "main" in one push, forcing nothing
    And the rig's tests were run twice on the batch
    And the ledger line of "mw-gq6.2" says "resolved by the fixer", and those of the others do not:
      | mw-gq6.1 |
      | mw-gq6.3 |
    And metrics/factory.jsonl holds a line for batch 1 of the rig: 3 stories, 2 gate runs, a fixer, outcome "fixed"

  # mw-2891blf.19: the batch was begun before the host gave way. A host that gives
  # way starts no fixer and no run of the rig's tests after it, and leaves the
  # stories queued as they were.

  Scenario: A batch begun before give way turned on starts no fixer once the host gives way, and holds with the stories queued (mw-2891blf.19)
    Given these stories are queued for batch landing:
      | mw-gq6.1 |
      | mw-gq6.2 |
    And the rig's tests fail on the batch, saying "the batch is red", until "FIXED" is committed
    And mw land may start a fixer, which commits "FIXED" and says it touched "mw-gq6.2"
    And the host gives way from the batch's look number 2 at its give-way marker
    When mw lands the batch of the rig
    Then no fixer was started
    And the rig's tests were run once on the batch
    And the batch is held because the host gives way, and says since when
    And these stories are still queued for batch landing, none of them closed:
      | mw-gq6.1 |
      | mw-gq6.2 |

  Scenario: A batch begun before give way turned on runs no tests once the host gives way (mw-2891blf.19)
    Given these stories are queued for batch landing:
      | mw-gq6.1 |
    And the host gives way from the batch's look number 1 at its give-way marker
    When mw lands the batch of the rig
    Then the rig's tests were not run on the batch
    And the batch is held because the host gives way, and says since when
    And "main" at the rig's origin is where it was before the batch

  Scenario: A batch whose fixer has ended runs no second run of the tests once the host gives way (mw-2891blf.19)
    Given these stories are queued for batch landing:
      | mw-gq6.1 |
      | mw-gq6.2 |
    And the rig's tests fail on the batch, saying "the batch is red", until "FIXED" is committed
    And mw land may start a fixer, which commits "FIXED" and says it touched "mw-gq6.2"
    And the host gives way from the batch's look number 3 at its give-way marker
    When mw lands the batch of the rig
    Then the fixer was started only once
    And the rig's tests were run once on the batch
    And the batch is held because the host gives way, and says since when
    And "main" at the rig's origin is where it was before the batch
    And these stories are still queued for batch landing, none of them closed:
      | mw-gq6.1 |
      | mw-gq6.2 |

  Scenario: A check of the rig starts while the batch waits for its fixer or for the host to calm, and not while it runs the tests (mw-4hqh0en)
    Given these stories are queued for batch landing:
      | mw-gq6.1 |
      | mw-gq6.2 |
    And the rig's tests fail on the batch, saying "the batch is red", until "FIXED" is committed
    And mw land may start a fixer, which commits "FIXED" and says it touched "mw-gq6.2"
    And the host is busy when the batch first looks, and calms while it waits
    And a check of the rig tries to take the merge slot whenever the batch waits for its fixer or for the host, and when it runs the rig's tests
    When mw lands the batch of the rig
    Then the batch landed on "main" in one push, forcing nothing
    And the check could take the merge slot while the batch waited for its fixer
    And the check could take the merge slot while the batch waited for the host to calm
    And the check could not take the merge slot while the batch ran the rig's tests

  # mw-qqxlwm3.2: a batch some of whose branches merge lands them first, tested as
  # merged; the ones set aside stay queued, and are not waited for. Only a batch
  # of which every branch conflicts is given its fixer before a push.
  # A branch set aside for a conflict with a batch mate that landed conflicts
  # with the main as well, and is handed back at once (mw-gq6.1833).
  Scenario: A batch that sets one branch aside lands the rest first, starts no fixer for it, and hands it back with a note on why (mw-qqxlwm3.2)
    Given these stories are queued for batch landing:
      | mw-gq6.1 |
      | mw-gq6.2 |
    And "mw-gq6.3" is queued for batch landing, writing "mw-gq6.1.md" with words of its own
    And mw land may start a fixer, which merges "mw-gq6.3" keeping both sides and says it touched "mw-gq6.3"
    When mw lands the batch of the rig
    Then no fixer was started
    And the batch landed on "main" in one push, forcing nothing
    And the rig's tests were run once on the batch
    And these stories are on "main" at the rig's origin, closed and recorded as landed, each with a ledger line naming batch 1:
      | mw-gq6.1 |
      | mw-gq6.2 |
    And the story "mw-gq6.3" is handed back to a Builder at once, off the batch queue, for its conflict with the main the batch landed
    And the batch set "mw-gq6.3" aside, naming "mw-gq6.1.md" in its conflict
    And the Mayor was sent no mail saying the batch was held

  Scenario: A batch of which every branch was set aside for its conflicts is given the one fixer too, and lands once it has merged them (mw-gq6.503)
    Given these stories are queued for batch landing:
      | mw-gq6.1 |
      | mw-gq6.2 |
    And the other host landed a change to the same file as "mw-gq6.1" on "main"
    And the other host landed a change to the same file as "mw-gq6.2" on "main"
    And mw land may start a fixer, which merges "mw-gq6.1" and "mw-gq6.2" keeping both sides and says it touched "mw-gq6.1"
    When mw lands the batch of the rig
    Then exactly one fixer was started, for batch 1, in a landing worktree holding the work of every story in it
    And the fixer's prompt names "mw-gq6.1.md" in the conflict of "mw-gq6.1"
    And the fixer's prompt names "mw-gq6.2.md" in the conflict of "mw-gq6.2"
    And the batch landed on "main" in one push, forcing nothing
    And the rig's tests were run once on the batch
    And "mw-gq6.1" is closed and recorded as landed, and "mw-gq6.1.md" at the rig's origin holds the words of both "mw-gq6.1" and "other host"
    And the Mayor was sent no mail saying the batch was held

  Scenario: A batch of which every branch was set aside, when the fixer merges none of them, is held and mailed, and no second fixer is started (mw-gq6.503)
    Given these stories are queued for batch landing:
      | mw-gq6.1 |
      | mw-gq6.2 |
    And the other host landed a change to the same file as "mw-gq6.1" on "main"
    And the other host landed a change to the same file as "mw-gq6.2" on "main"
    And mw land may start a fixer, which commits "TRIED" and says it touched "mw-gq6.1"
    When mw lands the batch of the rig
    Then exactly one fixer was started, for batch 1, in a landing worktree holding the work of every story in it
    And the rig's tests were not run on the batch
    And these stories are still queued for batch landing, none of them closed:
      | mw-gq6.1 |
      | mw-gq6.2 |
    And the batch is held, and the Mayor's mail names every story in it and says "no branch of the batch merged onto main, even after its fixer"

  Scenario: A host still over its cores after the wait to calm runs no tests: the batch waits for the next landing, which lands it (mw-gq6.1007)
    Given these stories are queued for batch landing:
      | mw-gq6.1 |
      | mw-gq6.2 |
    And the rig's tests fail, saying "the batch is red"
    And mw land may start a fixer, which commits "FIXED" and says it touched "mw-gq6.2"
    And the host stays at a load of 30 on 20 cores through the wait for it to calm
    When mw lands the batch of the rig
    Then the rig's tests were not run on the batch
    And no fixer was started
    And mw land says "host still at load 30.0 of 20: the batch waits for the next landing"
    And "main" at the rig's origin is where it was before the batch
    And these stories are still queued for batch landing, none of them closed:
      | mw-gq6.1 |
      | mw-gq6.2 |
    And the Mayor was sent no mail saying the batch was held
    And no batch directory was kept for batch 1

  Scenario: The next landing takes the stories a busy host left queued, once the host has calmed (mw-gq6.1007)
    Given these stories are queued for batch landing:
      | mw-gq6.1 |
      | mw-gq6.2 |
    And the host stays at a load of 30 on 20 cores through the wait for it to calm
    When mw lands the batch of the rig
    Then the rig's tests were not run on the batch
    When the host calms and mw lands the batch of the rig again
    Then the batch landed on "main" in one push, forcing nothing
    And the rig's tests were run once on the batch
    And these stories are on "main" at the rig's origin, closed and recorded as landed, each with a ledger line naming batch 1:
      | mw-gq6.1 |
      | mw-gq6.2 |

  Scenario: A push the origin refuses holds the batch without a fixer, though one may be started (mw-gq6.503)
    Given these stories are queued for batch landing:
      | mw-gq6.1 |
      | mw-gq6.2 |
    And the origin refuses every push, saying:
      """
      push refused by the scenario
      """
    And mw land may start a fixer, which commits "TRIED" and says it touched "mw-gq6.1"
    When mw lands the batch of the rig
    Then no fixer was started
    And the batch is held, and the Mayor's mail names every story in it and says "the push to main failed"

  Scenario: A red batch whose failing test fails on main alone starts no fixer and is held on the bug that carries main's red (mw-gq6.645)
    Given these stories are queued for batch landing:
      | mw-gq6.1 |
      | mw-gq6.2 |
    And the rig's tests fail, saying "--- FAIL: TestTogether (0.01s)"
    And the rig has a named-tests command that fails on main alone, saying "--- FAIL: TestTogether"
    And mw land may start a fixer, which commits "TRIED" and says it touched "mw-gq6.1"
    When mw lands the batch of the rig
    Then no fixer was started
    And the named-tests command was run once, given: TestTogether
    And mw land says "main is red: TestTogether, carried by"
    And the Mayor was sent no mail saying the batch was held
    And "main" at the rig's origin is where it was before the batch

  Scenario: A rig with nothing queued is given no fixer (mw-gq6.503)
    Given mw land may start a fixer, which commits "TRIED" and says it touched "mw-gq6.1"
    When mw lands the batch of the rig
    Then no fixer was started

  Scenario: When mw's own run after the fixer is red, the batch is held and mailed, and no second fixer is started
    Given these stories are queued for batch landing:
      | mw-gq6.1 |
      | mw-gq6.2 |
    And the rig's tests fail, saying "the batch is still red"
    And mw land may start a fixer, which commits "TRIED" and says it touched "mw-gq6.1"
    When mw lands the batch of the rig
    Then exactly one fixer was started, for batch 1, in a landing worktree holding the work of every story in it
    And the rig's tests were run twice on the batch
    And "main" at the rig's origin is where it was before the batch
    And these stories are still queued for batch landing, none of them closed:
      | mw-gq6.1 |
      | mw-gq6.2 |
    And the batch is held, and the Mayor's mail names every story in it and says "the batch is still red"
    And the Mayor's mail about the batch says the fixer was given it and no second fixer was started

  Scenario: A held batch whose failing test names the changelog says mw wrote the What's new line itself (mw-gq6.942)
    Given the rig's main holds a package.json and a package-lock.json at version "1.4.2"
    And the rig's file in the vault also holds the line "version_files = ['package.json', 'package-lock.json']"
    And the rig's file in the vault also names the changelog files "public/changelog.json" and "CHANGELOG.md"
    And these stories are queued for batch landing:
      | mw-gq6.1 |
      | mw-gq6.2 |
    And the rig's tests fail, saying "changelog_test.go: public/changelog.json says maths"
    And mw land may start a fixer, which commits "TRIED" and says it touched "mw-gq6.1"
    When mw lands the batch of the rig
    Then the batch is held, and the Mayor's mail names every story in it and says "The failing tests name public/changelog.json: mw wrote its What's new line itself"

  Scenario: A batch held after its fixer committed keeps those commits in a bundle in its records, and the outcome and the Held mail name them (mw-gq6.865)
    Given these stories are queued for batch landing:
      | mw-gq6.1 |
      | mw-gq6.2 |
    And the rig's tests fail, saying "the batch is still red"
    And mw land may start a fixer, which commits "TRIED" and says it touched "mw-gq6.1"
    When mw lands the batch of the rig
    Then the batch is held, and the Mayor's mail names every story in it and says "the batch is still red"
    And the records of batch 1 hold fixer.bundle, which verifies, and the outcome and the Held mail name it and the fixer's commit "Mend the batch: TRIED"
    And the vault committed the fixer bundle of batch 1

  Scenario: A held batch's fixer commit that touches one story's files only is pushed to that story's branch, and the Held mail says where (mw-gq6.1014)
    Given these stories are queued for batch landing:
      | mw-gq6.1 |
      | mw-gq6.2 |
    And the rig's tests fail, saying "the batch is still red"
    And mw land may start a fixer, which commits "mw-gq6.1.md" and says it touched "mw-gq6.1"
    When mw lands the batch of the rig
    Then the batch is held, and the Mayor's mail names every story in it and says "the batch is still red"
    And the branch of "mw-gq6.1" at the rig's origin holds the fixer's commit "Mend the batch: mw-gq6.1.md"
    And the branch of "mw-gq6.2" at the rig's origin holds no commit of the fixer's
    And the outcome and the Held mail of batch 1 say the fixer's commit was pushed to "mw/mw-gq6.1"
    And the records of batch 1 hold fixer.bundle, which verifies, and the outcome and the Held mail name it and the fixer's commit "Mend the batch: mw-gq6.1.md"

  Scenario: A held batch's fixer commit that spans two stories' files stays in the bundle, named in the Held mail, and no story's branch gets it (mw-gq6.1014)
    Given these stories are queued for batch landing:
      | mw-gq6.1 |
      | mw-gq6.2 |
    And the rig's tests fail, saying "the batch is still red"
    And mw land may start a fixer, which commits one change to "mw-gq6.1.md" and "mw-gq6.2.md" and says it touched "mw-gq6.1"
    When mw lands the batch of the rig
    Then the batch is held, and the Mayor's mail names every story in it and says "the batch is still red"
    And the branch of "mw-gq6.1" at the rig's origin holds no commit of the fixer's
    And the branch of "mw-gq6.2" at the rig's origin holds no commit of the fixer's
    And the records of batch 1 hold fixer.bundle, which verifies, and the outcome and the Held mail name it and the fixer's commit "Mend the batch: both"
    And the outcome and the Held mail of batch 1 say no commit of the fixer's was pushed to a story's branch

  Scenario: A batch held after a fixer that committed nothing writes no bundle, and the outcome says so (mw-gq6.865)
    Given these stories are queued for batch landing:
      | mw-gq6.1 |
      | mw-gq6.2 |
    And the rig's tests fail, saying "the batch is still red"
    And mw land may start a fixer, which commits nothing and says it touched "mw-gq6.1"
    When mw lands the batch of the rig
    Then the batch is held, and the Mayor's mail names every story in it and says "the batch is still red"
    And the records of batch 1 hold no fixer.bundle, and the outcome says its fixer left no commits
    And metrics/factory.jsonl holds a line for batch 1 of the rig: 2 stories, 2 gate runs, a fixer, outcome "held"

  # mw next refuses a branch whose commits sign the work as a machine's
  # (AIAttribution); mw land holds a batch's branches to the same rule
  # (mw-gq6.506).

  Scenario: A branch with a signed commit is set aside naming the commit and the line, and a clean branch beside it still lands (mw-gq6.506)
    Given these stories are queued for batch landing:
      | mw-gq6.1 |
      | mw-gq6.3 |
    And "mw-gq6.2" is queued for batch landing, its branch then carrying a commit whose message says "Co-Authored-By: A Model <noreply@example.com>"
    When mw lands the batch of the rig
    Then the batch set "mw-gq6.2" aside, naming its signed commit and the line "Co-Authored-By: A Model <noreply@example.com>"
    And the story "mw-gq6.2" is still queued for batch landing
    And the Mayor's mail names "mw-gq6.2", its signed commit and the line "Co-Authored-By: A Model <noreply@example.com>"
    And the batch landed on "main" in one push, forcing nothing
    And these stories are on "main" at the rig's origin, closed and recorded as landed, each with a ledger line naming batch 1:
      | mw-gq6.1 |
      | mw-gq6.3 |
    And "mw-gq6.2.md" is not on "main" at the rig's origin

  # mw next runs the rig's changelog_check on a story's What's new line at its
  # close-out (mw-gq6.1610), but a comment added after the story was queued is
  # first read by mw land, which writes it into the batch: the batch runs the
  # same check on it before merging the story, and sets it aside, named, when
  # it refuses (mw-gq6.1745).
  Scenario: A What's new comment added after the story was queued, that the changelog check refuses, sets the story aside and the others land
    Given the rig's main holds a package.json and a package-lock.json at version "1.4.2"
    And the rig's file in the vault also holds the line "version_files = ['package.json', 'package-lock.json']"
    And the rig's file in the vault also names the changelog files "public/changelog.json" and "CHANGELOG.md"
    And the rig's file in the vault names the changelog check "! grep -qw maths public/changelog.json"
    And these stories are queued for batch landing:
      | mw-gq6.1 |
      | mw-gq6.2 |
    When the story "mw-gq6.2" is then given the closing comment "Done.\nWhat's new: New: A maths topic"
    And mw lands the batch of the rig
    Then the batch set "mw-gq6.2" aside, naming the changelog check and its What's new line
    And the story "mw-gq6.2" is still queued for batch landing
    And the Mayor's mail names "mw-gq6.2" and says "the rig's changelog check fails"
    And the batch landed on "main" in one push, forcing nothing
    And "main" at the rig's origin holds version "1.4.3" in "package.json" and "package-lock.json"
    And "public/changelog.json" at the rig's origin lists exactly 1 entry
    And "mw-gq6.2.md" is not on "main" at the rig's origin

  Scenario: A fixer commit that signs the work as a machine's stops the batch before any push, naming the commit (mw-gq6.506)
    Given these stories are queued for batch landing:
      | mw-gq6.1 |
      | mw-gq6.2 |
    And the rig's tests fail on the batch, saying "the batch is red", until "FIXED" is committed
    And mw land may start a fixer, which commits "FIXED" under a message saying "Generated with Claude Code" and says it touched "mw-gq6.1"
    When mw lands the batch of the rig
    Then exactly one fixer was started, for batch 1, in a landing worktree holding the work of every story in it
    And "main" at the rig's origin is where it was before the batch
    And these stories are still queued for batch landing, none of them closed:
      | mw-gq6.1 |
      | mw-gq6.2 |
    And the batch is held, and the Mayor's mail names every story in it and says "Generated with Claude Code"
    And the batch's hold names the fixer's signed commit

  # mw-gq6.472: a fixer the harness stopped for a limit of the factory's (its
  # usage limit, a rate limit, an overloaded API: HarnessStopOf) did no work to
  # judge, so the batch is not tested again and judged red after it. It is held
  # as a harness stop: the host claims nothing new until the reset, and a
  # landing before then starts no fixer, so none is spent on the limit.

  Scenario: A fixer the harness stops at its usage limit holds the batch until the reset, and no fixer is spent on it before then (mw-gq6.472)
    Given these stories are queued for batch landing:
      | mw-gq6.1 |
      | mw-gq6.2 |
    And the rig's tests fail on the batch, saying "the batch is red", until "FIXED" is committed
    And mw land may start a fixer, which the harness stops saying "You've hit your weekly limit · resets Sep 18, 3pm (UTC)"
    When mw lands the batch of the rig
    Then exactly one fixer was started, for batch 1, in a landing worktree holding the work of every story in it
    And the rig's tests were run once on the batch
    And "main" at the rig's origin is where it was before the batch
    And these stories are still queued for batch landing, none of them closed:
      | mw-gq6.1 |
      | mw-gq6.2 |
    And the batch is held for the harness's stop of its fixer, not its work, until "2026-09-18T15:00:00Z"
    And the Mayor was sent no mail saying the batch was held
    And this host claims nothing new until "2026-09-18T15:00:00Z"
    When mw lands the batch of the rig
    Then the fixer was started only once
    And the batch is held for the harness's stop of its fixer, not its work, until "2026-09-18T15:00:00Z"

  # mw-6ww.119.11.1.1: a rig whose gate is named as parts keeps what each part said
  # at the commit it ran at. A close-out of a story that was never given a whole
  # check's pass (the Builder ran the parts and left the last call to the
  # close-out) trusts the parts that passed at the queued tip and runs only the
  # rest: the batch's gate still runs the whole suite on what is pushed.

  Scenario: A story whose gate parts all passed at its tip is queued with no part run again (mw-6ww.119.11.1.1)
    Given the rig's gate is split into these parts:
      | name      | command                    |
      | lint      | printf 'lint\n' >> {log}   |
      | unit 1/2  | printf 'unit-1\n' >> {log} |
      | unit 2/2  | printf 'unit-2\n' >> {log} |
    And the story "mw-gq6.1" has been worked in its own worktree
    And the session of "mw-gq6.1" reported a plain success
    When a session checks "mw-gq6.1" part 1
    And a session checks "mw-gq6.1" part 2
    And a session checks "mw-gq6.1" part 3
    And mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is recorded as queued for batch landing
    And the parts that ran, in order, were: lint, unit-1, unit-2
    And the rig's tests were run 0 times
    And the last ledger line holds:
      | queued for batch landing                                                                 |
      | tested by mw check, parts at                                                             |
      | pass; changed specs run at close-out                                                     |
    And the last ledger line does not say "mw next re-ran the rig's tests"

  Scenario: A story with one part passed at an older tip has that one part alone run at the close-out (mw-6ww.119.11.1.1)
    Given the rig's gate is split into these parts:
      | name      | command                    |
      | lint      | printf 'lint\n' >> {log}   |
      | unit 1/2  | printf 'unit-1\n' >> {log} |
      | unit 2/2  | printf 'unit-2\n' >> {log} |
    And the story "mw-gq6.1" has been worked in its own worktree
    And the session of "mw-gq6.1" reported a plain success
    When a session checks "mw-gq6.1" part 1
    And the session of "mw-gq6.1" commits another change
    And a session checks "mw-gq6.1" part 2
    And a session checks "mw-gq6.1" part 3
    And mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is recorded as queued for batch landing
    And the parts that ran, in order, were: lint, unit-1, unit-2, lint
    And the rig's tests were run 0 times
    And the last ledger line holds:
      | queued for batch landing                         |
      | tested by mw check, parts 2, 3 of 3 at           |
      | part 1 (lint) run at close-out                   |

  Scenario: A story none of whose parts ran at its tip has every part run at the close-out (mw-6ww.119.11.1.1)
    Given the rig's gate is split into these parts:
      | name      | command                    |
      | lint      | printf 'lint\n' >> {log}   |
      | unit 1/2  | printf 'unit-1\n' >> {log} |
    And the story "mw-gq6.1" has been worked in its own worktree
    And the session of "mw-gq6.1" reported a plain success
    When mw closes out "mw-gq6.1"
    Then the story "mw-gq6.1" is recorded as queued for batch landing
    And the parts that ran, in order, were: lint, unit-1
    And the last ledger line holds:
      | mw next re-ran the rig's tests: pass |

  # mw-gq6.2009: batch_hosts names the hosts a busy home's batch may be handed
  # to, apart from data_hosts, which also keeps a data story off a host with no
  # data. Only this handing-on reads it.
  Scenario: A busy home hands its batch to a batch_hosts host, though it is no data host (mw-gq6.2009)
    Given lampas lands in batches, its file naming data_hosts "laptop,desktop" and batch_hosts "cloud1,cloud2", with two stories queued
    And the home "laptop" is at a load of 26 on 20 cores
    And these hosts say they have room, each at a load of its own: desktop at 0.1, cloud2 at 3, cloud1 at 4, cloud3 at 0.2
    When the batch-land job runs on the busy home
    Then the batch was landed on "cloud2", and not on the home
    And no batch was landed on "desktop"
    And no batch was landed on "cloud3"

  # mw-gq6.2299: a host whose disk guard would refuse a new Builder cannot run the
  # failing tests alone or start a fixer, so it takes no batch from another host.
  Scenario: A busy home passes over a disk-short host and says why once (mw-gq6.2299)
    Given lampas lands in batches, its file naming data_hosts "laptop,desktop" and batch_hosts "cloud1,desktop", with two stories queued
    And the home "laptop" is at a load of 26 on 20 cores
    And these hosts say they have room, each at a load of its own: desktop at 0.1, cloud1 at 4
    And "desktop" says a disk of its own is short: "this WSL host cannot see its Windows drive"
    When the batch-land job runs on the busy home
    Then the batch was landed on "cloud1", and not on the home
    And no batch was landed on "desktop"
    And the follower said once "lampas: desktop takes no batch: this WSL host cannot see its Windows drive"
