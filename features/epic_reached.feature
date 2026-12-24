Feature: A step of an epic branch is checked by the tests its change reaches
  A story whose branch is epic/<epic id> is a step of a piece whose landing on
  main is preceded by a whole run (docs/epic-branch.md), so it need not wait for
  its whole gate. When the rig names a [related_tests] line, mw check of it runs
  that line on the files the step changed since the epic branch, as the one part
  "reached", with or without the host's [builder_gate] key (mw-svhwiaj.10).
  mw next trusts that pass at the tip. --whole runs every part, and the step's
  changed specs run either way.

  Background:
    Given a factory whose vault holds a builder charter and a ledger
    And a rig "millwright" checked out from a bare origin of its own
    And the epic branch "epic/mw-x" is cut from main at the rig's origin
    And another step landed on "epic/mw-x" at the rig's origin
    And a plan "mw-x" whose stories are worked on "vps" and target "epic/mw-x"
    And the rig's gate is split into these parts:
      | name | command               |
      | lint | printf 'lint\n' >> {log} |
      | unit | printf 'unit\n' >> {log} |
    And the rig has a related-tests command that logs the files it is given
    And the story "mw-x.1" has been worked in its own worktree cut from "epic/mw-x", changing only these files:
      | src/dates.ts  |
      | src/review.ts |

  Scenario: With no key, the check runs the line once on the files changed since the epic branch, and none of the parts
    When a session checks "mw-x.1" part 1
    Then the check part passes
    And the check prints: reached  2 changed file(s)
    And the check prints: a step of epic/mw-x
    And the check prints: part 1 of 1 (reached) passed
    And the related-tests command was run once, given: src/dates.ts src/review.ts
    And no part of the rig's gate ran
    When a session checks "mw-x.1"
    Then the check passes
    And the check prints: a step of epic/mw-x
    And the check prints: the gate ran as the tests the change reaches (2 changed file(s)), not as the rig's parts, and it passed at the tip
    And the related-tests command was run once, given: src/dates.ts src/review.ts
    And the rig's tests were run 0 times

  Scenario: A check whose one part has not run names it, and none of the rig's parts
    When a session checks "mw-x.1"
    Then the check fails
    And the check prints: part 1 (reached) has not been run at this commit: mw check mw-x.1 --part 1
    And the check does not print: part 2

  Scenario: mw next trusts the pass at the tip and runs no test again
    Given the session of "mw-x.1" reported a plain success
    When a session checks "mw-x.1" part 1
    And a session checks "mw-x.1"
    And mw closes out "mw-x.1"
    Then the story "mw-x.1" is closed
    And it landed as a fast-forward
    And no part of the rig's gate ran
    And the rig's tests were run 0 times
    And the related-tests command was run once, given: src/dates.ts src/review.ts
    And the last ledger line holds:
      | landed on epic/mw-x and not on main yet |
      | tested by mw check, reached at          |

  Scenario: mw next does not trust the pass once the story's branch has moved
    Given the session of "mw-x.1" reported a plain success
    When a session checks "mw-x.1" part 1
    And a session checks "mw-x.1"
    And the session of "mw-x.1" commits another change
    And mw closes out "mw-x.1"
    Then the story "mw-x.1" is closed
    And the last ledger line does not say "tested by mw check"
    And the parts that ran, in order, were: lint, unit

  Scenario: --whole runs every part of a step, and the step's changed specs
    Given the rig has a changed-specs command that logs the specs it is given
    And the story "mw-x.1" also added the spec "tests/e2e/journey.spec.ts"
    When a session checks the whole of "mw-x.1" part 1
    And a session checks the whole of "mw-x.1" part 2
    And a session checks the whole of "mw-x.1"
    Then the check passes
    And the check does not print: reached
    And the parts that ran, in order, were: lint, unit
    And the related-tests command was not run
    And the changed-specs command was run once, given: tests/e2e/journey.spec.ts

  Scenario: A step's own changed specs run after the reached part
    Given the rig has a changed-specs command that logs the specs it is given
    And the story "mw-x.1" also added the spec "tests/e2e/journey.spec.ts"
    When a session checks "mw-x.1" part 1
    And a session checks "mw-x.1"
    Then the check passes
    And the changed-specs command was run once, given: tests/e2e/journey.spec.ts
    And no part of the rig's gate ran

  Scenario: A step of a rig with no related-tests line runs the whole gate, as before
    Given the host's config names no related-tests line for the rig
    When a session checks "mw-x.1" part 2
    Then the check part passes
    And the parts that ran, in order, were: unit
    When a session checks "mw-x.1"
    Then the check does not print: reached
    And the check does not print: related_tests

  Scenario: A step that leaves no file for the line runs the whole gate, and says why
    Given the story "mw-x.2" has been worked in its own worktree cut from "epic/mw-x", only deleting the file "another-step.md"
    When a session checks "mw-x.2" part 2
    Then the check part passes
    And the parts that ran, in order, were: unit
    And the related-tests command was not run
    When a session checks "mw-x.2"
    Then the check prints: the branch leaves no file for the rig's [related_tests] line, so the rig's whole gate runs
