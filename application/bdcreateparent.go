package application

import "strings"

// BdInheritLabelsFlag is mw's word on a bd create --parent that keeps the
// parent's labels on the child, as bd hands them down by itself. bd has no such
// flag, so mw bd takes it off the command (mw-gq6.2091).
const BdInheritLabelsFlag = "--inherit-labels"

// bdNoInheritLabelsFlag is bd's flag for a child that takes none of its parent's
// labels.
const bdNoInheritLabelsFlag = "--no-inherit-labels"

// withoutInheritedLabels is the arguments to run bd with: a create (or new)
// under a --parent gets --no-inherit-labels, because bd hands the parent's labels
// (his-priority, hitl, hitl:todo, digest) down to the child, and a child filed by
// a Clerk or the Mayor would then say the Governor set what he never saw
// (mw-gq6.2091). A call that says --inherit-labels is run without it and
// without --no-inherit-labels; one that already says --no-inherit-labels is run as
// given. Any other command is returned as it came.
func withoutInheritedLabels(args []string) []string {
	call := parseBdCall(args)
	if call.sub != "create" && call.sub != "new" {
		return args
	}
	parented, inherit, already := false, false, false
	kept := make([]string, 0, len(args)+1)
	for _, arg := range args[len(args)-len(call.rest):] {
		switch {
		case arg == "--parent" || strings.HasPrefix(arg, "--parent="):
			parented = true
		case arg == BdInheritLabelsFlag:
			inherit = true
			continue
		case arg == bdNoInheritLabelsFlag:
			already = true
		}
		kept = append(kept, arg)
	}
	if !inherit && !parented {
		return args
	}
	run := append([]string(nil), args[:len(args)-len(call.rest)]...)
	run = append(run, kept...)
	if parented && !inherit && !already {
		run = append(run, bdNoInheritLabelsFlag)
	}
	return run
}
