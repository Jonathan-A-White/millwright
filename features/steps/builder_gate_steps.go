package steps

import (
	"fmt"
	"os"
	"strings"

	"github.com/Jonathan-A-White/millwright/infrastructure/rig"

	"github.com/cucumber/godog"
)

// registerBuilderGateSteps registers the steps of features/builder_gate.feature: a
// host whose [builder_gate] table gates the Builder's own check of the rig by its
// related-tests line, and mw check --whole.
func registerBuilderGateSteps(ctx *godog.ScenarioContext, c *nextContext) {
	ctx.Given(`^the host gates a Builder's own check of the rig by the tests its change reaches$`, func() error {
		c.builderGate = map[string]bool{c.rigKey(): true}
		return nil
	})
	ctx.When(`^a session checks the whole of "([^"]*)"$`, func(id string) error {
		return c.checkingWhole(func() error { return c.checkWith(id, rig.NewSlots()) })
	})
	ctx.When(`^a session checks the whole of "([^"]*)" part (\d+)$`, func(id string, part int) error {
		return c.checkingWhole(func() error { return c.aSessionChecksAPart(id, part) })
	})
	ctx.Then(`^no part of the rig's gate ran$`, func() error {
		if ran, err := os.ReadFile(c.checkLog); err == nil && strings.TrimSpace(string(ran)) != "" {
			return fmt.Errorf("expected none of the rig's parts to have run, but they logged:\n%s", ran)
		}
		return nil
	})
}

// checkingWhole runs check as mw check --whole.
func (c *nextContext) checkingWhole(check func() error) error {
	c.checkWhole = true
	defer func() { c.checkWhole = false }()
	return check()
}
