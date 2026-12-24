package rig

import (
	"context"
	"strings"

	"github.com/Jonathan-A-White/millwright/application"
)

// Checks satisfies the port a Builder's own check of the tests its change reaches is
// read through.
var _ application.ReachedGates = (*Checks)(nil)

// WithReachedLines names each rig's related-tests line for a Builder's own check, by
// rig name, and the rigs the `[builder_gate]` table of the config file gates by it
// (mw-svhwiaj.3). It is apart from WithRelatedCommands, which is the landing gate's.
func WithReachedLines(lines map[string]string, gated map[string]bool) CheckOption {
	return func(c *Checks) {
		c.reached, c.reachedGated = nonBlank(lines), gated
	}
}

// BuilderGateReached implements application.ReachedGates.
func (c *Checks) BuilderGateReached(rig string) bool { return c.reachedGated[rig] }

// ReachedLine implements application.ReachedGates: the rig's related-tests line with
// the files RunRelated would give it for the same span, the rig's always-run tests
// among them, which are not counted as changed.
func (c *Checks) ReachedLine(ctx context.Context, rig, dir, base string) (application.ReachedLine, error) {
	template, named := c.reached[rig]
	if !named {
		return application.ReachedLine{}, nil
	}
	changed, err := c.changedFilesSkipping(ctx, dir, application.RelatedSpan{Base: base})
	if err != nil {
		return application.ReachedLine{}, err
	}
	files, _ := c.leavingOutTiming(rig, changed)
	if len(files) == 0 {
		return application.ReachedLine{Line: template}, nil
	}
	return application.ReachedLine{
		Line:    template,
		Command: strings.ReplaceAll(template, FilesPlaceholder, shellWords(c.withAlwaysRun(rig, dir, files))),
		Files:   len(files),
	}, nil
}
