package application

import (
	"context"
	"fmt"
	"strings"

	"github.com/Jonathan-A-White/millwright/domain"
)

// laptopOnlyTerm is the first of the rig's laptop_only_terms that the story's
// acceptance or description names, whatever its case; empty for none.
func laptopOnlyTerm(terms []string, acceptance, description string) string {
	text := strings.ToLower(acceptance + "\n" + description)
	for _, term := range terms {
		if term = strings.TrimSpace(term); term != "" && strings.Contains(text, strings.ToLower(term)) {
			return term
		}
	}
	return ""
}

// laptopOnlyRefusal is the refusal of a path that leaves a story host=auto, or
// pinned with no host_why (which dispatch moves to auto), when its acceptance or
// description names one of its rig's laptop_only_terms: a cloud host lacks
// data/raw and the Morpheus cache, so both lampas stories of mw-gq6.1877 came back
// unmet-criterion. Nil for none. A rig that cannot be read, or names no terms,
// refuses nothing. now is the story as the write would leave it.
func laptopOnlyRefusal(ctx context.Context, rules EpicRules, id string, now domain.Path, acceptance, description string) error {
	if rules == nil || strings.TrimSpace(now.Rig) == "" {
		return nil
	}
	required, err := rules.EpicRequirements(ctx, now.Rig)
	if err != nil || len(required.LaptopOnlyTerms) == 0 {
		return nil
	}
	term := laptopOnlyTerm(required.LaptopOnlyTerms, acceptance, description)
	if term == "" {
		return nil
	}
	switch {
	case now.Host == "" || now.Host == domain.HostAuto:
		return fmt.Errorf("the story %s names %s (the rig %s lists it in laptop_only_terms), which needs data and a cache only the Laptop has, and the path would leave it host=auto, "+
			"where a cloud host takes it and cannot meet it: nothing was written; pin it with its reason: mw path set %s host=laptop host_why=\"<why>\"",
			id, term, now.Rig, id)
	case PinWhy(now, required) == "":
		return fmt.Errorf("the story %s names %s (the rig %s lists it in laptop_only_terms) and is pinned to host=%s with no host_why, which dispatch moves to host=auto: nothing was written; "+
			"give the reason too: mw path set %s host=%s host_why=\"<why>\"", id, term, now.Rig, now.Host, id, now.Host)
	}
	return nil
}
