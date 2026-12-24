package peekremote

import (
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
)

func TestShadowArgvCarriesTheBatchsLineToTheHost(t *testing.T) {
	r := Remote{Reach: map[string]string{"cloud9": "ssh mw@10.0.0.9"}}
	argv, err := r.ShadowArgv("cloud9", "lampas", application.BatchMetric{Kind: "batch", Rig: "lampas", Batch: 556, Commit: "abc"})
	if err != nil {
		t.Fatal(err)
	}
	got := strings.ReplaceAll(argv[len(argv)-1], `'\''`, `'`)
	if !strings.HasPrefix(got, "bash -lc 'MW_HAND_ON=read mw suite 'lampas' --shadow 556 --shadow-line '{") || !strings.Contains(got, `"commit":"abc"`) {
		t.Errorf("got %q", got)
	}
}
