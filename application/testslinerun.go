package application

import "context"

// TestsLineRunner is the optional part of a SuiteRunner that runs a line of the
// rig's tests (its tests line, a part of it, one test file of it) with the rig's
// named_tests_link line run first (mw-q5j0ooe): a landing is cut bare, and a
// rig's real-data tests skip themselves without the link, so a part run in a
// bare tree passes having tested nothing. RunLine runs a line as it is, and is
// what a line that is no test of the rig (a changelog check, a line count) is
// run through.
type TestsLineRunner interface {
	RunTestsLine(ctx context.Context, rig, dir, command string) (Checked, error)
}

// runTestsLine runs command, a line of the rig's tests, through r: with the
// rig's link line first when r runs lines so, else as RunLine runs it.
func runTestsLine(ctx context.Context, r SuiteRunner, rig, dir, command string) (Checked, error) {
	if linked, ok := r.(TestsLineRunner); ok {
		return linked.RunTestsLine(ctx, rig, dir, command)
	}
	return r.RunLine(ctx, rig, dir, command)
}
