package doctor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/domain"
)

var (
	_ application.DoctorCheck           = (*BoostConfig)(nil)
	_ application.DoctorCureEndsEpisode = (*BoostConfig)(nil)
)

// BoostConfigName is what the check is called: in the log, and on the command
// line as `mw doctor boost-config`.
const BoostConfigName = "boost-config"

// The boost-config check's damper: the cure is one command that a second try
// does not make likelier to work (a vault that will not commit), so one failed
// cure attempt is all an episode ever spends, as with rig-tests. A cure that
// worked ends the episode (CureEndedEpisode), so the next change to the config
// is cured in its turn.
const (
	BoostConfigDamperWait = 0 * time.Second
	BoostConfigDamperCap  = 1
)

const boostConfigNoCure = "no cure: a person runs mw config export-boost on the home"

// boostConfigNoCureOnABoost is said on a host that is not home: a Boost's lines
// are the person's to change with mw config set, as the finding says.
const boostConfigNoCureOnABoost = "no cure: a person runs the mw config set the finding names on this host"

// BoostConfig is the check, on the home, that the vault's
// hosts/boost-config.toml holds the home's [tests], [changed_specs], [named_tests], [related_tests], [always_run], [test_parts.<rig>], [shadow_parts.<rig>], [data_parts.<rig>] and [session] deny tables
// alike (mw-gq6.456). contrib/boost-bootstrap.sh gives a new Boost its lines
// from that file, so a rig's line the file lacks or holds differently gates
// that rig on the next Boost with make test, or with the old command. On a host
// that is not home it compares only the lines the host holds with the vault's
// file, and is faulty when one differs (mw-gq6.704). On the home its cure runs
// `mw config export-boost` (ConfigExportBoost: it writes the file and commits
// it by path, mw-gq6.1241); a cure that cannot commit fails, saying why, and
// the damper holds it. On a Boost its cure is `mw config set` of each line held differently.
type BoostConfig struct {
	// Home and Host are the vault's home file and this host's name. A nil
	// Home judges as the home; a home that cannot be told is cannot-tell.
	Home application.HomeFile
	Host string
	// Config is this host's ~/.config/mw/config.toml, and Target the vault's
	// hosts/boost-config.toml.
	Config, Target application.ConfigFile
	// ConfigErr is why this host's config file could not be found, if it
	// could not: the check cannot tell.
	ConfigErr error
	// Vault commits the exported file, by path. Nil leaves the home's cure
	// off, as a check built without a vault to commit in.
	Vault application.BoostConfigVault
	// Origin reads the target as the vault's origin main has it. On a Boost, a
	// line held differently from the clone's file is judged and cured against
	// that text, and with the read failing the verdict is cannot-tell and
	// nothing is cured (mw-gq6.2072). Nil judges against the clone's file alone.
	Origin BoostOrigin
	// Out is where the cure's export says what it brought level; nil is
	// discarded.
	Out io.Writer

	// faulty is the last probe's finding when it was faulty, which the cure's
	// error carries so the report names each rig.
	faulty string
	// onHome is whether the last probe judged this host the home, which is
	// where export-boost may run.
	onHome bool
	// cured is whether the last cure put the fault right: the export committed
	// on the home, or every line was set on a Boost.
	cured bool
	// settable and parts are the lines the last probe on a Boost found held
	// differently: those mw config set can write, and the [test_parts.<rig>] and
	// [shadow_parts.<rig>] tables it cannot, which stay a person's.
	settable []domain.BoostHeld
	parts    []string
}

// NewBoostConfig is the check for the host named host, against the given home
// file, comparing config with the vault's target.
func NewBoostConfig(home application.HomeFile, host string, config, target application.ConfigFile) *BoostConfig {
	return &BoostConfig{Home: home, Host: host, Config: config, Target: target}
}

// Name implements application.DoctorCheck.
func (b *BoostConfig) Name() string { return BoostConfigName }

