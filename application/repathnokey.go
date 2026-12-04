package application

import (
	"context"
	"fmt"
	"strings"

	"github.com/Jonathan-A-White/millwright/domain"
)

// noGristKeyGate is the name of the gate (DispatchGates) at which a host passes a
// ready story over for want of a grist test key.
const noGristKeyGate = "no-grist-key"

// hostsWithNoGristKey reads every host's passed note (HostPassedKey) for the
// stories it passed at the no-grist-key gate: host to the set of story ids. It is
// the state the starved alarm and mw status read to say a host has no grist test
// key, so repath adds no probe of its own (mw-gq6.1776). Only a host that keeps
// notes by prefix, and only a tick whose own host holds the key, reads any: a
// move to host=auto is for a host that can take the story.
func (d Dispatch) hostsWithNoGristKey(ctx context.Context, report *DispatchReport) map[string]map[string]bool {
	if d.HasGristTestKey != nil && !d.HasGristTestKey() {
		return nil
	}
	return d.hostsThatPassedAt(ctx, noGristKeyGate, "which hosts have no grist test key", report)
}

// hostsThatPassedAt reads every host's passed note (HostPassedKey) for the
// stories it passed at gate: host to the set of story ids. what names the
// question for the note a read that fails leaves.
func (d Dispatch) hostsThatPassedAt(ctx context.Context, gate, what string, report *DispatchReport) map[string]map[string]bool {
	notes, ok := d.Memory.(DamperNotes)
	if !ok {
		return nil
	}
	kept, err := notes.NotesWithPrefix(ctx, "host.")
	if err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("%s could not be read, so no story was re-pathed for it: %v", what, err))
		return nil
	}
	book := readBoxBook(ctx, d.CloudBook, d.CloudPlan)
	var none map[string]map[string]bool
	for key, value := range kept {
		host, found := strings.CutPrefix(key, "host.")
		if !found {
			continue
		}
		if host, found = strings.CutSuffix(host, ".passed"); !found || host == "" || book.older(host, lastSyncOf(kept[LastSyncKey(host)])) {
			continue
		}
		for _, p := range ParseHostPassed(value) {
			if p.Gate != gate {
				continue
			}
			if none == nil {
				none = map[string]map[string]bool{}
			}
			if none[host] == nil {
				none[host] = map[string]bool{}
			}
			none[host][p.Story] = true
		}
	}
	return none
}

// noGristKeyWhy is why a story pinned to host is moved to host=auto for want of a
// grist test key, or empty when it is not: the story needs the key, host noted
// that it passed the story over at the no-grist-key gate, and this host, which
// holds the key, passes the gates the story would meet here.
func (d Dispatch) noGristKeyWhy(ctx context.Context, host string, detail StoryDetail, path domain.Path, none map[string]map[string]bool, noRoom string, network *NetworkReading, report *DispatchReport) string {
	if !none[host][detail.Story.ID] || !needsGristTestKey(detail) {
		return ""
	}
	if d.cannotTakeInstead(ctx, host, detail, path, noRoom, network, report) != "" {
		return ""
	}
	return fmt.Sprintf("%s has no grist test key (grist_test_key_file in its config file) and the story needs one, while %s has one", host, d.Host)
}
