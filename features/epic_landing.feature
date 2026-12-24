Feature: The story that puts an epic branch on main lands only on a whole pass
  An epic's steps land on epic/<epic id> on the tests their change reaches alone
  (docs/epic-branch.md). Its last story, on main and labelled epic-landing, merges
  that branch and is the one run of everything on all of them: mw check runs every
  part of the rig's gate and the changed specs whatever [builder_gate] says, mw
  next trusts no shorter pass, and both refuse it while origin's epic branch has
  commits its branch lacks (mw-svhwiaj.11). From there it is a story like any
  other. Without the label it is one in every way.

  Background:
    Given a factory whose vault holds a builder charter and a ledger
    And a rig "millwright" checked out from a bare origin of its own
    And the rig's main holds a package.json and a package-lock.json at version "0.1.2"
    And the rig's file in the vault names the version files "package.json" and "package-lock.json"
    And the rig's file in the vault also holds the line "landing = 'batch'"
    And the epic branch "epic/mw-x" is cut from main at the rig's origin
    And another step landed on "epic/mw-x" at the rig's origin
    And a plan "mw-x" whose stories are worked on "vps" and target "main"
    And the rig's gate is split into these parts:
      | name | command                  |
      | lint | printf 'lint\n' >> {log} |
      | unit | printf 'unit\n' >> {log} |
    And the rig has a related-tests command that logs the files it is given
    And the host gates a Builder's own check of the rig by the tests its change reaches
    And the story "mw-x.1" has been worked in its own worktree, changing only these files:
      | src/dates.ts |
    And the branch of "mw-x.1" has merged "epic/mw-x"
    And the session of "mw-x.1" reported a plain success

  Scenario: A reached pass alone at the tip is refused, naming the command to run
    When a session checks "mw-x.1" part 1
    And a session checks "mw-x.1"
    Then the check passes
    Given the story "mw-x.1" is labelled "epic-landing"
    When mw closes out "mw-x.1"
    Then the report says it stopped for "epic-landing"
    And the close-out's reason says: what passed at
    And the close-out's reason says: is the reached check alone
    And the close-out's reason says: run `mw check mw-x.1`
    And the story "mw-x.1" was never queued
    And no part of the rig's gate ran

  Scenario: A reached part run and no last call after it is refused the same way
    When a session checks "mw-x.1" part 1
    Given the story "mw-x.1" is labelled "epic-landing"
    When mw closes out "mw-x.1"
    Then the report says it stopped for "epic-landing"
    And the close-out's reason says: is the reached check alone

  Scenario: A whole pass at the tip is queued
    Given the story "mw-x.1" is labelled "epic-landing"
    When a session checks "mw-x.1" part 1
    And a session checks "mw-x.1" part 2
    And a session checks "mw-x.1"
    Then the check passes
    And the check prints: mw-x.1 is labelled epic-landing, so its check runs every part of the rig's gate and the changed specs
    When mw closes out "mw-x.1"
    Then the story "mw-x.1" is recorded as queued for batch landing
    And the parts that ran, in order, were: lint, unit
    And the related-tests command was not run
    And the rig's tests were run 0 times

  Scenario: With no check at all the close-out runs the whole gate, never the reached tests
    Given the story "mw-x.1" is labelled "epic-landing"
    When mw closes out "mw-x.1"
    Then the story "mw-x.1" is recorded as queued for batch landing
    And the parts that ran, in order, were: lint, unit
    And the related-tests command was not run

  Scenario: A step landed after the merge is refused, naming how many and the merge
    Given the story "mw-x.1" is labelled "epic-landing"
    When a session checks "mw-x.1" part 1
    And a session checks "mw-x.1" part 2
    And a session checks "mw-x.1"
    Given a later step landed on "epic/mw-x" at the rig's origin
    When mw closes out "mw-x.1"
    Then the report says it stopped for "epic-landing"
    And the close-out's reason says: origin/epic/mw-x has 1 commit that mw/mw-x.1 lacks
    And the close-out's reason says: merge origin/epic/mw-x`
    And the story "mw-x.1" was never queued

  Scenario: An epic with no branch at the origin is refused, and the close-out says so
    Given a plan "mw-y" whose stories are worked on "vps" and target "main"
    And the story "mw-y.1" has been worked in its own worktree
    And the session of "mw-y.1" reported a plain success
    And the story "mw-y.1" is labelled "epic-landing"
    When mw closes out "mw-y.1"
    Then the report says it stopped for "epic-landing"
    And the close-out's reason says: there is no epic/mw-y at origin
    And the story "mw-y.1" was never queued
