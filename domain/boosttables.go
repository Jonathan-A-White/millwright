package domain

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

// BoostTableNames are the one-table-for-all-rigs tables of the home's
// ~/.config/mw/config.toml that a Boost copies, in the order the vault's
// hosts/boost-config.toml holds them: each rig's tests command, and the command
// it runs on the end-to-end specs a story changed (mw-gq6.453, mw-gq6.456), and
// the command that runs just the tests that failed, by name, on main alone
// (mw-gq6.934, mw-gq6.1223).
var BoostTableNames = []string{"tests", "changed_specs", "named_tests"}

// BoostPartsPrefix begins the name of the tables that split a rig's gate into
// parts, one table to a rig: [test_parts.lampas] (mw-gq6.567, mw-gq6.592). They
// are copied beside BoostTableNames, with the order of their lines kept, since
// `mw check --part N` counts the parts in that order.
const BoostPartsPrefix = "test_parts."

// BoostShadowPartsPrefix begins the name of the tables that split a rig's shadow
// run into parts of its own: [shadow_parts.lampas] (mw-svhwiaj.26). They are
// copied as the [test_parts.<rig>] tables are (mw-svhwiaj.31), since the host
// the home sends a shadow run to reads its own.
const BoostShadowPartsPrefix = "shadow_parts."

// BoostTablesHeader opens the vault's hosts/boost-config.toml.
const BoostTablesHeader = `# The [tests], [changed_specs], [named_tests], [test_parts.<rig>], [shadow_parts.<rig>], [session] tables and the millwright after-landing line a Boost copies (contrib/boost-bootstrap.sh step 9).
# Written by mw config export-boost from the home's ~/.config/mw/config.toml: change a line
# there and run it again, never here. mw doctor's boost-config check says when they differ.
`

// BoostPart is one part of a rig's gate or shadow run: the name and the command
// line of a line of its [test_parts.<rig>] or [shadow_parts.<rig>] table.
type BoostPart struct{ Name, Command string }

// BoostTables is what a Boost copies of a config file: Lines is each of
// BoostTableNames' lines, the command a rig's line holds by table and rig,
// Parts is each rig's [test_parts.<rig>] lines and ShadowParts its
// [shadow_parts.<rig>] lines (nil when the file has no such table), in the order
// the file has them, and SessionDeny is the rules of [session] deny, in order,
// when HasSessionDeny (a file with no such key has none, which is not an empty list; mw-t5shinh.33).
type BoostTables struct {
	Lines          map[string]map[string]string
	Parts          map[string][]BoostPart
	ShadowParts    map[string][]BoostPart
	SessionDeny    []string
	HasSessionDeny bool
	// AfterLandingMillwright is the home's [after_landing] millwright line, whole
	// ("" when it has none): the one rig whose line every Boost runs, and the
	// line after-landing-agrees compares across hosts (mw-gq6.1790). No other
	// rig's line is copied: a deploy names the home's own hosts and keys.
	AfterLandingMillwright string
}

// AfterLandingTable and AfterLandingMillwrightKey name the table and key of
// the line a Boost copies.
const (
	AfterLandingTable         = "after_landing"
	AfterLandingMillwrightKey = "millwright"
)

// boostPartKind is one kind of per-rig part table a Boost copies: what its
// tables' names begin with, and each rig's lines of it.
type boostPartKind struct {
	prefix string
	rigs   map[string][]BoostPart
}

// partKinds is each kind of part table, in the order Text writes them.
func (b BoostTables) partKinds() []boostPartKind {
	return []boostPartKind{{BoostPartsPrefix, b.Parts}, {BoostShadowPartsPrefix, b.ShadowParts}}
}

