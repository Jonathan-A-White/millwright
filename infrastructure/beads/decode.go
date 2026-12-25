package beads

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/domain"
)

// bead is as much of one bead as the factory reads. bd prints many more fields;
// the ones left out here are ignored.
type bead struct {
	ID               string            `json:"id"`
	Title            string            `json:"title"`
	Description      string            `json:"description"`
	Acceptance       string            `json:"acceptance_criteria"`
	Status           string            `json:"status"`
	Type             string            `json:"issue_type"`
	Assignee         string            `json:"assignee"`
	Labels           []string          `json:"labels"`
	EstimatedMinutes int               `json:"estimated_minutes"`
	CreatedAt        string            `json:"created_at"`
	StartedAt        string            `json:"started_at"`
	UpdatedAt        string            `json:"updated_at"`
	ClosedAt         string            `json:"closed_at"`
	CloseReason      string            `json:"close_reason"`
	LeaseExpiresAt   string            `json:"lease_expires_at"`
	Priority         *int              `json:"priority"`
	Metadata         map[string]any    `json:"metadata"`
	Parent           string            `json:"parent"`
	Dependencies     []json.RawMessage `json:"dependencies"`
	CommentCount     int               `json:"comment_count"`
	// BlockedBy is the ids `bd blocked` says a row still waits on; no other
	// listing prints it.
	BlockedBy []string `json:"blocked_by"`
}

// linked is a bead's dependency as `bd show` prints it: the whole linked bead,
// with the kind of link alongside. `bd ready` prints edges instead, which carry
// none of these fields and so decode to nothing useful.
type linked struct {
	ID       string          `json:"id"`
	Type     string          `json:"issue_type"`
	Kind     string          `json:"dependency_type"`
	Status   string          `json:"status"`
	Metadata json.RawMessage `json:"metadata"`
}

// edge is a bead's dependency as `bd list` and `bd ready` print it: the two
// ends and the kind of link, and none of the linked bead's own fields. It is
// the other of the two shapes bd prints under "dependencies".
type edge struct {
	Issue     string `json:"issue_id"`
	DependsOn string `json:"depends_on_id"`
	Kind      string `json:"type"`
}

// edges is the bead's dependencies read as edges, ignoring the ones printed in
// the other shape.
func (b bead) edges() []edge {
	found := make([]edge, 0, len(b.Dependencies))
	for _, raw := range b.Dependencies {
		var e edge
		if err := json.Unmarshal(raw, &e); err != nil {
			continue
		}
		if e.Issue == "" || e.DependsOn == "" {
			continue
		}
		found = append(found, e)
	}
	return found
}

// needs is the ids of the beads this one waits on, read from whichever of the
// two shapes bd printed its dependencies in: whole linked beads, as `bd show`
// prints them, or edges, as `bd list` and `bd ready` do. Only a blocking link
// (blockingKinds) is a wait: the link to the parent epic, a relates-to and a
// discovered-from are not (mw-gq6.578). Neither shape carries what waits on
// this bead, so what comes back is what this bead is blocked by. The two shapes share no
// field names, so one of them decoding to nothing is how they are told apart.
//
// A wait on a bead that is already closed is not a wait: the whole linked bead
// carries its status, so `bd show` says which of them are done, and a story
// listed as blocked by work that is finished reads as blocked when it is not.
// An edge carries no status, so a listing printed that way cannot narrow its
// waits and does not pretend to.
func (b bead) needs() []string {
	var on []string
	seen := map[string]bool{}
	add := func(id string) {
		if id == "" || id == b.Parent || seen[id] {
			return
		}
		seen[id] = true
		on = append(on, id)
	}

	for _, raw := range b.Dependencies {
		var e edge
		if json.Unmarshal(raw, &e) == nil && e.Issue == b.ID && e.DependsOn != "" {
			if slices.Contains(blockingKinds, e.Kind) {
				add(e.DependsOn)
			}
			continue
		}
		var link linked
		if json.Unmarshal(raw, &link) == nil && link.ID != "" && slices.Contains(blockingKinds, link.Kind) &&
			link.Status != StatusClosed {
			add(link.ID)
		}
	}
	return on
}

