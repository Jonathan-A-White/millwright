package application_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// mw-gq6.1929: a batch that ran nothing gives its number back (mw-gq6.1925), and the
// next batch takes it again; what the first said of itself, in its Held line, its
// notes, its report and mw land's output, must not name that number, or two batches
// of a rig read as one.

// aNumberedVault is a batch's records as the vault keeps them: a number for each
// batch begun, a directory of files under it, and a number given back when nothing
// was kept in its directory and no higher number was taken.
type aNumberedVault struct {
	taken int
	files map[string]string
}

func (v *aNumberedVault) NewBatch(context.Context, string) (int, error) {
	v.taken++
	return v.taken, nil
}

func (v *aNumberedVault) PutBatchFile(_ context.Context, rig string, number int, name, contents string) (string, error) {
	where := fmt.Sprintf("%s/%s/%d/%s", application.BatchDir, rig, number, name)
	v.files[where] = contents
	return where, nil
}

func (v *aNumberedVault) BatchFilePath(string, int, string) string { return "" }

func (v *aNumberedVault) GiveBackBatch(_ context.Context, rig string, number int) error {
	dir := fmt.Sprintf("%s/%s/%d/", application.BatchDir, rig, number)
	for where := range v.files {
		if strings.HasPrefix(where, dir) {
			return fmt.Errorf("%s holds %s", dir, where)
		}
	}
	if number == v.taken {
		v.taken--
	}
	return nil
}

// under lists the files kept under batch number of the rig.
func (v *aNumberedVault) under(rig string, number int) []string {
	dir := fmt.Sprintf("%s/%s/%d/", application.BatchDir, rig, number)
	var kept []string
	for where := range v.files {
		if strings.HasPrefix(where, dir) {
			kept = append(kept, where)
		}
	}
	sort.Strings(kept)
	return kept
}

func TestAHandedOnBatchReportDoesNotNameANumberTheNextBatchTakes(t *testing.T) {
	ways := []struct {
		name   string
		refuse func(*aSetAsideBatch)
	}{
		{"given way before the gate", func(a *aSetAsideBatch) {
			a.land.Next.GiveWay = &givingWayGate{since: time.Date(2026, 12, 10, 20, 24, 12, 0, time.UTC)}
		}},
		{"the host still busy after the wait", func(a *aSetAsideBatch) { aHostAtLoad(a, halfOver()) }},
		{"the host far over its cores after the wait", func(a *aSetAsideBatch) { aHostAtLoad(a, farOver()) }},
		{"handed on while it waited for the gate lock", func(a *aSetAsideBatch) {
			handOn := &apptest.FakeBatchHandOn{}
			if err := handOn.Ask(context.Background(), "millwright"); err != nil {
				t.Fatal(err)
			}
			a.land.Next.GateLock = &aGateLockOfAnother{}
			a.land.HandOn, a.land.HandOnPoll = handOn, time.Millisecond
		}},
	}
	for _, way := range ways {
		t.Run(way.name, func(t *testing.T) {
			vault := &aNumberedVault{taken: 594, files: map[string]string{}}
			var printed bytes.Buffer
			report, _, a := aRunBatchRefusedAtTheGate(t, func(a *aSetAsideBatch) {
				a.land.Records = vault
				a.land.Next.Out = io.MultiWriter(&printed, io.Discard)
				way.refuse(a)
			})
			if report.Landed || report.Held == "" {
				t.Fatalf("expected the batch held, got landed %v, held %q", report.Landed, report.Held)
			}
			_ = a

			const named = "batch 595 of"
			said := map[string]string{
				"Held":    report.Held,
				"HeldErr": fmt.Sprint(report.HeldErr()),
				"String":  report.String(),
				"Notes":   strings.Join(report.Notes, "\n"),
				"output":  printed.String(),
			}
			for what, text := range said {
				if strings.Contains(text, named) {
					t.Errorf("expected the %s of a batch that gave its number back not to say %q, got:\n%s", what, named, text)
				}
			}
			if kept := vault.under("millwright", 595); len(kept) != 0 {
				t.Errorf("expected no record kept under batch 595, got %v", kept)
			}

			// The next batch takes 595 again, and its records are the only ones under it.
			next, err := vault.NewBatch(context.Background(), "millwright")
			if err != nil || next != 595 {
				t.Fatalf("expected the next batch to take 595, got %d, %v", next, err)
			}
			if _, err := vault.PutBatchFile(context.Background(), "millwright", next, "outcome", "landed\n"); err != nil {
				t.Fatal(err)
			}
			if kept := vault.under("millwright", 595); len(kept) != 1 {
				t.Errorf("expected only the next batch's file under 595, got %v", kept)
			}
		})
	}
}
