package rig

import "strings"

// WithNamedLinks names the line each rig runs in a landing before its named
// tests, by rig name, as the named_tests_link key of the rig's file has it
// (mw-ocvmnyc): a landing is cut bare, and a rig's real-data tests (lampas:
// data/raw, made by npm run lxx:link) skip themselves without the link, so a
// run of them on main alone could not say whose a failure is. A rig the map
// does not name, or names with a blank line, runs its named tests as it did.
func WithNamedLinks(links map[string]string) CheckOption {
	return func(c *Checks) {
		if c.namedLink == nil {
			c.namedLink = map[string]string{}
		}
		for rig, line := range links {
			if strings.TrimSpace(line) != "" {
				c.namedLink[rig] = line
			}
		}
	}
}

// withLink is the rig's named-tests line (or its whole-suite line, in Run) with its link line run first: the
// tests are run only when the link made, in one command, so that the run takes
// one test-runner slot and one bound, and a link that fails is a run that failed
// and named no test.
func (c *Checks) withLink(rig, line string) string {
	if link := c.namedLink[rig]; link != "" {
		return "(" + link + "\n) && (" + line + "\n)"
	}
	return line
}
