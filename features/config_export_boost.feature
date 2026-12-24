Feature: mw config export-boost writes the vault's hosts/boost-config.toml from the home's config
  contrib/boost-bootstrap.sh gives a new Boost the [tests], [changed_specs], [named_tests], [related_tests]
  and [always_run] lines and the [test_parts.<rig>] tables (a rig's gate in parts, mw-gq6.592), [shadow_parts.<rig>]
  tables (a shadow run's own parts, mw-svhwiaj.31) and [data_parts.<rig>] tables (mw-svhwiaj.39) of the rigs it clones from the
  vault's hosts/boost-config.toml (mw-gq6.453). That file was
  kept in step with the home's ~/.config/mw/config.toml by hand, and a line added on the
  home and not in the file made the next Boost gate that rig with make test. `mw config
  export-boost`, run on the home, rewrites the file from the home's tables and its
  millwright [after_landing] line (mw-gq6.1790), and nothing else of the config, and commits that one file in the vault.

  Background:
    Given the home's config file for the export holding:
      """
      vault = "/home/jwhite/millwright-vault"
      cap = 5

      [rigs]
      argus = "/home/jwhite/argus"

      [tests]
      millwright = "make test && scripts/check-codemap.sh"
      argus = "npm ci --no-audit --no-fund && npm run lint && npm run build"

      [changed_specs]
      lampas = "npm run build && TZ=UTC npx playwright test --project=shots {specs}"

      [named_tests]
      argus = "npm test -- --grep \"{tests}\""
      millwright = "go test -run \"^({tests})$\" ./..."

      [test_parts.lampas]
      "install" = "npm ci --no-audit --no-fund"
      "vitest 2/2" = "TZ=UTC npx vitest run --shard 2/2"
      "vitest 1/2" = "TZ=UTC npx vitest run --shard 1/2"

      [after_landing]
      millwright = "make build"

      [heavy_net]
      postern = true

      [session]
      deny = ["Bash(mw config set *)", "Bash(scp *)", "Read(~/.ssh/**)"]
      """

  Scenario: on the home it writes only [tests], [changed_specs], [named_tests], [test_parts.<rig>], [session] and the millwright [after_landing] line, and commits that file alone
    Given the export runs on the home
    When mw config export-boost runs
    Then mw config export-boost succeeded
    And the vault's hosts/boost-config.toml holds, after its header:
      """
      [tests]
      argus = "npm ci --no-audit --no-fund && npm run lint && npm run build"
      millwright = "make test && scripts/check-codemap.sh"

      [changed_specs]
      lampas = "npm run build && TZ=UTC npx playwright test --project=shots {specs}"

      [named_tests]
      argus = "npm test -- --grep \"{tests}\""
      millwright = "go test -run \"^({tests})$\" ./..."

      [related_tests]

      [test_parts.lampas]
      "install" = "npm ci --no-audit --no-fund"
      "vitest 2/2" = "TZ=UTC npx vitest run --shard 2/2"
      "vitest 1/2" = "TZ=UTC npx vitest run --shard 1/2"

      [session]
      deny = ["Bash(mw config set *)", "Bash(scp *)", "Read(~/.ssh/**)"]

      [after_landing]
      millwright = "make build"
      """
    And the export committed "hosts/boost-config.toml" and nothing else
    And mw config export-boost printed "[tests] argus: missing"
    And mw config export-boost printed "[named_tests] argus: missing"
    And mw config export-boost printed "[named_tests] millwright: missing"
    And mw config export-boost printed "[test_parts.lampas]: missing"
    And mw config export-boost printed "[session] deny: missing"
    And mw config export-boost printed "[after_landing] millwright: missing"

  Scenario: the tables a story's and a batch's short gate reads go with the rest, and [builder_gate], a switch set host by host, does not (mw-svhwiaj.39)
    Given the export runs on the home
    And the home's config file for the export holding:
      """
      [rigs]
      lampas = "/home/jwhite/lampas"

      [tests]
      lampas = "npm test"

      [related_tests]
      lampas = "npm run test:reached -- {files}"

      [always_run]
      lampas = [
        "tests/unit/open-tutor-only.test.ts",
        "tests/unit/guard.test.ts",
      ]

      [data_parts.lampas]
      paths = ["data/lxx/**", "docs/lxx-*.md"]
      command = "npm ci && npx vitest run tests/unit/lxx.test.ts"

      [builder_gate]
      lampas = "related"
      """
    When mw config export-boost runs
    Then mw config export-boost succeeded
    And the vault's hosts/boost-config.toml holds, after its header:
      """
      [tests]
      lampas = "npm test"

      [changed_specs]

      [named_tests]

      [related_tests]
      lampas = "npm run test:reached -- {files}"

      [always_run]
      lampas = ["tests/unit/open-tutor-only.test.ts", "tests/unit/guard.test.ts"]

      [data_parts.lampas]
      paths = ["data/lxx/**", "docs/lxx-*.md"]
      command = "npm ci && npx vitest run tests/unit/lxx.test.ts"
      """
    And mw config export-boost printed "[related_tests] lampas: missing"
    And mw config export-boost printed "[always_run] lampas: missing"
    And mw config export-boost printed "[data_parts.lampas]: missing"

  Scenario: it names each line it brings level: missing, different and gone from the home
    Given the export runs on the home
    And the vault's hosts/boost-config.toml for the export holding:
      """
      [tests]
      argus = "npm test"
      millwright = "make test && scripts/check-codemap.sh"
      legend = "npm test"
      """
    When mw config export-boost runs
    Then mw config export-boost succeeded
    And mw config export-boost printed "[tests] argus: differs"
    And mw config export-boost printed "[tests] legend: not on the home"
    And mw config export-boost printed "[changed_specs] lampas: missing"
    And mw config export-boost printed "[test_parts.lampas]: missing"
    And mw config export-boost did not print "[tests] millwright"

  Scenario: a rig's parts in a different order are a difference, and a table gone from the home is named
    Given the export runs on the home
    And the vault's hosts/boost-config.toml for the export holding:
      """
      [test_parts.lampas]
      "vitest 1/2" = "TZ=UTC npx vitest run --shard 1/2"
      "vitest 2/2" = "TZ=UTC npx vitest run --shard 2/2"
      "install" = "npm ci --no-audit --no-fund"

      [test_parts.postern]
      "shots" = "npm run gate:shots"
      """
    When mw config export-boost runs
    Then mw config export-boost succeeded
    And mw config export-boost printed "[test_parts.lampas]: differs"
    And mw config export-boost printed "[test_parts.postern]: not on the home"

  Scenario: a session deny list that differs or is gone from the home is named
    Given the export runs on the home
    And the vault's hosts/boost-config.toml for the export holding:
      """
      [session]
      deny = ["Bash(scp *)"]
      """
    When mw config export-boost runs
    Then mw config export-boost succeeded
    And mw config export-boost printed "[session] deny: differs"
    And the vault's hosts/boost-config.toml holds, after its header:
      """
      [tests]
      argus = "npm ci --no-audit --no-fund && npm run lint && npm run build"
      millwright = "make test && scripts/check-codemap.sh"

      [changed_specs]
      lampas = "npm run build && TZ=UTC npx playwright test --project=shots {specs}"

      [named_tests]
      argus = "npm test -- --grep \"{tests}\""
      millwright = "go test -run \"^({tests})$\" ./..."

      [related_tests]

      [test_parts.lampas]
      "install" = "npm ci --no-audit --no-fund"
      "vitest 2/2" = "TZ=UTC npx vitest run --shard 2/2"
      "vitest 1/2" = "TZ=UTC npx vitest run --shard 1/2"

      [session]
      deny = ["Bash(mw config set *)", "Bash(scp *)", "Read(~/.ssh/**)"]

      [after_landing]
      millwright = "make build"
      """

  Scenario: a session deny list the home no longer has is named and left out of the file
    Given the export runs on the home
    And the home's config file for the export holding:
      """
      [rigs]
      argus = "/home/jwhite/argus"

      [tests]
      argus = "npm test"
      """
    And the vault's hosts/boost-config.toml for the export holding:
      """
      [session]
      deny = ["Bash(scp *)"]
      """
    When mw config export-boost runs
    Then mw config export-boost succeeded
    And mw config export-boost printed "[session] deny: not on the home"
    And the vault's hosts/boost-config.toml holds, after its header:
      """
      [tests]
      argus = "npm test"

      [changed_specs]

      [named_tests]

      [related_tests]
      """

  Scenario: a second export finds the file level, writes nothing and commits nothing
    Given the export runs on the home
    And mw config export-boost has run once
    When mw config export-boost runs
    Then mw config export-boost succeeded
    And mw config export-boost printed "already level"
    And the export committed nothing more

  Scenario: --dry-run says what it would write and writes nothing
    Given the export runs on the home
    When mw config export-boost runs dry
    Then mw config export-boost succeeded
    And mw config export-boost printed "dry run: nothing is written"
    And mw config export-boost printed "[tests] argus: missing"
    And the vault has no hosts/boost-config.toml
    And the export committed nothing

  Scenario: on a host that is not the home it is refused and writes nothing: a Boost's tables are a copy
    Given the export runs on a host that is not the home
    When mw config export-boost runs
    Then mw config export-boost was refused, saying "not the home"
    And the vault has no hosts/boost-config.toml
    And the export committed nothing

  Scenario: on a home with no config file it is refused, and the vault's file is left as it was
    Given the export runs on the home
    And the vault's hosts/boost-config.toml for the export holding:
      """
      [tests]
      argus = "npm test"
      """
    And the home has no config file for the export
    When mw config export-boost runs
    Then mw config export-boost was refused, saying "nothing was exported"
    And the export committed nothing
