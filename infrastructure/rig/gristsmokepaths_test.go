package rig_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
)

// mw-gq6.2083: a landing of the factory's own rig that changes only tests of the
// grist code cannot change an answer, since a test file is never in the binary
// the mill runs, so it smokes no app; a change to the code under any of the
// factory's paths still smokes every app.
func TestAFactoryLandingOfGristTestsAloneSmokesNoApp(t *testing.T) {
	here, _ := aRig(t)
	ctx := context.Background()
	apps := map[string]string{"lampas": "/rigs/lampas", "millet": "/rigs/millet"}
	smoke := application.GristSmokeAfter{Touches: rig.New(), Smoke: application.GristSmoke{}, Apps: apps}
	// A host that names no [grist-apps] is asked the same of the same paths.
	unhosted := application.GristSmokeAfter{Touches: rig.New()}

	code := []string{
		"application/gristsend.go",
		"infrastructure/grist/pool.go",
		"infrastructure/claude/grind.go",
		"infrastructure/rig/grinds.go",
	}
	tests := []string{
		"application/gristlevelparallel_test.go",
		"infrastructure/grist/pool_test.go",
		"infrastructure/claude/grindwarm_test.go",
		"infrastructure/rig/grinds_test.go",
	}

	type landing struct {
		name  string
		files []string
		want  []string
	}
	every := []string{"lampas", "millet"}
	landings := []landing{{name: "every test together", files: tests}}
	for i, file := range code {
		landings = append(landings,
			landing{name: "test " + tests[i], files: []string{tests[i]}},
			landing{name: "code " + file, files: []string{file}, want: every},
			landing{name: "both " + file, files: []string{file, tests[i]}, want: every},
			// A test of another path's code beside it takes nothing away.
			landing{name: "another's test beside " + file, files: []string{file, tests[(i+1)%len(tests)]}, want: every},
		)
	}

	for i, l := range landings {
		t.Run(l.name, func(t *testing.T) {
			branch := fmt.Sprintf("mw/landing-%d", i)
			run(t, here, "git", "checkout", "-q", "-b", branch, "main")
			for _, file := range l.files {
				write(t, here, file, "package changed\n")
			}
			run(t, here, "git", "add", "-A")
			run(t, here, "git", "commit", "-qm", l.name)

			got, notes := smoke.Wants(ctx, application.FactoryRig, here, "main", branch)
			if fmt.Sprint(got) != fmt.Sprint(l.want) || len(notes) != 0 {
				t.Errorf("landing %v: expected the apps %v smoked, got %v, notes %v", l.files, l.want, got, notes)
			}
			if unsmoked := unhosted.Unsmoked(ctx, application.FactoryRig, here, "main", branch); unsmoked != (l.want != nil) {
				t.Errorf("landing %v: expected Unsmoked %v, got %v", l.files, l.want != nil, unsmoked)
			}
		})
	}
}