// pathMetadata is the bead's metadata narrowed to the string values a Path can
// be read from.
func (b bead) pathMetadata() map[string]string {
	metadata := make(map[string]string, len(b.Metadata))
	for key, value := range b.Metadata {
		if text, ok := value.(string); ok {
			metadata[key] = text
		}
	}
	return metadata
}

// attempts is how many sessions were started for this bead, as its metadata
// says. bd stores a number it is given as a number, and a story edited by hand
// may hold the count as text, so both are read; anything else is no attempts.
func (b bead) attempts() int { return b.count(application.AttemptsField) }

// count reads a number kept in the bead's metadata the way attempts does.
func (b bead) count(field string) int {
	switch value := b.Metadata[field].(type) {
	case float64:
		return int(value)
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(value)); err == nil {
			return n
		}
	}
	return 0
}

// text reads a string kept in the bead's metadata; anything else is empty.
func (b bead) text(field string) string {
	text, _ := b.Metadata[field].(string)
	return strings.TrimSpace(text)
}

// flag reads a switch kept in the bead's metadata: true when it holds "true",
// whether bd hands it back as that text or as a JSON boolean.
func (b bead) flag(field string) bool {
	if value, ok := b.Metadata[field].(bool); ok {
		return value
	}
	return b.text(field) == "true"
}

// rankText reads a number kept in the bead's metadata as the text it was
// written as: bd hands back a value set as 1.5 as a number, not as "1.5".
func (b bead) rankText(field string) string {
	if value, ok := b.Metadata[field].(float64); ok {
		return strconv.FormatFloat(value, 'g', -1, 64)
	}
	return b.text(field)
}

// exhausted is whether mw dispatch has marked this bead as having used up its
// attempts: the mark holds the count it was said at, and is empty once cleared.
func (b bead) exhausted() bool {
	switch value := b.Metadata[application.AttemptsExhaustedField].(type) {
	case float64:
		return true
	case string:
		return strings.TrimSpace(value) != ""
	}
	return false
}

// parentLink is the copy of this bead's parent bd embeds in a shown bead: the
// parent's own type and the default Path read from its metadata. It reports
// whether that copy was there.
func (b bead) parentLink() (kind string, path domain.Path, found bool) {
	if b.Parent == "" {
		return "", domain.Path{}, false
	}
	for _, raw := range b.Dependencies {
		var link linked
		if err := json.Unmarshal(raw, &link); err != nil {
			continue
		}
		if link.ID != b.Parent || link.Kind != "parent-child" {
			continue
		}
		var metadata map[string]any
		if err := json.Unmarshal(link.Metadata, &metadata); err != nil {
			continue
		}
		return link.Type, domain.PathFromMetadata(bead{Metadata: metadata}.pathMetadata()), true
	}
	return "", domain.Path{}, false
}

// parentPath is the default Path of this bead's parent, read from the copy of
// the parent bd embeds in a shown bead. It reports whether that copy was there.
func (b bead) parentPath() (domain.Path, bool) {
	_, path, found := b.parentLink()
	return path, found
}

// priority is the bead's priority, 0 being the most urgent. bd always prints
// one, but a bead that printed none is not more urgent than the rest for it.
func (b bead) priority() int {
	if b.Priority == nil {
		return application.DefaultPriority
	}
	return *b.Priority
}

// created is when bd says the bead was filed, or the zero time when it says
// nothing or something that is not a time.
func (b bead) created() time.Time {
	filed, err := time.Parse(time.RFC3339, b.CreatedAt)
	if err != nil {
		return time.Time{}
	}
	return filed
}

// started is when bd says the bead was claimed, or the zero time when it says
// nothing or something that is not a time.
func (b bead) started() time.Time {
	claimed, err := time.Parse(time.RFC3339, b.StartedAt)
	if err != nil {
		return time.Time{}
	}
	return claimed
}

