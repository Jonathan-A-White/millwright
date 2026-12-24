Feature: A Builder's own check runs the tests its change reaches
  A rig's whole suite can take a Builder hours of its session, where its change is
  minutes. A host can say [builder_gate] <rig> = "related": mw check of a story
  then runs the rig's [related_tests] line, given the files the story's branch
  changed, as the one part of its gate, "reached", in place of the rig's parts
  (mw-svhwiaj.3). mw next trusts its pass at the tip as it trusts the parts'. mw
  check --whole runs every part; a branch that leaves no file for the line, and a
  rig without the key, are gated whole.

  Background:
    Given a factory whose vault holds a builder charter and a ledger
    And a rig "millwright" checked out from a bare origin of its own
    And a plan "mw-gq6" whose stories are worked on "vps" and target "main"
    And the rig's gate is split into these parts:
      | name      | command                          |
      | lint      | printf 'lint\n' >> {log}         |
      | unit      | printf 'unit\n' >> {log}         |
    And the rig has a related-tests command that logs the files it is given
    And the story "mw-gq6.2" has been worked in its own worktree, changing only these files:
      | src/dates.ts  |
      | src/review.ts |

  Scenario: With the key, the check runs the line once on the branch's files, and none of the parts
    Given the host gates a Builder's own check of the rig by the tests its change reaches
    When a session checks "mw-gq6.2" part 1
    Then the check part passes
    And the related-tests command was run once, given: src/dates.ts src/review.ts
    And no part of the rig's gate ran
    And the rig's tests were run 0 times
    And the check prints: reached  2 changed file(s)
    And the check prints: part 1 of 1 (reached) passed

  Scenario: The last call says so first, runs nothing again and reports the gate green
    Given the host gates a Builder's own check of the rig by the tests its change reaches
    When a session checks "mw-gq6.2" part 1
    And a session checks "mw-gq6.2"
    Then the check passes
    And the check prints: reached  2 changed file(s)
    And the check prints: the gate ran as the tests the change reaches (2 changed file(s)), not as the rig's parts, and it passed at the tip
    And the related-tests command was run once, given: src/dates.ts src/review.ts
    And no part of the rig's gate ran
    And the check log of "mw-gq6.2" holds: reached  2 changed file(s)

  Scenario: A check whose one part has not run names it, and none of the rig's parts
    Given the host gates a Builder's own check of the rig by the tests its change reaches
    When a session checks "mw-gq6.2"
    Then the check fails
    And the check prints: part 1 (reached) has not been run at this commit: mw check mw-gq6.2 --part 1
    And the check does not print: part 2

  Scenario: There is no second part
    Given the host gates a Builder's own check of the rig by the tests its change reaches
    When a session checks "mw-gq6.2" part 2
    Then the check part fails
    And the check part error says: is one part (reached), so there is no part 2
    And the related-tests command was not run
    And no part of the rig's gate ran

  Scenario: A red run names its failing tests, as a red part does
    Given the host gates a Builder's own check of the rig by the tests its change reaches
    And the rig has a related-tests command that fails, saying " FAIL  tests/unit/dates.test.ts > dates > names the day"
    When a session checks "mw-gq6.2" part 1
    Then the check part fails
    And the check prints: part 1 of 1 (reached) failed
    And the check prints: tests/unit/dates.test.ts > dates > names the day
    And the check part error says: part 1 of 1 (reached) did not pass
    And the run of "mw-gq6.2" holds the file "check-1-part-1.log" saying: tests/unit/dates.test.ts > dates > names the day

  Scenario: A reached run that outlasts the call goes on as a process of its own
    Given the host gates a Builder's own check of the rig by the tests its change reaches
    And the part "reached" runs for 700 seconds on the call's clock
    When a session checks "mw-gq6.2" part 1 in one foreground call
    Then the check part fails
    And the check prints: reached  2 changed file(s)
    And the check part error says: part 1 of 1 (reached) is still running

  Scenario: --whole runs every part, and the reached pass is not read as the rig's part 1
    Given the host gates a Builder's own check of the rig by the tests its change reaches
    When a session checks "mw-gq6.2" part 1
    And a session checks the whole of "mw-gq6.2"
    Then the check fails
    And the check prints: part 1 (lint) has not been run at this commit: mw check mw-gq6.2 --part 1 --whole
    When a session checks the whole of "mw-gq6.2" part 1
    And a session checks the whole of "mw-gq6.2" part 2
    And a session checks the whole of "mw-gq6.2"
    Then the check passes
    And the check prints: the gate ran as 2 parts and every part passed at the tip
    And the check does not print: reached
    And the parts that ran, in order, were: lint, unit

  Scenario: A pass of the rig's own part 1 is not read as the reached part's
    Given the host gates a Builder's own check of the rig by the tests its change reaches
    When a session checks the whole of "mw-gq6.2" part 1
    And a session checks "mw-gq6.2"
    Then the check fails
    And the check prints: part 1 (reached) has not been run at this commit

  Scenario: A rig without the key runs its parts, whatever related-tests line it names
    When a session checks "mw-gq6.2" part 2
    Then the check part passes
    And the parts that ran, in order, were: unit
    And the related-tests command was not run
    And the check does not print: reached

  Scenario: A branch that leaves no file for the line is gated whole
    Given the host gates a Builder's own check of the rig by the tests its change reaches
    And the story "mw-gq6.1" has been worked in its own worktree
    And the story "mw-gq6.1" changed nothing but deleting the file "README.md"
    When a session checks "mw-gq6.1" part 2
    Then the check part passes
    And the parts that ran, in order, were: unit
    And the related-tests command was not run
    When a session checks "mw-gq6.1"
    Then the check prints: the branch leaves no file for the rig's [related_tests] line, so the rig's whole gate runs

  Scenario: The data scope goes first where both would apply
    Given the host gates a Builder's own check of the rig by the tests its change reaches
    And the host names the rig's data files as "src/**" and checks them with "printf 'data\n' >> {log}"
    When a session checks "mw-gq6.2" part 1
    Then the check part passes
    And the parts that ran, in order, were: data
    And the related-tests command was not run

  Scenario: A batch rig queues the story on the reached pass at its tip, and the ledger says so
    Given the rig lands its stories in batches
    And the host gates a Builder's own check of the rig by the tests its change reaches
    And the session of "mw-gq6.2" reported a plain success
    When a session checks "mw-gq6.2" part 1
    And mw closes out "mw-gq6.2"
    Then the story "mw-gq6.2" is recorded as queued for batch landing
    And no part of the rig's gate ran
    And the rig's tests were run 0 times
    And the related-tests command was run once, given: src/dates.ts src/review.ts
    And the last ledger line holds:
      | tested by mw check, reached at |
      | pass (2 changed file(s))       |

  Scenario: A batch rig queues the story on a last call's pass, and the ledger says it was the reached tests
    Given the rig lands its stories in batches
    And the host gates a Builder's own check of the rig by the tests its change reaches
    And the session of "mw-gq6.2" reported a plain success
    When a session checks "mw-gq6.2" part 1
    And a session checks "mw-gq6.2"
    And mw closes out "mw-gq6.2"
    Then the story "mw-gq6.2" is recorded as queued for batch landing
    And no part of the rig's gate ran
    And the last ledger line holds:
      | tested by mw check, reached at |
    And the last ledger line does not say "tested by mw check at"

  Scenario: A batch rig trusts every part of a --whole check
    Given the rig lands its stories in batches
    And the host gates a Builder's own check of the rig by the tests its change reaches
    And the session of "mw-gq6.2" reported a plain success
    When a session checks the whole of "mw-gq6.2" part 1
    And a session checks the whole of "mw-gq6.2" part 2
    And mw closes out "mw-gq6.2"
    Then the story "mw-gq6.2" is recorded as queued for batch landing
    And the parts that ran, in order, were: lint, unit
    And the last ledger line holds:
      | tested by mw check, parts at |

  Scenario: A batch rig does not trust a reached pass of an earlier commit
    Given the rig lands its stories in batches
    And the host gates a Builder's own check of the rig by the tests its change reaches
    And the session of "mw-gq6.2" reported a plain success
    When a session checks "mw-gq6.2" part 1
    And the session of "mw-gq6.2" commits another change
    And mw closes out "mw-gq6.2"
    Then the story "mw-gq6.2" is recorded as queued for batch landing
    And the last ledger line does not say "tested by mw check"
    And the parts that ran, in order, were: lint, unit

  Scenario: A rig that lands each lands the story on the reached pass at its tip
    Given the rig lands its stories each by itself
    And the host gates a Builder's own check of the rig by the tests its change reaches
    And the session of "mw-gq6.2" reported a plain success
    When a session checks "mw-gq6.2" part 1
    And mw closes out "mw-gq6.2"
    Then the story "mw-gq6.2" is closed
    And no part of the rig's gate ran
    And the last ledger line holds:
      | landed on main                 |
      | tested by mw check, reached at |

  Scenario: A rig that lands each does not trust a reached pass of an earlier commit
    Given the rig lands its stories each by itself
    And the host gates a Builder's own check of the rig by the tests its change reaches
    And the session of "mw-gq6.2" reported a plain success
    When a session checks "mw-gq6.2" part 1
    And the session of "mw-gq6.2" commits another change
    And mw closes out "mw-gq6.2"
    Then the story "mw-gq6.2" is closed
    And the last ledger line does not say "tested by mw check"
    And the last ledger line holds:
      | mw next re-ran the rig's tests: pass |