// BoostTablesOf reads BoostTableNames, the [test_parts.<rig>] and
// [shadow_parts.<rig>] tables and [session] deny out of a config file, and
// nothing else of it. A line whose value is not a string is refused, naming it: what a rig runs is a command line.
func BoostTablesOf(c *ConfigTOML) (BoostTables, error) {
	tables := BoostTables{Lines: map[string]map[string]string{}, Parts: map[string][]BoostPart{}}
	for _, name := range BoostTableNames {
		lines := map[string]string{}
		for rig, literal := range c.Table(name) {
			command, ok := TOMLString(literal)
			if !ok {
				return BoostTables{}, fmt.Errorf("[%s] %s = %s is not a string", name, rig, literal)
			}
			lines[rig] = command
		}
		tables.Lines[name] = lines
	}
	shadow := map[string][]BoostPart{}
	for _, kind := range []boostPartKind{{BoostPartsPrefix, tables.Parts}, {BoostShadowPartsPrefix, shadow}} {
		for _, name := range c.TableNames() {
			rig, ok := strings.CutPrefix(name, kind.prefix)
			if !ok || rig == "" {
				continue
			}
			for _, entry := range c.TableEntries(name) {
				command, ok := TOMLString(entry.Value)
				if !ok {
					return BoostTables{}, fmt.Errorf("[%s] %s = %s is not a string", name, entry.Key, entry.Value)
				}
				kind.rigs[rig] = append(kind.rigs[rig], BoostPart{Name: entry.Key, Command: command})
			}
		}
	}
	if len(shadow) > 0 {
		tables.ShadowParts = shadow
	}
	if literal, ok := c.Lookup(SessionTable, SessionDenyKey); ok {
		rules, err := SessionDenyRules(literal)
		if err != nil {
			return BoostTables{}, err
		}
		tables.SessionDeny, tables.HasSessionDeny = rules, true
	}
	if literal, ok := c.Lookup(AfterLandingTable, AfterLandingMillwrightKey); ok {
		command, ok := TOMLString(literal)
		if !ok {
			return BoostTables{}, fmt.Errorf("[%s] %s = %s is not a string", AfterLandingTable, AfterLandingMillwrightKey, literal)
		}
		tables.AfterLandingMillwright = command
	}
	return tables, nil
}

// Text is the tables as the vault's hosts/boost-config.toml holds them: the
// header, then each table, one `rig = "command"` line per rig in rig order,
// each command a one-line basic string, which is what the bootstrap's
// table_line copies whole into a Boost's config.toml; then each rig's
// [test_parts.<rig>] table in rig order, its lines in the order they were read,
// which the bootstrap's parts_table copies whole; then each rig's
// [shadow_parts.<rig>] table the same way; then [session] with its deny
// rules on one line, when the home has them, which the bootstrap's session_table
// copies whole; then [after_landing] with the home's millwright line, when it has one,
// which the bootstrap's after_landing_line copies.
func (b BoostTables) Text() string {
	var text strings.Builder
	text.WriteString(BoostTablesHeader)
	for _, name := range BoostTableNames {
		fmt.Fprintf(&text, "\n[%s]\n", name)
		for _, rig := range sortedKeys(b.Lines[name]) {
			fmt.Fprintf(&text, "%s = %s\n", boostKey(rig), tomlBasicString(b.Lines[name][rig]))
		}
	}
	for _, kind := range b.partKinds() {
		for _, rig := range sortedKeys(kind.rigs) {
			if len(kind.rigs[rig]) == 0 {
				continue
			}
			fmt.Fprintf(&text, "\n[%s%s]\n", kind.prefix, boostKey(rig))
			for _, part := range kind.rigs[rig] {
				fmt.Fprintf(&text, "%s = %s\n", tomlBasicString(part.Name), tomlBasicString(part.Command))
			}
		}
	}
	if b.HasSessionDeny {
		fmt.Fprintf(&text, "\n[%s]\n%s = %s\n", SessionTable, SessionDenyKey, SessionDenyLiteral(b.SessionDeny))
	}
	if b.AfterLandingMillwright != "" {
		fmt.Fprintf(&text, "\n[%s]\n%s = %s\n", AfterLandingTable, AfterLandingMillwrightKey, tomlBasicString(b.AfterLandingMillwright))
	}
	return text.String()
}

// boostKey is a rig as a TOML key: bare when it can be, else quoted.
func boostKey(rig string) string {
	if tomlBareKey.MatchString(rig) {
		return rig
	}
	return tomlBasicString(rig)
}

