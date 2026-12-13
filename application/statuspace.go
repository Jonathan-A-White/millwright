package application

import (
	"context"
	"fmt"
	"strings"
)

// PaceHeading heads the section naming, for each paced list, how many of its
// stories are held, ready and running (mw-gq6.1977).
const PaceHeading = "PACE"

// PaceLine is one paced list with a story alive: its name and how many of its
// stories are held, ready and running.
type PaceLine struct {
	List                 string
	Held, Ready, Running int
}

// String is the line as mw status prints it.
func (p PaceLine) String() string {
	return fmt.Sprintf("%s: %d held, %d ready, %d running", p.List, p.Held, p.Ready, p.Running)
}

// paceLines counts each paced list's stories by the read of the tracker's work
// that status already made (Held, Ready, Running and OpenClaimed), not by a read
// of the list's stories or an epic's children, which a long epic refuses. A list
// with none of its stories held, ready or running, or one that cannot be read, has
// no line: mw groom names a list with nothing open.
func (s Status) paceLines(ctx context.Context, work WorkInHand) []PaceLine {
	if s.Paced == nil {
		return nil
	}
	lists, err := s.Paced.PacedLists(ctx)
	if err != nil || len(lists) == 0 {
		return nil
	}
	state := map[string]byte{}
	for _, group := range []struct {
		mark    byte
		stories []StoryDetail
	}{{'h', work.Held}, {'r', work.Ready}, {'g', work.Running}, {'g', work.OpenClaimed}} {
		for _, d := range group.stories {
			state[d.Story.ID] = group.mark
		}
	}
	var out []PaceLine
	for _, list := range lists {
		line := PaceLine{List: list.Name}
		for _, id := range listIDs(list.IDs) {
			switch state[id] {
			case 'h':
				line.Held++
			case 'r':
				line.Ready++
			case 'g':
				line.Running++
			}
		}
		if line.Held+line.Ready+line.Running > 0 {
			out = append(out, line)
		}
	}
	return out
}

// writePace prints the PACE section: one line a paced list. Nothing when no
// list has a story alive.
func writePace(b *strings.Builder, lines []PaceLine) {
	if len(lines) == 0 {
		return
	}
	clip(b, fmt.Sprintf("%s (%d)", PaceHeading, len(lines)))
	for _, line := range lines {
		clip(b, "  "+line.String())
	}
	b.WriteString("\n")
}
