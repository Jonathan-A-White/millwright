package postern_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Jonathan-A-White/millwright/infrastructure/boundcmd/boundcmdtest"
	posternhttp "github.com/Jonathan-A-White/millwright/infrastructure/postern"
)

func TestMirrorerLastTimeReturnsWhenItsSSHLeavesAChild(t *testing.T) {
	t.Parallel()
	boundcmdtest.LeavesAChild(t, boundcmdtest.Case{
		Says: `echo '{"firstSeen":"2026-01-02T03:04:05Z"}'`,
		Setup: func(t *testing.T, program string) func(context.Context) error {
			return func(ctx context.Context) error {
				_, found, err := posternhttp.Mirrorer{}.LastIndexTime(ctx, []string{program}, "/nowhere")
				if err == nil && !found {
					return errors.New("no time was read")
				}
				return err
			}
		},
	})
}

// Not parallel: the stand-in rsync is found on PATH.
func TestMirrorerCopyReturnsWhenItsRsyncLeavesAChild(t *testing.T) {
	boundcmdtest.LeavesAChild(t, boundcmdtest.Case{
		Name: "rsync",
		Setup: func(t *testing.T, program string) func(context.Context) error {
			t.Setenv("PATH", filepath.Dir(program)+string(os.PathListSeparator)+os.Getenv("PATH"))
			from := t.TempDir()
			return func(ctx context.Context) error {
				return posternhttp.Mirrorer{}.Copy(ctx, from, []string{"name"}, nil, "nowhere:dir")
			}
		},
	})
}
