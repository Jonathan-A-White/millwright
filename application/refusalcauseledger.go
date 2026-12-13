package application

import (
	"context"
	"fmt"
)

// appendLedgerLine appends line, the ledger line of the outcome, to the seat's
// ledger, and first sees that a line that says the story was not landed is
// written with its cause (mw-gq6.1969): the story's cause is named, when it is
// not, from the kind of the refusal (refusalCauses). A kind the table does not
// place has no class to name, and its line is not written: the error says the
// kind, so that it is placed there or named with mw cause.
func (n Next) appendLedgerLine(ctx context.Context, c *closeOut, report *NextReport, outcome, line string) error {
	if err := n.causeBeforeRefusalLine(ctx, c, report, outcome); err != nil {
		return err
	}
	return n.Vault.AppendToLedger(ctx, n.Seat, line)
}

// causeBeforeRefusalLine is nil for an outcome that is not a refusal, and for a
// refusal whose story already has a cause; otherwise it names the cause from the
// kind, or says the kind has none.
func (n Next) causeBeforeRefusalLine(ctx context.Context, c *closeOut, report *NextReport, outcome string) error {
	code, refused := LedgerEntry{Outcome: outcome}.Refusal()
	if !refused || c.place != nil {
		return nil
	}
	reason := Reason(code)
	if c.detail.Cause != "" || c.detail.AttemptCauses[c.attempt()] != "" {
		return nil
	}
	if detail, err := n.Tracker.ShowStory(ctx, c.id); err == nil && detail.Cause != "" {
		return nil
	}
	class := c.refusalClass(reason)
	if class == "" {
		return fmt.Errorf("the refusal kind %q has no cause class (refusalCauses), so its line has no cause and is not written: name it with %s", code, CauseLine(c.id))
	}
	if err := n.nameCauseFromKind(ctx, c, report, reason, class); err != nil {
		return fmt.Errorf("the cause of the refusal %q could not be named %s, so its line is not written: %v", code, class, err)
	}
	return nil
}
