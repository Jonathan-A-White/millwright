package application

import (
	"fmt"
	"time"
)

// vultrText is what Vultr said of the box at the last check, in a phrase.
func (b CloudBox) vultrText() string {
	if b.Vultr == "" {
		return "Vultr's status of it is not known"
	}
	return "Vultr says " + b.Vultr
}

// CloudMakeAlarm is one alarm the book holds of a box, for DAMPERS and the quiet
// alarm: Box names it, Text says it, Identity keeps one alarm one line.
type CloudMakeAlarm struct {
	Box, Key, Text, Identity string
}

func (a CloudMakeAlarm) damper() DamperAlarm {
	return DamperAlarm{Principle: DamperCloudMake, Text: a.Text, Identity: a.Identity}
}

// MakeAlarms are the alarms of the boxes the book holds, oldest first: a box being
// made for longer than the plan's MakeSlowLimit, with Vultr's word and the step
// that ends it (mw cloud down <box>), and a box Vultr has reported locked for
// longer than CloudLockedLimit, making or not, with the instance id to open a
// Vultr ticket for; and a box that failed its own check (mw-gq6.1172), with
// what it found and the same step.
func (s CloudState) MakeAlarms(plan CloudPlan, now time.Time) []CloudMakeAlarm {
	var alarms []CloudMakeAlarm
	for _, box := range s.Boxes {
		if box.Making && now.Sub(box.Up) >= plan.MakeSlowLimit() {
			alarms = append(alarms, CloudMakeAlarm{Box: box.Name, Key: "cloud:" + box.Name, Identity: "cloud make " + box.Name,
				Text: fmt.Sprintf("%s has been made for %s and the make has not finished; %s; to give it up: mw cloud down %s",
					box.Name, Clock(now.Sub(box.Up)), box.vultrText(), box.Name)})
		}
		if !box.LockedSince.IsZero() && now.Sub(box.LockedSince) >= CloudLockedLimit {
			id := box.VultrID
			if id == "" {
				id = "(id not known)"
			}
			alarms = append(alarms, CloudMakeAlarm{Box: box.Name, Key: "cloud.locked:" + box.Name, Identity: "cloud locked " + box.Name,
				Text: fmt.Sprintf("%s has been locked at Vultr for %s (instance %s): open a Vultr ticket for instance %s, then mw cloud down %s",
					box.Name, Clock(now.Sub(box.LockedSince)), id, id, box.Name)})
		}
		if !box.Making && !box.Restoring && box.CheckFault != "" {
			alarms = append(alarms, CloudMakeAlarm{Box: box.Name, Key: "cloud.check:" + box.Name, Identity: "cloud check " + box.Name,
				Text: fmt.Sprintf("%s failed its own check and takes no story, billed all the while (%s); to destroy it: mw cloud down %s",
					box.Name, box.CheckFault, box.Name)})
		}
	}
	return alarms
}
