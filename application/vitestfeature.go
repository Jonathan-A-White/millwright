package application

import (
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/Jonathan-A-White/millwright/domain"
)

// vitestOnFeature finds a criterion's `vitest run` (under npx, npm exec or bare)
// followed, on the same line, by a path that ends in .feature.
var vitestOnFeature = regexp.MustCompile("(?i)\\bvitest\\s+run\\b[^\\n]*?([^\\s'\"`;&|()<>]+\\.feature)\\b")

// vitestFeatureWarning is the one warning, empty for none, of a story whose
// acceptance has a criterion that runs vitest on a .feature file. Vitest's include
// matches test files (tests/**/*.test.ts, features/steps/*.steps.tsx) and never a
// Gherkin file, so the command runs no test and the Builder and the Clerk who
// check it guess the steps file (mw-gq6.1775). The warning names the steps file
// to run. A warning only: the keys are written all the same.
func vitestFeatureWarning(id, acceptance string) string {
	var found []string
	for _, criterion := range domain.AcceptanceCriteria(acceptance) {
		m := vitestOnFeature.FindStringSubmatch(criterion.Text)
		if m == nil {
			continue
		}
		steps := "features/steps/" + strings.TrimSuffix(path.Base(m[1]), ".feature") + ".steps.tsx"
		found = append(found, fmt.Sprintf("criterion %d runs vitest on %s, which matches no test file; name the steps file (%s)",
			criterion.Number, m[1], steps))
	}
	if len(found) == 0 {
		return ""
	}
	return fmt.Sprintf("WARN: %s: %s: vitest runs 0 tests on a .feature file, so the criterion proves nothing", id, strings.Join(found, "; "))
}