// Probe implements application.DoctorCheck: on the home,
// cannot-tell when the home cannot be told or this host's config does not
// read; faulty when the vault's file is missing, does not read, or holds any
// line of the two tables differently from the config, naming each. On a host
// that is not home: ok unless a line it holds differs from the vault's.
func (b *BoostConfig) Probe(ctx context.Context) (application.Verdict, string) {
	b.faulty = ""
	b.onHome = false
	b.settable, b.parts = nil, nil
	verdict, reason := b.probe(ctx)
	if verdict == application.DoctorFaulty {
		b.faulty = reason
	}
	return verdict, reason
}

func (b *BoostConfig) probe(ctx context.Context) (application.Verdict, string) {
	isHome := true
	if b.Home != nil {
		home, err := application.IsHome(ctx, b.Home, b.Host)
		if err != nil {
			return application.DoctorCannotTell, fmt.Sprintf("cannot tell whether %s is the home: %v", b.Host, err)
		}
		isHome = home
	}
	b.onHome = isHome
	if b.ConfigErr != nil {
		return application.DoctorCannotTell, fmt.Sprintf("finding the config file: %v", b.ConfigErr)
	}
	if _, exists, err := b.Config.Read(); err == nil && !exists {
		if !isHome {
			return application.DoctorOK, ""
		}
		return application.DoctorCannotTell, fmt.Sprintf("there is no %s to compare", b.Config.Path())
	}
	if !isHome {
		return b.probeBoost(ctx)
	}
	tables, err := readBoostTables(b.Config)
	if err != nil {
		return application.DoctorCannotTell, err.Error()
	}
	fix := fmt.Sprintf("run mw config export-boost (a Boost made now copies its [tests], [changed_specs], [named_tests], [related_tests], [always_run], [test_parts], [shadow_parts], [data_parts] and [session] tables from %s)", application.BoostConfigFile)
	_, exists, err := b.Target.Read()
	if err != nil {
		return application.DoctorCannotTell, fmt.Sprintf("reading %s: %v", b.Target.Path(), err)
	}
	if !exists {
		return application.DoctorFaulty, fmt.Sprintf("the vault has no %s: %s", application.BoostConfigFile, fix)
	}
	vault, err := readBoostTables(b.Target)
	if err != nil {
		return application.DoctorFaulty, fmt.Sprintf("%s; %s", err, fix)
	}
	drift := domain.BoostTablesDrift(tables, vault)
	if len(drift) == 0 {
		return application.DoctorOK, ""
	}
	return application.DoctorFaulty, fmt.Sprintf("%s is not level with %s: %s; %s",
		application.BoostConfigFile, b.Config.Path(), strings.Join(drift, ", "), fix)
}