// claimedAt is when a dispatch recorded the latest claim of this bead, or the
// zero time when none did or what is there is not a time.
func (b bead) claimedAt() time.Time {
	text, _ := b.Metadata[application.ClaimedAtField].(string)
	at, err := time.Parse(time.RFC3339, strings.TrimSpace(text))
	if err != nil {
		return time.Time{}
	}
	return at
}

// sentBackAt is when mw next recorded sending this bead's branch back, or the
// zero time when it never did or what is there is not a time.
func (b bead) sentBackAt() time.Time {
	at, err := time.Parse(time.RFC3339, b.text(application.SentBackAtField))
	if err != nil {
		return time.Time{}
	}
	return at
}

// closingOut is the mark a running close-out left on this bead, or the zero
// mark when there is none or what is there cannot be read.
func (b bead) closingOut() application.ClosingOut {
	mark, _ := application.ParseClosingOut(b.text(application.ClosingOutField))
	return mark
}

// queuedAt is when mw next recorded queueing this bead for batch landing, or
// the zero time when it never did or what is there is not a time.
func (b bead) queuedAt() time.Time {
	at, err := time.Parse(time.RFC3339, b.text(application.QueuedAtField))
	if err != nil {
		return time.Time{}
	}
	return at
}

// updated is when bd says the bead was last changed, or the zero time when it
// says nothing or something that is not a time.
func (b bead) updated() time.Time {
	changed, err := time.Parse(time.RFC3339, b.UpdatedAt)
	if err != nil {
		return time.Time{}
	}
	return changed
}

// closedAt is when bd says the bead was closed, or the zero time when it says
// nothing or something that is not a time — including a bead that is not
// closed at all, which bd never stamps.
func (b bead) closedAt() time.Time {
	closed, err := time.Parse(time.RFC3339, b.ClosedAt)
	if err != nil {
		return time.Time{}
	}
	return closed
}

// leaseExpires is when bd says this bead's claim lease runs out, or the zero
// time when it says nothing or something that is not a time — a bead never
// claimed, or a bd too old to print lease_expires_at at all.
func (b bead) leaseExpires() time.Time {
	expires, err := time.Parse(time.RFC3339, b.LeaseExpiresAt)
	if err != nil {
		return time.Time{}
	}
	return expires
}