// BoostTablesDrift is every line of home's tables that vault does not hold
// alike, as "[table] rig: missing" (home has it, vault does not), "differs"
// or "not on the home" (vault has it, home does not), in table and then rig
// order, then the same for each rig's whole [test_parts.<rig>] table (its parts
// and their order) and then each whole [shadow_parts.<rig>] table, then
// "[session] deny: missing", "differs" or "not on the
// home" for the deny rules (their order counts); none when the two are level.
func BoostTablesDrift(home, vault BoostTables) []string {
	var drift []string
	for _, name := range BoostTableNames {
		rigs := map[string]bool{}
		for rig := range home.Lines[name] {
			rigs[rig] = true
		}
		for rig := range vault.Lines[name] {
			rigs[rig] = true
		}
		for _, rig := range sortedKeys(rigs) {
			want, onHome := home.Lines[name][rig]
			got, inVault := vault.Lines[name][rig]
			switch {
			case !inVault:
				drift = append(drift, fmt.Sprintf("[%s] %s: missing", name, rig))
			case !onHome:
				drift = append(drift, fmt.Sprintf("[%s] %s: not on the home", name, rig))
			case got != want:
				drift = append(drift, fmt.Sprintf("[%s] %s: differs", name, rig))
			}
		}
	}
	vaultKinds := vault.partKinds()
	for i, kind := range home.partKinds() {
		inVaultRigs := vaultKinds[i].rigs
		rigs := map[string]bool{}
		for rig := range kind.rigs {
			rigs[rig] = true
		}
		for rig := range inVaultRigs {
			rigs[rig] = true
		}
		for _, rig := range sortedKeys(rigs) {
			want, onHome := kind.rigs[rig]
			got, inVault := inVaultRigs[rig]
			table := kind.prefix + rig
			switch {
			case !inVault:
				drift = append(drift, fmt.Sprintf("[%s]: missing", table))
			case !onHome:
				drift = append(drift, fmt.Sprintf("[%s]: not on the home", table))
			case !slices.Equal(got, want):
				drift = append(drift, fmt.Sprintf("[%s]: differs", table))
			}
		}
	}
	session := fmt.Sprintf("[%s] %s", SessionTable, SessionDenyKey)
	switch {
	case home.HasSessionDeny && !vault.HasSessionDeny:
		drift = append(drift, session+": missing")
	case !home.HasSessionDeny && vault.HasSessionDeny:
		drift = append(drift, session+": not on the home")
	case home.HasSessionDeny && !slices.Equal(home.SessionDeny, vault.SessionDeny):
		drift = append(drift, session+": differs")
	}
	afterLanding := fmt.Sprintf("[%s] %s", AfterLandingTable, AfterLandingMillwrightKey)
	switch {
	case home.AfterLandingMillwright != "" && vault.AfterLandingMillwright == "":
		drift = append(drift, afterLanding+": missing")
	case home.AfterLandingMillwright == "" && vault.AfterLandingMillwright != "":
		drift = append(drift, afterLanding+": not on the home")
	case home.AfterLandingMillwright != vault.AfterLandingMillwright:
		drift = append(drift, afterLanding+": differs")
	}
	return drift
}

// BoostHeld is one line (or one whole [test_parts.<rig>] or [shadow_parts.<rig>]
// table) that a Boost holds differently from the vault's hosts/boost-config.toml:
// Key is "tests.rig", "test_parts.rig" or "shadow_parts.rig", and Here and Vault
// are what each holds (a part table as its `"name" = "command"` lines, joined by "; ").
type BoostHeld struct{ Key, Here, Vault string }

// BoostTablesHeldDifferently is every line that both a Boost's tables and the
// vault's hold with different values, in table and then rig order, then each
// rig's [test_parts.<rig>] table when both hold it and its parts or their order
// differ (mw-gq6.704), then each [shadow_parts.<rig>] table likewise, then
// "session.deny" when both hold the key and the rules
// or their order differ (mw-t5shinh.61), then "after_landing.millwright" when both
// hold it and the lines differ (mw-gq6.1791). A line only one of them holds is left
// out: sync appends what a Boost lacks (mw-gq6.593), and a Boost may hold a line
// the vault does not.
func BoostTablesHeldDifferently(here, vault BoostTables) []BoostHeld {
	var held []BoostHeld
	for _, name := range BoostTableNames {
		for _, rig := range sortedKeys(here.Lines[name]) {
			got := here.Lines[name][rig]
			if want, ok := vault.Lines[name][rig]; ok && got != want {
				held = append(held, BoostHeld{Key: name + "." + rig, Here: got, Vault: want})
			}
		}
	}
	vaultKinds := vault.partKinds()
	for i, kind := range here.partKinds() {
		for _, rig := range sortedKeys(kind.rigs) {
			got := kind.rigs[rig]
			if want, ok := vaultKinds[i].rigs[rig]; ok && !slices.Equal(got, want) {
				held = append(held, BoostHeld{Key: kind.prefix + rig, Here: partsText(got), Vault: partsText(want)})
			}
		}
	}
	if here.HasSessionDeny && vault.HasSessionDeny && !slices.Equal(here.SessionDeny, vault.SessionDeny) {
		held = append(held, BoostHeld{
			Key:   SessionTable + "." + SessionDenyKey,
			Here:  SessionDenyLiteral(here.SessionDeny),
			Vault: SessionDenyLiteral(vault.SessionDeny),
		})
	}
	if here.AfterLandingMillwright != "" && vault.AfterLandingMillwright != "" && here.AfterLandingMillwright != vault.AfterLandingMillwright {
		held = append(held, BoostHeld{
			Key:  AfterLandingTable + "." + AfterLandingMillwrightKey,
			Here: here.AfterLandingMillwright, Vault: vault.AfterLandingMillwright,
		})
	}
	return held
}

