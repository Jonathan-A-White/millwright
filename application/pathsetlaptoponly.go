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
	pin := func(host string) string { return fmt.Sprintf("mw path set %s host=%s host_why=\"<why>\"", id, host) }
	if why := laptopOnlyWhy(ctx, rules, "the story "+id, now, acceptance, description, pin); why != "" {
		return fmt.Errorf("%s", why)
	}
	return nil
}

// laptopOnlyWhy is the words of laptopOnlyRefusal, empty for none, of the story
// named by who ("story mw-x.1"); mw file says them of each story of a plan
// (mw-gq6.1879). pin is how to say the remedy for a host: the command, or the
// plan's keys.
func laptopOnlyWhy(ctx context.Context, rules EpicRules, who string, now domain.Path, acceptance, description string, pin func(host string) string) string {
	if rules == nil || strings.TrimSpace(now.Rig) == "" {
		return ""
	}
	required, err := rules.EpicRequirements(ctx, now.Rig)
	if err != nil || len(required.LaptopOnlyTerms) == 0 {
		return ""
	}
	term := laptopOnlyTerm(required.LaptopOnlyTerms, acceptance, description)
	if term == "" {
		return ""
	}
	switch {
	case now.Host == "" || now.Host == domain.HostAuto:
		return fmt.Sprintf("%s names %s (the rig %s lists it in laptop_only_terms), which needs data and a cache only the Laptop has, and the path would leave it host=auto, "+
			"where a cloud host takes it and cannot meet it: nothing was written; pin it with its reason: %s",
			who, term, now.Rig, pin("laptop"))
	case PinWhy(now, required) == "":
		return fmt.Sprintf("%s names %s (the rig %s lists it in laptop_only_terms) and is pinned to host=%s with no host_why, which dispatch moves to host=auto: nothing was written; "+
			"give the reason too: %s", who, term, now.Rig, now.Host, pin(now.Host))
	}
	return ""
}

// validateLaptopOnly says, naming the story key, each story of the plan that
// would be filed host=auto, or pinned with no host_why, while naming one of its
// rig's laptop_only_terms, as mw path set refuses it (mw-gq6.1879). The host a
// plan's story would be filed with is its own, or the epic's.
func (f File) validateLaptopOnly(ctx context.Context, plan domain.Plan) []string {
	var reasons []string
	for _, story := range plan.Stories {
		path, err := story.PathFrom(plan.Epic.Defaults)
		if err != nil {
			continue
		}
		pin := func(host string) string { return fmt.Sprintf("give it host=%s host_why=\"<why>\" in the plan", host) }
		if why := laptopOnlyWhy(ctx, f.Rules, "the story "+story.Key, path, story.Acceptance, story.Description, pin); why != "" {
			reasons = append(reasons, why)
		}
	}
	return reasons
}

// checkLaptopOnly refuses the release of any of these held stories that is host=auto
// (or pinned with no host_why, which dispatch moves to auto) and names one of its
// rig's laptop_only_terms, as mw path set refuses to write such a path: a story
// set auto before the key existed would otherwise go to a cloud host that cannot
// meet it (mw-gq6.1880). There is no override: pin it with its why. Nothing has
// been released when it refuses.
func (r Release) checkLaptopOnly(ctx context.Context, stories []StoryDetail) error {
	var refusals []string
	for _, story := range stories {
		if err := laptopOnlyRefusal(ctx, r.Rules, story.Story.ID, story.Merged(), story.Acceptance, story.Description); err != nil {
			refusals = append(refusals, err.Error())
		}
	}
	if len(refusals) == 0 {
		return nil
	}
	return fmt.Errorf("releasing refused, nothing released: %s", strings.Join(refusals, "\n"))
}
