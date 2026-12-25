package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/apartproc"
	"github.com/Jonathan-A-White/millwright/infrastructure/config"
	"github.com/Jonathan-A-White/millwright/infrastructure/peekremote"
	"github.com/Jonathan-A-White/millwright/infrastructure/vault"
)

// shadowFlags are the flags of mw suite that make it a shadow run (mw-svhwiaj.5),
// or clear a rig of the ones before.
type shadowFlags struct {
	batch int
	line  string
	clear bool
}

// theBatch is the line of the batch --shadow names: the one --shadow-line gives,
// else the newest of that number in this vault's metrics.
func (f shadowFlags) theBatch(ctx context.Context, files *vault.Vault, rig string) (application.BatchMetric, error) {
	if f.line != "" {
		var given application.BatchMetric
		if err := json.Unmarshal([]byte(f.line), &given); err != nil {
			return given, fmt.Errorf("--shadow-line is not a batch's line of %s: %w", application.MetricsFile, err)
		}
		if given.Rig != rig || given.Batch != f.batch {
			return given, fmt.Errorf("--shadow-line is of batch %d of %s, not of batch %d of %s", given.Batch, given.Rig, f.batch, rig)
		}
		return given, nil
	}
	lines, err := files.Batches(ctx)
	if err != nil {
		return application.BatchMetric{}, err
	}
	var found application.BatchMetric
	for _, line := range lines {
		if line.Rig == rig && line.Batch == f.batch && line.Outcome != application.BatchHeld && !line.At.Before(found.At) {
			found = line
		}
	}
	if found.Rig == "" {
		return found, fmt.Errorf("%s has no line of a landed batch %d of %s", application.MetricsFile, f.batch, rig)
	}
	return found, nil
}

// shadowSuiteSpringJob is the job that makes the shadow runs: on the home, of the
// rigs of [shadow_suite], each `mw suite <rig> --shadow <batch>` in a process of
// its own, on another host with room while the home is busy.
func shadowSuiteSpringJob(host string, out io.Writer) (application.SpringJob, error) {
	dir, err := config.Vault()
	if err != nil {
		return application.SpringJob{}, err
	}
	self, err := os.Executable()
	if err != nil {
		return application.SpringJob{}, fmt.Errorf("finding the mw binary to make the shadow runs with: %w", err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return application.SpringJob{}, fmt.Errorf("finding the home directory to keep the shadow runs' state in: %w", err)
	}
	where, err := nightlyPlace(host, dir, out)
	if err != nil {
		return application.SpringJob{}, err
	}
	files := vault.New(dir)
	where.Rules = files
	runs := &apartproc.Shadows{Dir: nightlyStateDir(home, shadowStateKind), Program: self, ReadsHandOn: true}
	hosts := newSSHBatchHosts(host, nil)
	job := &application.ShadowSuites{
		First: config.ShadowSuite, Batches: files, Records: files, Files: mwVault(dir, host), Mailbox: mwGateway(dir, host),
		Home: func(ctx context.Context) (bool, error) {
			return application.IsHome(ctx, mwVault(dir, host), host)
		},
		Here: func(ctx context.Context, rig string, batch application.BatchMetric) error {
			return runs.Run(ctx, rig, batch.Batch)
		},
		There: func(ctx context.Context, on, rig string, batch application.BatchMetric) error {
			reach, gaps, err := hosts.reach(ctx)
			if err != nil {
				return fmt.Errorf("reading where %s is reached: %w", on, err)
			}
			argv, err := peekremote.Remote{Reach: reach, Gaps: gaps}.ShadowArgv(on, rig, batch)
			if err != nil {
				return err
			}
			return runs.RunOn(ctx, rig, batch.Batch, on, argv)
		},
		Running: runs.Running, Await: runs.Await,
		Where: where, Host: host,
	}
	return job.Job(), nil
}

// relatedTestsInForce is the config file's [related_tests] table without the rigs
// whose shadow runs put them back on their whole gate (application.ShortGatesOff),
// read from the vault's records. Records that cannot be read take every rig's line
// away: the whole gate is the one that is never wrong.
func relatedTestsInForce(vaultDir string) (map[string]string, error) {
	related, err := config.RelatedTests()
	if err != nil || len(related) == 0 {
		return related, err
	}
	lines, err := vault.New(vaultDir).Shadows(context.Background())
	if err != nil {
		return map[string]string{}, nil
	}
	for _, off := range application.ShortGatesOff(lines) {
		delete(related, off.Rig)
	}
	return related, nil
}

// clearShadows is mw suite <rig> --shadow-clear.
func clearShadows(ctx context.Context, out io.Writer, dir, host, rig string) error {
	if err := application.ClearShadows(ctx, vault.New(dir), mwVault(dir, host), host, rig, time.Now()); err != nil {
		return err
	}
	fmt.Fprintf(out, "cleared  %s: its next landing runs its [related_tests] line, and its next short landings are checked as its first\n", rig)
	return nil
}