// probeBoost is the probe on a host that is not home (mw-gq6.704): faulty when a
// [tests], [changed_specs], [named_tests], [related_tests], [always_run], [after_landing] millwright, [test_parts.<rig>], [shadow_parts.<rig>] or [data_parts.<rig>] line this host holds differs
// from the vault's, naming each with both values and the fix. A line this host
// lacks is not faulty (mw sync appends it, mw-gq6.593), nor is a vault with no
// file yet: the home's check says that.
func (b *BoostConfig) probeBoost(ctx context.Context) (application.Verdict, string) {
	_, exists, err := b.Target.Read()
	if err != nil {
		return application.DoctorCannotTell, fmt.Sprintf("reading %s: %v", b.Target.Path(), err)
	}
	if !exists {
		return application.DoctorOK, ""
	}
	here, err := readBoostTables(b.Config)
	if err != nil {
		return application.DoctorCannotTell, err.Error()
	}
	vault, err := readBoostTables(b.Target)
	if err != nil {
		return application.DoctorCannotTell, err.Error()
	}
	// The clone's file is only as new as its last pull. A line that differs from
	// it is judged again against origin's main, so a clone that is behind does
	// not call a newer line faulty, nor cure it back to an older one
	// (mw-gq6.2072). With no difference nothing is asked of origin.
	if b.Origin != nil && len(domain.BoostTablesHeldDifferently(here, vault)) > 0 {
		text, there, err := b.Origin.Read(ctx)
		if err != nil {
			return application.DoctorCannotTell, fmt.Sprintf("this host holds a line differently from the vault clone's %s, and origin's could not be read, so nothing is judged or cured: %v",
				application.BoostConfigFile, err)
		}
		if !there {
			return application.DoctorCannotTell, fmt.Sprintf("this host holds a line differently from the vault clone's %s, and origin's main has no such file, so nothing is judged or cured",
				application.BoostConfigFile)
		}
		if vault, err = parseBoostTables(string(text), "origin's "+application.BoostConfigFile); err != nil {
			return application.DoctorCannotTell, err.Error()
		}
	}
	var held []string
	for _, h := range domain.BoostTablesHeldDifferently(here, vault) {
		if strings.HasPrefix(h.Key, domain.BoostPartsPrefix) || strings.HasPrefix(h.Key, domain.BoostShadowPartsPrefix) {
			b.parts = append(b.parts, h.Key)
			held = append(held, fmt.Sprintf("%s: here %s, vault %s (replace that table in %s with the vault's lines; mw config set cannot write a part name)",
				h.Key, h.Here, h.Vault, b.Config.Path()))
			continue
		}
		if strings.HasPrefix(h.Key, domain.BoostDataPartsPrefix) {
			// A table's paths and command go together, so it is replaced whole.
			b.parts = append(b.parts, h.Key)
			held = append(held, fmt.Sprintf("%s: here %s, vault %s (replace that table in %s with the vault's lines)",
				h.Key, h.Here, h.Vault, b.Config.Path()))
			continue
		}
		b.settable = append(b.settable, h)
		if h.Key == domain.SessionTable+"."+domain.SessionDenyKey || strings.HasPrefix(h.Key, domain.BoostAlwaysRunTable+".") {
			// Here and Vault are TOML arrays already; the shell gets the vault's whole.
			held = append(held, fmt.Sprintf("%s: here %s, vault %s (fix: mw config set %s '%s')", h.Key, h.Here, h.Vault, h.Key, h.Vault))
			continue
		}
		if h.Key == domain.AfterLandingTable+"."+domain.AfterLandingMillwrightKey {
			// A command with $HOME and quotes in it: the shell gets it single-quoted, whole.
			held = append(held, fmt.Sprintf("%s: here %q, vault %q (fix: mw config set %s %s)", h.Key, h.Here, h.Vault, h.Key, singleQuoted(h.Vault)))
			continue
		}
		held = append(held, fmt.Sprintf("%s: here %q, vault %q (fix: mw config set %s %q)", h.Key, h.Here, h.Vault, h.Key, h.Vault))
	}
	if len(held) == 0 {
		return application.DoctorOK, ""
	}
	return application.DoctorFaulty, fmt.Sprintf("this host holds a line differently from the vault's %s, so a story gated here is gated differently: %s",
		application.BoostConfigFile, strings.Join(held, "; "))
}

// singleQuoted is text as one shell word that expands nothing.
func singleQuoted(text string) string {
	return "'" + strings.ReplaceAll(text, "'", `'\''`) + "'"
}

// readBoostTables is the tables of file a Boost copies.
func readBoostTables(file application.ConfigFile) (domain.BoostTables, error) {
	data, _, err := file.Read()
	if err != nil {
		return domain.BoostTables{}, fmt.Errorf("reading %s: %w", file.Path(), err)
	}
	return parseBoostTables(string(data), file.Path())
}

// parseBoostTables is the tables of text, named name in an error.
func parseBoostTables(text, name string) (domain.BoostTables, error) {
	parsed, err := domain.ParseConfigTOML(text)
	if err != nil {
		return domain.BoostTables{}, fmt.Errorf("%s does not parse as TOML: %w", name, err)
	}
	tables, err := domain.BoostTablesOf(parsed)
	if err != nil {
		return domain.BoostTables{}, fmt.Errorf("%s: %w", name, err)
	}
	return tables, nil
}

