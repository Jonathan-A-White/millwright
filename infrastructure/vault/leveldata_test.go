package vault_test

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/infrastructure/vault"
)

// mw-gq6.1957: a rig's level_data is a list of { from, to } tables.
func TestARigsFileListsTheDataToBringLevel(t *testing.T) {
	want := []domain.LevelPair{
		{From: "laptop:/home/jwhite/lampas/data/lxx/morpheus/", To: "~/.lampas-lxx-sources/data/lxx/morpheus/"},
		{From: "laptop:/home/jwhite/lampas/data/raw/", To: "~/.lampas-lxx-sources/data/raw/"},
	}
	dir := aVault(t)
	writeRigFile(t, dir, "lampas", `union_merge_files = ["ATTRIBUTION.md"]
level_data = [
  { from = "laptop:/home/jwhite/lampas/data/lxx/morpheus/", to = "~/.lampas-lxx-sources/data/lxx/morpheus/" },  # 14M
  { from = "laptop:/home/jwhite/lampas/data/raw/", to = "~/.lampas-lxx-sources/data/raw/" },
]
`)
	v := vault.New(dir)
	got, err := v.EpicRequirements(context.Background(), "lampas")
	if err != nil {
		t.Fatalf("reading the rig's file: %v", err)
	}
	if !reflect.DeepEqual(got.LevelData, want) {
		t.Errorf("level_data = %+v, want %+v", got.LevelData, want)
	}
	if got.Any() {
		t.Errorf("level_data is no requirement of an epic, but Any() = true")
	}
	landing, unknown, err := v.LandingRequirements(context.Background(), "lampas")
	if err != nil || len(unknown) != 0 || !reflect.DeepEqual(landing.LevelData, want) {
		t.Errorf("a landing read %+v, unknown %v, %v", landing.LevelData, unknown, err)
	}
}

func TestARigWithoutLevelDataHasNone(t *testing.T) {
	dir := aVault(t)
	writeRigFile(t, dir, "lampas", `union_merge_files = ["ATTRIBUTION.md"]`+"\n")
	got, err := vault.New(dir).EpicRequirements(context.Background(), "lampas")
	if err != nil || got.LevelData != nil {
		t.Fatalf("expected no level_data and no error, got %+v, %v", got.LevelData, err)
	}
}

func TestAMalformedLevelDataEntryIsAnErrorNamingTheRigAndTheEntry(t *testing.T) {
	for name, entry := range map[string]string{
		"no colon in from": `{ from = "/home/jwhite/lampas/data/raw/", to = "~/raw/" }`,
		"empty to":         `{ from = "laptop:/data/raw/", to = "" }`,
		"no to":            `{ from = "laptop:/data/raw/" }`,
		"not a table":      `"laptop:/data/raw/"`,
		"an unknown key":   `{ from = "laptop:/a/", to = "~/a/", delete = "yes" }`,
	} {
		t.Run(name, func(t *testing.T) {
			dir := aVault(t)
			writeRigFile(t, dir, "lampas", "level_data = [\n  "+entry+",\n]\n")
			_, err := vault.New(dir).EpicRequirements(context.Background(), "lampas")
			if err == nil || !strings.Contains(err.Error(), "lampas") || !strings.Contains(err.Error(), "level_data") || !strings.Contains(err.Error(), "entry 1") {
				t.Fatalf("expected an error naming the rig, level_data and the entry, got %v", err)
			}
		})
	}
}
