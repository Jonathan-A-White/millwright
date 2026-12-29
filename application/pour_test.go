package application_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/domain"
)

// mw-gq6.2381: the Gateway's error holds the whole bd command line, the story's
// title with it, so the words of a database fault are looked for in the rest.
func TestAFailedPourWhoseTitleNamesATimeoutIsNotPouredAgain(t *testing.T) {
	for _, mark := range []string{"i/o timeout", "invalid connection", "Dolt server unreachable"} {
		title := "A pour that met " + mark + " is lost"
		for _, tc := range []struct {
			said  string
			pours int
		}{
			{"no such formula", 1},
			{mark, 2},
		} {
			t.Run(mark+"/"+tc.said, func(t *testing.T) {
				dispatch, tracker, _, _, _ := aFactory(t)
				dispatch.Wait = func(context.Context, time.Duration) error { return nil }
				tracker.AddStory("mw-gq6", domain.Story{ID: "mw-gq6.1", Title: title})
				tracker.FailPours(fmt.Errorf("bd mol pour tdd-feature --var story=mw-gq6.1 --var title=%s --json: exit status 1: %s", title, tc.said))

				_, err := dispatch.Run(context.Background())
				if (err == nil) != (tc.pours == 2) {
					t.Errorf("dispatching: %v", err)
				}
				if got := countAsked(tracker, "PourFormula"); got != tc.pours {
					t.Errorf("expected %d pours, asked %d", tc.pours, got)
				}
			})
		}
	}
}
