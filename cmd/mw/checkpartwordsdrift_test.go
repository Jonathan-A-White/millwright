package main

import (
	"os"
	"strings"
	"testing"
)

// The help of mw check and docs/dispatch-gates.md both say which parts are run by a
// process of its own: since mw-gq6.1289 and mw-gq6.1331 that is also a slot part
// that outruns a call or has no figure on the host, not only a part that takes no
// slot. Each says so by naming the two stories (mw-bi1z0lj).
func TestTheWordsOnAPartRunByAProcessOfItsOwnNameTheSlotPartsToo(t *testing.T) {
	doc, err := os.ReadFile("../../docs/dispatch-gates.md")
	if err != nil {
		t.Fatal(err)
	}
	words := map[string]string{
		"mw check --help":        newCheckCmd().Long,
		"docs/dispatch-gates.md": string(doc),
	}
	for where, text := range words {
		for _, story := range []string{"mw-gq6.1289", "mw-gq6.1331"} {
			if !strings.Contains(text, story) {
				t.Errorf("%s does not name %s", where, story)
			}
		}
	}
}
