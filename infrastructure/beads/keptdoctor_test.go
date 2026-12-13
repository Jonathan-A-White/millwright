package beads_test

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/infrastructure/beads"
	"github.com/Jonathan-A-White/millwright/infrastructure/doctor"
)

// mw-gq6.612: after mw-gq6.608 the desktop's mw doctor still started about 4 bd
// a minute with nothing wrong: the work in hand (three listings) and every bead
// (one more) for the DAMPERS line and the starved-rig check, on every run. With
// the connection kept open the doctor reads them over it, and the one bd left
// on a run was beads-batch's `bd config get dolt.auto-commit`, which asks bd
// itself how it commits and is no row of the server's. mw-gq6.1586: with the
// connection kept, beads-batch reads what bd would answer (the environment, then
// the vault's .beads/config.yaml) and starts no bd at all.
func TestADoctorRunWithNothingWrongStartsNoBd(t *testing.T) {
	ctx := context.Background()
	program, asked := recordingBd(t)
	server := aQuietFactory(asked)
	vault := t.TempDir()
	if err := os.MkdirAll(filepath.Join(vault, ".beads"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vault, ".beads", "config.yaml"), []byte("dolt:\n  auto-commit: batch\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	g := beads.New(vault, beads.WithProgram(program), beads.WithHeadDB(server.open(t)),
		beads.WithActor("mw@desktop"), beads.WithKeptSaid(io.Discard))

	now := time.Date(2026, 10, 18, 13, 0, 0, 0, time.UTC)
	survey := application.DamperSurvey{Tracker: g, Notes: g, Graph: g}
	store := doctor.New(t.TempDir())
	doc := application.Doctor{
		Checks: application.DoctorChecks{
			doctor.NewBeadsBatch(vault, g.AutoCommit),
			doctor.NewBeadsChurn(g.ServerConnections, store),
			&application.StarvedRigCheck{
				Host:   "desktop",
				Alarms: func(ctx context.Context) ([]application.DamperAlarm, error) { return survey.Starved(ctx, now) },
				Mail:   func(context.Context, application.NewMessage) error { return nil },
			},
			&apptest.FakeDoctorCheck{CheckName: "quiet", Verdict: application.DoctorOK},
		},
		State:   store,
		Log:     store,
		Notes:   g,
		Dampers: survey,
		Host:    "desktop",
		Now:     func() time.Time { return now },
		Out:     io.Discard,
	}

	if _, err := doc.Run(ctx, "", false); err != nil {
		t.Fatalf("the first run: %v", err)
	}
	from := len(bdCallsSince(t, asked, 0))
	now = now.Add(5 * time.Minute)
	report, err := doc.Run(ctx, "", false)
	if err != nil {
		t.Fatalf("the second run: %v", err)
	}
	for _, result := range report.Results {
		if result.Verdict != "ok" {
			t.Errorf("expected every check ok, got %s %s: %s", result.Check, result.Verdict, result.Reason)
		}
	}
	calls := bdCallsSince(t, asked, from)
	if len(calls) != 0 {
		t.Errorf("expected no bd started by a doctor run with nothing wrong, got %d:\n%s", len(calls), strings.Join(calls, "\n"))
	}
	if len(server.unknown) > 0 {
		t.Errorf("the stand-in server was asked what it does not know:\n%s", strings.Join(server.unknown, "\n"))
	}
}

// What bd answers for dolt.auto-commit is the environment's BD_DOLT_AUTO_COMMIT
// when it is set, else the vault's .beads/config.yaml, else on. With the kept
// connection up the gateway answers so without starting a bd; without it, bd is
// asked, as before (mw-gq6.1586).
func TestAutoCommitWithTheKeptConnectionStartsNoBdAndReadsWhatBdWould(t *testing.T) {
	cases := []struct {
		name, config, env, want string
	}{
		{"the vault says batch", "dolt:\n  auto-commit: batch\n", "", "batch"},
		{"the vault says batch, flat key", "dolt.auto-commit: Batch\n", "", "batch"},
		{"the environment beats the vault", "dolt:\n  auto-commit: batch\n", "ON", "on"},
		{"no file says on", "", "", "on"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("BD_DOLT_AUTO_COMMIT", c.env)
			program, asked := recordingBd(t)
			vault := t.TempDir()
			if c.config != "" {
				if err := os.MkdirAll(filepath.Join(vault, ".beads"), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(vault, ".beads", "config.yaml"), []byte(c.config), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			g := beads.New(vault, beads.WithProgram(program), beads.WithHeadDB(aQuietFactory(asked).open(t)), beads.WithKeptSaid(io.Discard))
			got, err := g.AutoCommit(context.Background())
			if err != nil || got != c.want {
				t.Fatalf("expected %q, got %q (%v)", c.want, got, err)
			}
			if calls := bdCallsSince(t, asked, 0); len(calls) != 0 {
				t.Errorf("expected no bd started, got %d:\n%s", len(calls), strings.Join(calls, "\n"))
			}
		})
	}
}