func partsText(parts []BoostPart) string {
	lines := make([]string, len(parts))
	for i, part := range parts {
		lines[i] = tomlBasicString(part.Name) + " = " + tomlBasicString(part.Command)
	}
	return strings.Join(lines, "; ")
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// LevelBoostConfig brings a Boost's config file level with the vault's tables
// (mw-gq6.593): for each rig the config's [rigs] names, a [tests] or
// [changed_specs] or [named_tests] line it lacks is appended to its table (the table too, when
// it lacks that), and a [test_parts.<rig>] or [shadow_parts.<rig>] table it
// lacks altogether is appended whole, with its parts in order, and so is the
// vault's [session] deny when the config holds none (mw-t5shinh.62; a cloud box also has it set by the cloud
// check, which finds it level). A line or table the config has is never edited
// or removed: one that differs from the vault's is only named, as
// "[tests] rig: differs", "[test_parts.rig]: differs" (or shadow_parts) or
// "[session] deny: differs". The vault's millwright [after_landing] line is appended too when the
// config holds none (mw-gq6.1791), and named "[after_landing] millwright:
// differs" when it holds another. out is the config's text with the additions,
// every other byte as it was; appended names each addition, as "[tests] rig",
// "[named_tests] rig", "[test_parts.rig]", "[shadow_parts.rig]", "[session]
// deny" or "[after_landing] millwright".
func LevelBoostConfig(config string, vault BoostTables) (out string, appended, differing []string, err error) {
	file, err := ParseConfigTOML(config)
	if err != nil {
		return config, nil, nil, err
	}
	have, err := BoostTablesOf(file)
	if err != nil {
		return config, nil, nil, err
	}
	var rigs []string
	for rig := range file.Table("rigs") {
		rigs = append(rigs, rig)
	}
	sort.Strings(rigs)

	out = config
	for _, name := range BoostTableNames {
		for _, rig := range rigs {
			want, inVault := vault.Lines[name][rig]
			if !inVault {
				continue
			}
			got, has := have.Lines[name][rig]
			switch {
			case has && got != want:
				differing = append(differing, fmt.Sprintf("[%s] %s: differs", name, rig))
			case !has:
				// Re-read each time: the table may be the one just added.
				current, perr := ParseConfigTOML(out)
				if perr != nil {
					return config, nil, nil, perr
				}
				out = current.Set(name, boostKey(rig), tomlBasicString(want))
				appended = append(appended, fmt.Sprintf("[%s] %s", name, rig))
			}
		}
	}
	haveKinds := have.partKinds()
	for i, kind := range vault.partKinds() {
		for _, rig := range rigs {
			want := kind.rigs[rig]
			if len(want) == 0 {
				continue
			}
			if got, has := haveKinds[i].rigs[rig]; has {
				if !slices.Equal(got, want) {
					differing = append(differing, fmt.Sprintf("[%s%s]: differs", kind.prefix, rig))
				}
				continue
			}
			if out != "" && !strings.HasSuffix(out, "\n") {
				out += "\n"
			}
			if strings.TrimSpace(out) != "" && !strings.HasSuffix(out, "\n\n") {
				out += "\n"
			}
			out += "[" + kind.prefix + boostKey(rig) + "]\n"
			for _, part := range want {
				out += tomlBasicString(part.Name) + " = " + tomlBasicString(part.Command) + "\n"
			}
			appended = append(appended, fmt.Sprintf("[%s%s]", kind.prefix, rig))
		}
	}
	if vault.HasSessionDeny && len(vault.SessionDeny) > 0 {
		session := fmt.Sprintf("[%s] %s", SessionTable, SessionDenyKey)
		switch {
		case !have.HasSessionDeny:
			current, perr := ParseConfigTOML(out)
			if perr != nil {
				return config, nil, nil, perr
			}
			out = current.Set(SessionTable, SessionDenyKey, SessionDenyLiteral(vault.SessionDeny))
			appended = append(appended, session)
		case !slices.Equal(have.SessionDeny, vault.SessionDeny):
			differing = append(differing, session+": differs")
		}
	}
	if vault.AfterLandingMillwright != "" {
		afterLanding := fmt.Sprintf("[%s] %s", AfterLandingTable, AfterLandingMillwrightKey)
		switch {
		case have.AfterLandingMillwright == "":
			current, perr := ParseConfigTOML(out)
			if perr != nil {
				return config, nil, nil, perr
			}
			out = current.Set(AfterLandingTable, AfterLandingMillwrightKey, tomlBasicString(vault.AfterLandingMillwright))
			appended = append(appended, afterLanding)
		case have.AfterLandingMillwright != vault.AfterLandingMillwright:
			differing = append(differing, afterLanding+": differs")
		}
	}
	return out, appended, differing, nil
}
