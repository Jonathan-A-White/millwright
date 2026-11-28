Feature: Setting and showing a story's path
  Every story filed under an epic that does not give it a path needs its seven
  path keys set by hand. `mw path set <id> --from <sibling> [key=value ...]`
  sets them in one command: it copies the sibling's path, applies any named
  keys over it, and writes the lot as one write, so the tracker's single-writer
  rule holds by construction. `mw path show <id>` prints the seven keys.
  A path is only adjusted before a story starts.

  Background:
    Given the path-set story "A" is open with the metadata:
      | rig       | millwright   |
      | branch    | main         |
      | harness   | claude       |
      | model     | sonnet       |
      | effort    | high         |
      | formula   | tdd-feature  |
      | host      | laptop       |
      | host_why  | the cache is on the Laptop |
      | attempts  | 2            |
      | molecule  | mw-mol-xyz   |
      | claimed_at | 2026-10-11T10:00:00Z |
    And the path-set story "B" is open with no metadata

  Scenario: Copying a sibling's path gives exactly its seven path keys, in one write
    When the path of "B" is set from "A"
    Then setting the path succeeds
    And the story "B" has exactly the metadata:
      | rig       | millwright   |
      | branch    | main         |
      | harness   | claude       |
      | model     | sonnet       |
      | effort    | high         |
      | formula   | tdd-feature  |
      | host      | laptop       |
      | host_why  | the cache is on the Laptop |
    And the path-set took exactly 1 write
    And the path-set printed the line: rig=millwright
    And the path-set printed the line: host=laptop

  Scenario: Keys named after --from override the sibling's
    When the path of "B" is set from "A" with model=opus effort=max
    Then setting the path succeeds
    And the story "B" has the path key "model" as "opus"
    And the story "B" has the path key "effort" as "max"
    And the story "B" has the path key "rig" as "millwright"
    And the story "B" has the path key "host" as "laptop"

  Scenario: Named keys alone set only those keys
    When the path of "B" is set with rig=lampas
    Then setting the path succeeds
    And the story "B" has exactly the metadata:
      | rig | lampas |

  Scenario: An unknown key is refused with the list of the seven
    When the path of "B" is set with colour=red
    Then setting the path is refused, saying: rig, branch, harness, model, effort, formula, host
    And nothing was written

  Scenario: A story already started is refused and nothing is written
    Given the path-set story "C" is in progress
    When the path of "C" is set from "A"
    Then setting the path is refused, saying: in_progress
    And nothing was written

  Scenario: A closed story is refused and nothing is written
    Given the path-set story "D" is closed
    When the path of "D" is set from "A"
    Then setting the path is refused, saying: closed
    And nothing was written

  Scenario: A sibling with no rig is refused
    When the path of "B" is set from "B"
    Then setting the path is refused, saying: has no rig
    And nothing was written

  Scenario: A sibling the tracker does not have is refused
    When the path of "B" is set from "nope"
    Then setting the path is refused, saying: reading the story nope
    And nothing was written

  Scenario: Setting a path with nothing to set is refused
    When the path of "B" is set with no keys
    Then setting the path is refused, saying: --from
    And nothing was written

  Scenario: Showing a path prints the seven keys, unset for a missing one
    Given the path-set story "E" is open with the metadata:
      | rig | lampas |
    When the path of "E" is shown
    Then the path shown has the line: rig=lampas
    And the path shown has the line: branch=(unset)
    And the path shown has the line: host=(unset)

  # files (mw-gq6.349): the eighth key, the repo paths or globs a story expects
  # to change. It is the story's own, so --from never copies it.

  Scenario: The files key is set by name and shown
    When the path of "B" is set with rig=lampas files=src/Reader.tsx,src/data/Rows.ts
    Then setting the path succeeds
    And the story "B" has the path key "files" as "src/Reader.tsx,src/data/Rows.ts"
    When the path of "B" is shown
    Then the path shown has the line: files=src/Reader.tsx,src/data/Rows.ts

  Scenario: Copying a sibling's path never copies its files
    Given the path-set story "F" is open with the metadata:
      | rig      | lampas         |
      | host     | laptop         |
      | host_why | the cache is on the Laptop |
      | files    | src/Reader.tsx |
    When the path of "B" is set from "F"
    Then setting the path succeeds
    And the story "B" has exactly the metadata:
      | rig      | lampas |
      | host     | laptop |
      | host_why | the cache is on the Laptop |

  # host_why (mw-gq6.1714): a host pin is copied only with its host_why; a pin
  # with none is written as host=auto, and the output says so.

  Scenario: Copying a host pin copies its host_why with it
    When the path of "B" is set from "A"
    Then setting the path succeeds
    And the story "B" has the path key "host" as "laptop"
    And the story "B" has the path key "host_why" as "the cache is on the Laptop"
    And the path-set printed nothing mentioning: was not copied

  Scenario: Copying a host pin that has no host_why writes host=auto and says so
    Given the path-set story "N" is open with the metadata:
      | rig  | lampas |
      | host | laptop |
    When the path of "B" is set from "N"
    Then setting the path succeeds
    And the story "B" has exactly the metadata:
      | rig  | lampas |
      | host | auto   |
    And the path-set printed a line mentioning: host=laptop was not copied from N: it has no host_why

  # bump (mw-gq6.527): the story's own, like files; the only value is minor.

  Scenario: The bump key is set to minor, shown, and never copied from a sibling
    When the path of "B" is set with rig=lampas bump=minor
    Then setting the path succeeds
    And the story "B" has the path key "bump" as "minor"
    When the path of "B" is shown
    Then the path shown has the line: bump=minor

  Scenario: Copying a sibling's path never copies its bump
    Given the path-set story "G" is open with the metadata:
      | rig  | lampas |
      | bump | minor  |
    When the path of "B" is set from "G"
    Then setting the path succeeds
    And the story "B" has exactly the metadata:
      | rig | lampas |

  Scenario: A bump other than minor is refused and nothing is written
    When the path of "B" is set with bump=major
    Then setting the path is refused, saying: not a bump
    And nothing was written

  Scenario: A path with no files shows the key unset
    When the path of "A" is shown
    Then the path shown has the line: files=(unset)

  # mw-gq6.371: the echo is the path as `mw path show` reads it after the write,
  # not only the keys this command set.

  Scenario: The echo after a files write shows the keys the story already had
    Given the path-set story "G" is open with the metadata:
      | rig  | millwright |
      | host | auto       |
    When the path of "G" is set with files=a.go
    Then setting the path succeeds
    And the path-set printed the line: host=auto
    And the path-set printed the line: files=a.go
    And the path-set printed the line: rig=millwright
    And the path-set echoed what showing the path of "G" prints

  # mw-gq6.442: a files key naming a whole directory held a lampas story behind
  # every running story under src/ for three days. It is refused where it is
  # written, with how to name files instead.

  Scenario: A files key naming a bare directory is refused, saying how to name files
    When the path of "B" is set with rig=lampas files=src/Talk.tsx,src/,features/ask-composer.feature
    Then setting the path is refused, saying: name the files the story will change
    And nothing was written

  # mw-gq6.633: tests/e2e/*.ts, a glob over more than twenty files, held a P1
  # for twenty-five hours as a whole directory would. A glob is counted too;
  # where the rig is not here to count it, one ending in a wildcard is refused.

  Scenario: A files key naming a glob ending in a wildcard is refused where the rig is not here
    When the path of "B" is set with rig=lampas files=src/Talk.tsx,tests/e2e/*.ts
    Then setting the path is refused, saying: name the files instead
    And nothing was written

  # mw-gq6.702: a story pinned to a home host on a rig that installs
  # dependencies never dispatches while that host's network is metered. The
  # filing sets the trap (the epic's default host, or --from a sibling's), so
  # the set warns on stderr, names host=auto as the cure, and still sets what
  # was asked.

  Scenario: Copying a pinned host onto a rig that installs dependencies warns and still sets it
    Given the path-set config names the rig "millwright" as installing dependencies
    When the path of "B" is set from "A"
    Then setting the path succeeds
    And the story "B" has the path key "host" as "laptop"
    And the path-set warned, saying: host=auto

  Scenario: Naming a home host on a rig that installs dependencies warns
    Given the path-set config names the rig "millwright" as installing dependencies
    When the path of "B" is set with rig=millwright host=desktop
    Then setting the path succeeds
    And the story "B" has the path key "host" as "desktop"
    And the path-set warned, saying: host=desktop

  Scenario: host=auto on a rig that installs dependencies draws no warning
    Given the path-set config names the rig "millwright" as installing dependencies
    When the path of "B" is set from "A" with host=auto
    Then setting the path succeeds
    And the path-set did not warn

  Scenario: A pinned host on a rig that does not install dependencies draws no warning
    Given the path-set config names the rig "lampas" as installing dependencies
    When the path of "B" is set from "A"
    Then setting the path succeeds
    And the path-set did not warn

  # A story filed by hand is filed held, its dependencies added, its path set,
  # and then un-held by a separate command. On a rig whose file says
  # release_on_path = true, mw path set --after does the last step too, so a
  # story is never left held by being forgotten.

  Scenario: On a rig that releases on path set, --after adds the dependency and releases the held story
    Given the path-set rig "millwright" releases on path set
    And the path-set story "S" is filed held
    When the path of "S" is set from "A" after "B"
    Then setting the path succeeds
    And the path-set story "S" is open
    And the path-set story "S" waits on "B"
    And the path-set story "S" has a comment opening "released on path set"
    And the path-set added the blockers before it wrote the path and released the story
    And the story "S" has the path key "rig" as "millwright"

  Scenario: --after none releases a held story that waits on nothing
    Given the path-set rig "millwright" releases on path set
    And the path-set story "S" is filed held
    When the path of "S" is set from "A" after "none"
    Then setting the path succeeds
    And the path-set story "S" is open
    And the path-set story "S" has a comment opening "released on path set"

  Scenario: --hold keeps the story held and writes the reason
    Given the path-set rig "millwright" releases on path set
    And the path-set story "S" is filed held
    When the path of "S" is set from "A" after "B" holding "waits for the demo"
    Then setting the path succeeds
    And the path-set story "S" is held
    And the path-set story "S" waits on "B"
    And the path-set story "S" has a comment opening "HELD: waits for the demo"
    And the path-set story "S" has no comment opening "released on path set"

  Scenario Outline: A hold the story already carries is never released over
    Given the path-set rig "millwright" releases on path set
    And the path-set story "S" is filed held
    And the path-set story "S" carries the label "<label>"
    When the path of "S" is set from "A" after "B"
    Then setting the path succeeds
    And the path-set story "S" is held
    And the path-set printed exactly 1 line starting: held: S:
    And the path-set printed the line containing: <label>

    Examples:
      | label    |
      | grilling |
      | hitl     |
      | demo     |
      | icebox   |

  Scenario: A story with a HELD: comment stays held
    Given the path-set rig "millwright" releases on path set
    And the path-set story "S" is filed held
    And the path-set story "S" has the comment "HELD: waits for the colour"
    When the path of "S" is set from "A" after "B"
    Then setting the path succeeds
    And the path-set story "S" is held
    And the path-set printed exactly 1 line starting: held: S:
    And the path-set printed the line containing: waits for the colour

  Scenario: A story held on the Governor's word stays held
    Given the path-set rig "millwright" releases on path set
    And the path-set story "S" is filed held
    And the path-set story "S" has the comment "HELD: waits for the Governor's word on the colour"
    When the path of "S" is set from "A" after "B"
    Then setting the path succeeds
    And the path-set story "S" is held
    And the path-set printed exactly 1 line starting: held: S:
    And the path-set printed the line containing: Governor's word

  Scenario: A story with no files key on a rig that expects one stays held
    Given the path-set rig "millwright" releases on path set and expects a files key
    And the path-set story "S" is filed held
    When the path of "S" is set from "A" after "B"
    Then setting the path succeeds
    And the path-set story "S" is held
    And the path-set printed exactly 1 line starting: held: S:
    And the path-set printed the line containing: no files key

  Scenario: A story with a files key on a rig that expects one is released
    Given the path-set rig "millwright" releases on path set and expects a files key
    And the path-set story "S" is filed held
    When the path of "S" is set from "A" after "B" with files=src/a.go
    Then setting the path succeeds
    And the path-set story "S" is open

  Scenario: A bug with no Sweep: line stays held
    Given the path-set rig "millwright" releases on path set
    And the path-set story "S" is filed held as a bug after the sweep rule
    When the path of "S" is set from "A" after "B"
    Then setting the path succeeds
    And the path-set story "S" is held
    And the path-set printed exactly 1 line starting: held: S:
    And the path-set printed the line containing: Sweep

  Scenario: With no --after nothing is released
    Given the path-set rig "millwright" releases on path set
    And the path-set story "S" is filed held
    When the path of "S" is set from "A"
    Then setting the path succeeds
    And the path-set story "S" is held
    And the path-set story "S" has no comment opening "released on path set"

  Scenario: On a rig without the key --after only adds the dependency
    Given the path-set story "S" is filed held
    When the path of "S" is set from "A" after "B"
    Then setting the path succeeds
    And the path-set story "S" is held
    And the path-set story "S" waits on "B"
    And the path-set story "S" has no comment opening "released on path set"

  Scenario: An --after story the tracker does not have is refused and nothing is written
    Given the path-set rig "millwright" releases on path set
    And the path-set story "S" is filed held
    When the path of "S" is set from "A" after "nope"
    Then setting the path is refused, saying: nope
    And nothing was written

  # mw-gq6.1775: vitest's include matches test files, never a .feature file, so
  # `vitest run` on one runs 0 tests. The set warns, naming the steps file, and
  # still writes the keys.

  Scenario: A criterion that runs vitest on a .feature file warns, naming the steps file
    Given the path-set story "B" has the acceptance "1. it builds. 2. `npx vitest run features/reader.feature` passes"
    When the path of "B" is set from "A"
    Then setting the path succeeds
    And the story "B" has the path key "host" as "laptop"
    And the path-set warned, saying: features/steps/reader.steps.tsx
    And the path-set warned, saying: criterion 2

  Scenario: A criterion that runs vitest on a steps file or a test file draws no warning
    Given the path-set story "B" has the acceptance "1. `npx vitest run features/steps/reader.steps.tsx` passes. 2. `npx vitest run tests/unit/x.test.ts` passes"
    When the path of "B" is set from "A"
    Then setting the path succeeds
    And the path-set did not warn
