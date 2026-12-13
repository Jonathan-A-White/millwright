package application

import (
	"fmt"
	"io"
	"strings"
)

// hitlBuilderLabel is the hitl label (hitl, or hitl:<kind>) a Builder story
// carries, or "" for a story that has none or is no Builder story: one with no
// rig or no target branch, a To do card (hitl:todo), or the Governor's own demo
// (mw-gq6.1975). mw dispatch holds a story with such a label for the Governor
// and never runs it, so a story filed from a hitl bead that kept the label is
// held with nothing at release saying why.
func hitlBuilderLabel(d StoryDetail) string {
	if d.IsEpic || d.GovernorsDemo() {
		return ""
	}
	merged := d.Merged()
	if strings.TrimSpace(merged.Rig) == "" || strings.TrimSpace(merged.Branch) == "" {
		return ""
	}
	for _, label := range d.Labels {
		switch {
		case strings.EqualFold(label, LabelHitlTodo):
		case strings.EqualFold(label, LabelHitl), strings.HasPrefix(strings.ToLower(label), LabelHitlKindPrefix):
			return label
		}
	}
	return ""
}

// removeLabelCommand is the command that takes a label off a story.
func removeLabelCommand(id, label string) string {
	return fmt.Sprintf("bd update %s --remove-label %s", id, label)
}

// hitlBuilderWhy is why a released Builder story carrying a hitl label is still
// not run: the label, what dispatch does with it and the command that ends it.
func hitlBuilderWhy(id, label string) string {
	return fmt.Sprintf("it has the label %s: mw dispatch holds a story with it for the Governor and no Builder takes it; "+
		"if a Builder is to work it, remove the label with: %s", label, removeLabelCommand(id, label))
}

// warnHitlBuilder says, for each of details that is a Builder story carrying a
// hitl label, that dispatch will hold it for the Governor and how to take the
// label off. A warning only: mw release releases the story all the same. A nil
// out prints nothing.
func warnHitlBuilder(out io.Writer, details ...StoryDetail) {
	if out == nil {
		return
	}
	for _, d := range details {
		if label := hitlBuilderLabel(d); label != "" {
			fmt.Fprintf(out, "WARN: %s: released, but %s\n", d.Story.ID, hitlBuilderWhy(d.Story.ID, label))
		}
	}
}
