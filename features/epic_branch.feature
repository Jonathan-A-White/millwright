Feature: A story whose branch is epic/<epic id> lands there by itself
  An epic's stories can build on each other on a branch of their own, epic/<epic
  id> (docs/epic-branch.md, mw-svhwiaj.8). mw next lands a story whose branch is
  one as soon as its own check has passed, whatever the rig's landing mode: no
  batch, no version, no What's new line, no after-landing command. The story that
  waits on it is started by the same run, from the branch as it now is. The
  epic's last story, whose branch is main, is an ordinary one.

  Background:
    Given a factory whose vault holds a builder charter and a ledger
    And a rig "millwright" checked out from a bare origin of its own
    And the rig's main holds a package.json and a package-lock.json at version "0.1.2"
    And the rig's main already holds a changelog with the entry "0.1.2" saying "An earlier thing"
    And the rig's file in the vault names the version files "package.json" and "package-lock.json"
    And the rig's file in the vault also names the changelog files "public/changelog.json" and "CHANGELOG.md"
    And the rig's file in the vault also holds the line "landing = 'batch'"
    And the epic branch "epic/mw-x" is cut from main at the rig's origin
    And a plan "mw-x" whose stories are worked on "vps" and target "epic/mw-x"
    And the story "mw-x.1" has been worked in its own worktree
    And the session of "mw-x.1" reported a plain success

  Scenario: A step whose check passed at its tip lands on the epic branch, and the step that waits on it starts from there
    Given the terminal still holds the exited session of "mw-x.1"
    And the story "mw-x.2" is planned and ready to be worked here
    And the story "mw-x.2" is made to wait on "mw-x.1"
    When a session checks "mw-x.1"
    And mw closes out "mw-x.1"
    Then the check passes
    And the work of "mw-x.1" is on "epic/mw-x" at the rig's origin
    And it landed as a fast-forward
    And the story "mw-x.1" is closed
    And the story "mw-x.1" was not queued for batch landing
    And main at the rig's origin has not moved
    And the rig's tests were run 1 times
    And the last ledger line says it was tested by mw check at the commit now at the tip of "epic/mw-x"
    And the last ledger line does not say "mw next re-ran the rig's tests"
    And a fresh session is running for "mw-x.2"
    And the worktree of "mw-x.2" was cut from the tip of "epic/mw-x" at the rig's origin

  Scenario: A step no check passed for is tested by its close-out, once
    When mw closes out "mw-x.1"
    Then the work of "mw-x.1" is on "epic/mw-x" at the rig's origin
    And the rig's tests were run 1 times
    And the last ledger line holds:
      | landed on epic/mw-x and not on main yet |
      | mw next re-ran the rig's tests: pass    |

  Scenario: An epic branch that moved is merged and tested once, on the result
    When a session checks "mw-x.1"
    Then the check passes
    Given another step landed on "epic/mw-x" at the rig's origin
    When mw closes out "mw-x.1"
    Then the work of "mw-x.1" is on "epic/mw-x" at the rig's origin
    And it landed as a merge commit
    And the rig's tests were run 2 times
    And the last ledger line holds:
      | tested by mw check at                    |
      | the merged result was tested by mw next  |
    And main at the rig's origin has not moved

  Scenario: A rig that lands each story by itself trusts the step's check the same way
    Given the rig lands its stories each by itself
    When a session checks "mw-x.1"
    And mw closes out "mw-x.1"
    Then the work of "mw-x.1" is on "epic/mw-x" at the rig's origin
    And it landed as a fast-forward
    And the rig's tests were run 1 times
    And main at the rig's origin has not moved

  Scenario: No version is raised and no What's new line is written for a step
    Given the rig's file in the vault names the changelog check "false"
    When the story "mw-x.1" is then given the closing comment "Done.\nWhat's new: New: A step of the piece"
    And mw closes out "mw-x.1"
    Then the work of "mw-x.1" is on "epic/mw-x" at the rig's origin
    And these files on "epic/mw-x" at the rig's origin are byte for byte those of main:
      | package.json          |
      | package-lock.json     |
      | public/changelog.json |
      | CHANGELOG.md          |

  Scenario: A step is not deployed, and its mail, close reason and ledger line say it is not on main yet
    Given the rig names a command to run after a landing
    When mw closes out "mw-x.1"
    Then the rig's after-landing command did not run
    And exactly one mail was sent, to "mayor" from "mw@vps"
    And that mail's first line is: next on vps: mw-x.1
    And that mail's body says: on epic/mw-x and not on main yet
    And that mail's body does not say "NOT RUN"
    And the close reason of "mw-x.1" begins "landed on epic/mw-x and not on main yet (fast-forward, " and names the commit that landed on "epic/mw-x"
    And the last ledger line holds:
      | landed on epic/mw-x and not on main yet |

  Scenario: A story of the same rig on main is queued for its batch as before
    Given a plan "mw-y" whose stories are worked on "vps" and target "main"
    And the story "mw-y.1" has been worked in its own worktree
    And the session of "mw-y.1" reported a plain success
    When mw closes out "mw-y.1"
    Then the story "mw-y.1" is recorded as queued for batch landing
    And nothing was landed on "main"
