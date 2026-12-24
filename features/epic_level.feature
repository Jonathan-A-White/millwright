Feature: Once a day mw merges main into each open epic branch
  An epic's stories build on each other on epic/<epic id> (docs/epic-branch.md,
  mw-svhwiaj.12) while main moves on without them. `mw epic level <epic id>` merges
  main into that branch, runs the rig's related-tests line on the result, given the
  files the epic changed and none that only main did, and pushes it when they
  pass. A conflict or a red run pushes nothing and mails the Mayor. The home's
  follower does it once a UTC day for each branch that lacks commits of main. A
  branch is left alone while the epic's landing story, the one labelled
  epic-landing, is claimed or queued for a batch (mw-svhwiaj.29).

  Background:
    Given the rig "lampas" has the epic branch "epic/mw-x", for the open epic "mw-x", with a step that added "history.ts"

  Scenario: A branch behind main gets main merged in, tested on the epic's own files
    Given main of the epic's rig has since added "psalter.ts"
    When mw epic level is run for "mw-x"
    Then "epic/mw-x" at the origin of the epic's rig holds "history.ts" and "psalter.ts"
    And the epic's related-tests line was run 1 times, given: history.ts
    And main at the origin of the epic's rig was not moved by the level
    And the level mailed the Mayor nothing
    And the level left no worktree behind

  Scenario: A rig with no related-tests line runs its tests
    Given the epic's rig has no related-tests line
    And main of the epic's rig has since added "psalter.ts"
    When mw epic level is run for "mw-x"
    Then "epic/mw-x" at the origin of the epic's rig holds "history.ts" and "psalter.ts"
    And the epic's rig ran its whole tests 1 times

  Scenario: A conflict in a file the rig merges by union is no conflict
    Given the epic's rig merges "notes.md" by union
    And the epic and main have each added their own line to "notes.md"
    When mw epic level is run for "mw-x"
    Then "epic/mw-x" at the origin of the epic's rig holds "history.ts" and "notes.md"
    And the epic's related-tests line was run 1 times, given: history.ts notes.md

  Scenario: A conflict pushes nothing and mails the Mayor once, naming the files
    Given the epic and main have each added their own line to "shared.ts"
    When mw epic level is run for "mw-x"
    And mw epic level is run for "mw-x"
    Then "epic/mw-x" at the origin of the epic's rig was not moved by the level
    And the epic's related-tests line was run 0 times
    And the level mailed the Mayor once, naming "epic/mw-x" and "shared.ts"
    And the level left no worktree behind

  Scenario: A red run pushes nothing and mails the Mayor once, naming the tests
    Given main of the epic's rig has since added "psalter.ts"
    And the epic's related-tests line fails, saying "--- FAIL: TestHistoryOpens (0.01s)"
    When mw epic level is run for "mw-x"
    And mw epic level is run for "mw-x"
    Then "epic/mw-x" at the origin of the epic's rig was not moved by the level
    And the level mailed the Mayor once, naming "epic/mw-x" and "TestHistoryOpens"
    And the level left no worktree behind

  Scenario: A branch that already holds main is left alone
    When mw epic level is run for "mw-x"
    Then "epic/mw-x" at the origin of the epic's rig was not moved by the level
    And the epic's related-tests line was run 0 times
    And the level mailed the Mayor nothing

  Scenario: A branch whose epic is closed is left alone
    Given main of the epic's rig has since added "psalter.ts"
    And the epic "mw-x" of the branch is closed
    When mw epic level is run for "mw-x"
    Then "epic/mw-x" at the origin of the epic's rig was not moved by the level
    And the epic's related-tests line was run 0 times
    And the level mailed the Mayor nothing

  Scenario: A branch whose epic-landing story is claimed is not levelled
    Given main of the epic's rig has since added "psalter.ts"
    And the epic's landing story "mw-x.9" is claimed
    When mw epic level is run for "mw-x"
    Then "epic/mw-x" at the origin of the epic's rig was not moved by the level
    And the epic's related-tests line was run 0 times
    And the level said it left the branch to "mw-x.9"
    And the level mailed the Mayor nothing

  Scenario: A branch whose epic-landing story is queued for its batch is not levelled
    Given main of the epic's rig has since added "psalter.ts"
    And the epic's landing story "mw-x.9" is queued for its batch
    When mw epic level is run for "mw-x"
    Then "epic/mw-x" at the origin of the epic's rig was not moved by the level
    And the level said it left the branch to "mw-x.9"

  Scenario: A branch whose epic-landing story still waits is levelled
    Given main of the epic's rig has since added "psalter.ts"
    And the epic's landing story "mw-x.9" is waiting
    When mw epic level is run for "mw-x"
    Then "epic/mw-x" at the origin of the epic's rig holds "history.ts" and "psalter.ts"

  Scenario: A step that lands while the level's tests run is not lost
    Given main of the epic's rig has since added "psalter.ts"
    And a step that adds "journey.ts" lands on "epic/mw-x" while the level's tests first run
    When mw epic level is run for "mw-x"
    Then "epic/mw-x" at the origin of the epic's rig holds "journey.ts" and "psalter.ts"
    And the epic's related-tests line was run 2 times, last given: history.ts journey.ts
    And the level left no worktree behind

  Scenario: The home's follower levels a branch once a UTC day
    Given main of the epic's rig has since added "psalter.ts"
    When the follower's epic-level job is asked at "2026-12-24T00:10:00Z"
    Then "epic/mw-x" at the origin of the epic's rig holds "history.ts" and "psalter.ts"
    Given main of the epic's rig has since added "maps.ts"
    When the follower's epic-level job is asked at "2026-12-24T09:00:00Z"
    Then the epic's related-tests line was run 1 times
    When the follower's epic-level job is asked at "2026-12-25T00:10:00Z"
    Then "epic/mw-x" at the origin of the epic's rig holds "history.ts" and "maps.ts"
    And the epic's related-tests line was run 2 times, last given: history.ts

  Scenario: The follower of a host that is not the home levels nothing
    Given main of the epic's rig has since added "psalter.ts"
    And the epic's rig is on a host that is not the home
    When the follower's epic-level job is asked at "2026-12-24T00:10:00Z"
    Then "epic/mw-x" at the origin of the epic's rig was not moved by the level

  Scenario: The key turns the job off, and the command stays
    Given main of the epic's rig has since added "psalter.ts"
    And the config says epic_level is off
    When the follower's epic-level job is asked at "2026-12-24T00:10:00Z"
    Then "epic/mw-x" at the origin of the epic's rig was not moved by the level
    When mw epic level is run for "mw-x"
    Then "epic/mw-x" at the origin of the epic's rig holds "history.ts" and "psalter.ts"
