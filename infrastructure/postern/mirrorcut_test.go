package postern_test

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"

	"github.com/Jonathan-A-White/millwright/infrastructure/boundcmd/boundcmdtest"
	posternhttp "github.com/Jonathan-A-White/millwright/infrastructure/postern"
)

// A killed ssh that had printed nothing was read as "no file there"
// (mw-gq6.2378).
func TestLastIndexTimeCancelledIsAnErrorNotNoFile(t *testing.T) {
	t.Parallel()
	var found bool
	err := boundcmdtest.CancelledWhileRunning(t, "", func(program string) func(context.Context) error {
		return func(ctx context.Context) (err error) {
			_, found, err = posternhttp.Mirrorer{}.LastIndexTime(ctx, []string{program}, "/nowhere")
			return err
		}
	})
	if err == nil || found {
		t.Fatalf("a cancelled ask: found %v, err %v; want an error", found, err)
	}
}

func TestLastIndexTimeTakesOnlyASilentExit1ForNoFile(t *testing.T) {
	t.Parallel()
	for status, noFile := range map[int]bool{1: true, 2: false, 255: false} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			t.Parallel()
			ssh := filepath.Join(t.TempDir(), "ssh")
			syscall.ForkLock.RLock()
			err := os.WriteFile(ssh, []byte("#!/bin/sh\nexit "+strconv.Itoa(status)+"\n"), 0o700)
			syscall.ForkLock.RUnlock()
			if err != nil {
				t.Fatal(err)
			}
			_, found, err := posternhttp.Mirrorer{}.LastIndexTime(context.Background(), []string{ssh}, "/nowhere")
			if found {
				t.Fatalf("exit %d with nothing printed: a time was found", status)
			}
			if noFile != (err == nil) {
				t.Fatalf("exit %d with nothing printed: err = %v, want no file %v", status, err, noFile)
			}
		})
	}
}