// detail is this bead as a story of an epic with those defaults.
func (b bead) detail(defaults domain.Path) application.StoryDetail {
	return application.StoryDetail{
		Story: domain.Story{
			ID:        b.ID,
			Title:     b.Title,
			Overrides: domain.PathFromMetadata(b.pathMetadata()),
		},
		Defaults:          defaults,
		EpicID:            b.Parent,
		Status:            b.Status,
		Assignee:          b.Assignee,
		Labels:            append([]string(nil), b.Labels...),
		Description:       b.Description,
		Acceptance:        b.Acceptance,
		AcceptanceAtClaim: b.text(application.AcceptanceAtClaimField),
		EstimateMinutes:   b.EstimatedMinutes,
		Priority:          b.priority(),
		Created:           b.created(),
		Started:           b.started(),
		ClaimedAt:         b.claimedAt(),
		SentBackAt:        b.sentBackAt(),
		QueuedAt:          b.queuedAt(),
		ClosingOut:        b.closingOut(),
		Updated:           b.updated(),
		ClosedAt:          b.closedAt(),
		CloseReason:       b.CloseReason,
		LeaseExpires:      b.leaseExpires(),
		CommentCount:      b.CommentCount,
		TodoRank:          b.rankText(application.TodoRankField),
		TodoDue:           b.text(application.TodoDueField),
		TodoReminded:      b.text(application.TodoRemindedField),
		TodoImportant:     b.flag(application.TodoImportantField),
		TodoSize:          b.text(application.TodoSizeField),
		TodoThen:          b.text(application.TodoThenField),
		TodoRow:           b.text(application.TodoRowField),
		TodoRowWhy:        b.text(application.TodoRowWhyField),
		TodoSlipped:       b.text(application.TodoSlippedField),
		TodoSlippedTold:   b.text(application.TodoSlippedToldField),
		Attempts:          b.attempts(),
		RebaseSends:       b.count(application.RebaseSendsField),
		RebaseBase:        b.text(application.RebaseBaseField),
		FilesChanged:      domain.FileList(b.text(application.FilesChangedField)),
		ConflictFiles:     domain.FileList(b.text(application.ConflictFilesField)),
		BatchConflicts:    b.count(application.BatchConflictsField),
		SmokeExamples:     application.ParseSmokeExamples(b.text(application.SmokeExamplesField)),
		LandedMailed:      b.count(application.LandedMailedField),
		Cause:             b.text(application.CauseField),
		CauseWhy:          b.text(application.CauseWhyField),
		CauseFix:          b.text(application.CauseFixField),
		AttemptCauses:     application.ParseAttemptCauses(b.text(application.AttemptCausesField)),
		RefusalCauses:     application.ParseAttemptCauses(b.text(application.RefusalCausesField)),
		Exhausted:         b.exhausted(),
		AttemptsRefunded:  b.count(application.AttemptsRefundedField),
		Needs:             b.needs(),
		IsEpic:            b.Type == TypeEpic,
		Type:              b.Type,
		// The formula poured for this story, as the dispatch that poured it
		// recorded it. Only the root is known from the story itself; the steps
		// are read from the tracker by whoever needs them.
		Molecule: application.Molecule{RootID: b.pathMetadata()[application.MoleculeField]},
	}
}

// ownBead is this bead — an epic, shown on its own — as a listing of its
// parent's children would report it, with no defaults of its parent's
// overlaid: an epic's own Path is its default one, read as its overrides.
func (b bead) ownBead() application.StoryDetail {
	return b.detail(domain.Path{})
}

// inFiledOrder puts beads in the order they were filed, which is the order the
// tree of an epic reads in: oldest first, and, for beads bd stamped with the
// same second, in id order. bd lists children newest first, and its timestamps
// are whole seconds, so a plan filed in one go arrives both backwards and tied.
func inFiledOrder(beads []bead) []bead {
	sort.SliceStable(beads, func(i, j int) bool {
		if beads[i].CreatedAt != beads[j].CreatedAt {
			return beads[i].CreatedAt < beads[j].CreatedAt
		}
		return lessID(beads[i].ID, beads[j].ID)
	})
	return beads
}

// inSiblingOrder puts the children of one parent in the order they were filed.
// bd numbers children as it files them, so the number is the order, and a host
// whose wall clock stepped back between two creates cannot swap them the way
// created_at can. Children whose ids are not numbered fall back to inFiledOrder.
func inSiblingOrder(beads []bead) []bead {
	sort.SliceStable(beads, func(i, j int) bool {
		if left, right := childNumber(beads[i].ID), childNumber(beads[j].ID); left >= 0 && right >= 0 && left != right {
			return left < right
		}
		if beads[i].CreatedAt != beads[j].CreatedAt {
			return beads[i].CreatedAt < beads[j].CreatedAt
		}
		return lessID(beads[i].ID, beads[j].ID)
	})
	return beads
}

// childNumber is the number after the last dot of a child's id, or -1 when the
// id has none.
func childNumber(id string) int {
	dot := strings.LastIndex(id, ".")
	if dot < 0 {
		return -1
	}
	n, err := strconv.Atoi(id[dot+1:])
	if err != nil {
		return -1
	}
	return n
}

