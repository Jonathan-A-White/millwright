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
//
// bd q (quick capture) takes --parent and hands the labels down as well, and has
// no --no-inherit-labels (mw-gq6.2092), so a q under a --parent is run as
// create --silent, which takes the same -l, -p, -t and --parent and prints the
// same one line, the id. bd create --graph takes the parent in its plan and
// inherits nothing, and bd create --file refuses --parent, so neither needs this.
func withoutInheritedLabels(args []string) []string {
	call := parseBdCall(args)
	quick := call.sub == "q"
	if call.sub != "create" && call.sub != "new" && !quick {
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
	if quick && parented && !inherit {
		run[len(run)-1] = "create"
		kept = append(kept, "--silent")
	}
	run = append(run, kept...)
	if parented && !inherit && !already {
		run = append(run, bdNoInheritLabelsFlag)
	}
	return run
}