// Cure implements application.DoctorCheck: on the home it runs the export
// `mw config export-boost` runs, which rewrites hosts/boost-config.toml and
// commits that one path. A write or commit that fails is the error, saying why.
// On a Boost it is what the finding says: for each [tests], [changed_specs],
// [named_tests], [related_tests], [always_run], [session] deny or [after_landing] millwright line held differently, `mw config set <key>
// '<vault line>'` (ConfigSet, with a backup of the config; mw-gq6.1274). A
// [test_parts.<rig>], [shadow_parts.<rig>] or [data_parts.<rig>] table is not set that way and stays a person's, named in
// the error. With no Vault on the home, or nothing to set, there is no cure, and
// the error carries the probe's finding.
func (b *BoostConfig) Cure(ctx context.Context) error {
	b.cured = false
	if !b.onHome && b.faulty != "" && len(b.settable) > 0 {
		return b.cureBoost(ctx)
	}
	if b.onHome && b.Vault != nil && b.faulty != "" {
		out := b.Out
		if out == nil {
			out = io.Discard
		}
		err := application.ConfigExportBoost{
			Config: b.Config, Target: b.Target, Vault: notingCommit{b.Vault, &b.cured},
			Home: b.Home, Host: b.Host, Out: out,
		}.Run(ctx, false)
		if err != nil {
			return fmt.Errorf("mw config export-boost failed: %w", err)
		}
		return nil
	}
	noCure := boostConfigNoCure
	if !b.onHome {
		noCure = boostConfigNoCureOnABoost
	}
	if b.faulty == "" {
		return errors.New(noCure)
	}
	return fmt.Errorf("%s: %s", noCure, b.faulty)
}

// cureBoost sets each line the last probe found held differently to the
// vault's, as mw config set does. A line that fails to set stops the cure,
// saying which; a parts table left is named once the rest is set.
func (b *BoostConfig) cureBoost(ctx context.Context) error {
	out := b.Out
	if out == nil {
		out = io.Discard
	}
	for _, h := range b.settable {
		if err := (application.ConfigSet{File: b.Config, Out: out}).Run(ctx, h.Key, h.Vault, false); err != nil {
			return fmt.Errorf("mw config set %s failed: %w", h.Key, err)
		}
	}
	if len(b.parts) > 0 {
		return fmt.Errorf("%s: %s are held differently, and a whole table is not set with mw config set, so a person replaces them in %s with the vault's lines",
			boostConfigNoCureOnABoost, strings.Join(b.parts, ", "), b.Config.Path())
	}
	b.cured = true
	return nil
}

// notingCommit is the vault the home's export commits in, noting in done that
// a commit was taken. An export that finds the file already level asks for
// none, so a probe still faulty after it spends the episode and is damped.
type notingCommit struct {
	vault application.BoostConfigVault
	done  *bool
}

// Commit implements application.BoostConfigVault.
func (n notingCommit) Commit(ctx context.Context, message string, paths []string) ([]string, error) {
	committed, err := n.vault.Commit(ctx, message, paths)
	if err == nil {
		*n.done = true
	}
	return committed, err
}

// CureEndedEpisode implements application.DoctorCureEndsEpisode: a config
// changed again right after a good cure is a new fault (mw-gq6.2362).
func (b *BoostConfig) CureEndedEpisode() bool { return b.cured }

// Damper implements application.DoctorCheck.
func (b *BoostConfig) Damper() (time.Duration, int) {
	return BoostConfigDamperWait, BoostConfigDamperCap
}

// WayBack implements application.DoctorCheck: the cure rewrites the vault's
// hosts/boost-config.toml and commits it, so the commit before it is the way
// back.
func (b *BoostConfig) WayBack() string {
	return "on the home: git revert the vault's commit of hosts/boost-config.toml made by mw config export-boost; on a Boost: mw config set backs the config up first, cp the newest ~/.config/mw/config.toml.bak-<stamp> over ~/.config/mw/config.toml"
}