// lessID orders two bead ids the way a person reads them: the parts between the
// dots compare as numbers where both are numbers, so t-a.9 comes before t-a.10
// rather than after it, which is what plain string order would say.
func lessID(a, b string) bool {
	left, right := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(left) && i < len(right); i++ {
		if left[i] == right[i] {
			continue
		}
		ln, lerr := strconv.Atoi(left[i])
		rn, rerr := strconv.Atoi(right[i])
		if lerr == nil && rerr == nil {
			return ln < rn
		}
		return left[i] < right[i]
	}
	return len(left) < len(right)
}

// decodeBeads reads the list of beads `bd --json` printed. bd reports a refusal
// as an object with an "error" key in place of the list, which comes back here
// as that error.
func decodeBeads(printed []byte) ([]bead, error) {
	printed = bytes.TrimSpace(printed)
	if len(printed) == 0 {
		return nil, nil
	}

	if printed[0] == '{' {
		var reported struct {
			Error string `json:"error"`
		}
		if err := json.Unmarshal(printed, &reported); err == nil && reported.Error != "" {
			return nil, errors.New(reported.Error)
		}
	}

	var beads []bead
	if err := json.Unmarshal(printed, &beads); err != nil {
		return nil, fmt.Errorf("%s printed something that is not a list of beads: %w", Program, err)
	}
	return beads, nil
}

// decodeComments reads the list of comments `bd comments --json` printed,
// oldest first. A comment whose time cannot be read has none, and sorts before
// the rest, keeping the place bd printed it in among such comments.
func decodeComments(printed []byte) ([]application.Comment, error) {
	printed = bytes.TrimSpace(printed)
	if len(printed) == 0 {
		return nil, nil
	}
	if printed[0] == '{' {
		var reported struct {
			Error string `json:"error"`
		}
		if err := json.Unmarshal(printed, &reported); err == nil && reported.Error != "" {
			return nil, errors.New(reported.Error)
		}
	}

	var said []struct {
		Author    string `json:"author"`
		Text      string `json:"text"`
		CreatedAt string `json:"created_at"`
	}
	if err := json.Unmarshal(printed, &said); err != nil {
		return nil, fmt.Errorf("%s printed something that is not a list of comments: %w", Program, err)
	}

	comments := make([]application.Comment, 0, len(said))
	for _, one := range said {
		created, _ := time.Parse(time.RFC3339, one.CreatedAt)
		comments = append(comments, application.Comment{Author: one.Author, Created: created, Text: one.Text})
	}
	sort.SliceStable(comments, func(i, j int) bool { return comments[i].Created.Before(comments[j].Created) })
	return comments, nil
}

// decodeCommentsByID reads the comments `bd show --include-comments --json`
// embeds on each bead it prints, keyed by the bead's id and sorted oldest
// first the same way decodeComments sorts a single story's — the batched
// counterpart StoriesComments reads.
func decodeCommentsByID(printed []byte) (map[string][]application.Comment, error) {
	printed = bytes.TrimSpace(printed)
	out := map[string][]application.Comment{}
	if len(printed) == 0 {
		return out, nil
	}

	if printed[0] == '{' {
		var reported struct {
			Error string `json:"error"`
		}
		if err := json.Unmarshal(printed, &reported); err == nil && reported.Error != "" {
			return nil, errors.New(reported.Error)
		}
	}

	var shown []struct {
		ID       string `json:"id"`
		Comments []struct {
			Author    string `json:"author"`
			Text      string `json:"text"`
			CreatedAt string `json:"created_at"`
		} `json:"comments"`
	}
	if err := json.Unmarshal(printed, &shown); err != nil {
		return nil, fmt.Errorf("%s printed something that is not a list of beads: %w", Program, err)
	}

	for _, one := range shown {
		comments := make([]application.Comment, 0, len(one.Comments))
		for _, said := range one.Comments {
			created, _ := time.Parse(time.RFC3339, said.CreatedAt)
			comments = append(comments, application.Comment{Author: said.Author, Created: created, Text: said.Text})
		}
		sort.SliceStable(comments, func(i, j int) bool { return comments[i].Created.Before(comments[j].Created) })
		out[one.ID] = comments
	}
	return out, nil
}
