package main

import (
	"context"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/apartproc"
	"github.com/spf13/cobra"
)

func testNightlyHosts(t *testing.T) sshNightlyHosts {
	t.Helper()
	apart := func(label string) *apartproc.Processes {
		return &apartproc.Processes{Dir: t.TempDir(), Program: "unused", Scope: noScopeRun(t), Poll: 20 * time.Millisecond, Label: label}
	}
	h := newSSHNightlyHosts("desktop", apart(""), apart("the timing run of "))
	h.hosts.reach = func(context.Context) (map[string]string, map[string]string, error) {
		return map[string]string{"desktop": "ssh desktop", "cloud2": "ssh mw@cloud2", "cloud14": "ssh mw@cloud14"}, nil, nil
	}
	return h
}

func TestTheNightlyHostBookAsksForRoomAndRunsTheSuiteAndTheTimingRunOnTheHost(t *testing.T) {
	log := aBookOfHostsOverSSH(t)
	h := testNightlyHosts(t)
	rooms, err := h.Rooms(context.Background(), "lampas")
	if err != nil || len(rooms) != 2 {
		t.Fatalf("expected the two other hosts asked, got %+v %v", rooms, err)
	}
	if err := h.Run(context.Background(), "cloud14", application.NightlySuiteKind, "lampas"); err != nil {
		t.Fatal(err)
	}
	if err := h.Run(context.Background(), "cloud14", application.NightlyTimingKind, "lampas"); err != nil {
		t.Fatal(err)
	}
	calls, _ := os.ReadFile(log)
	for _, want := range []string{
		"mw@cloud14 bash -lc 'MW_HAND_ON=read mw suite '\\''lampas'\\'' --file'",
		"mw@cloud14 bash -lc 'MW_HAND_ON=read mw timing '\\''lampas'\\'''",
	} {
		if !strings.Contains(string(calls), want) {
			t.Errorf("expected %q run over ssh, got %q", want, calls)
		}
	}
	if err := h.Run(context.Background(), "cloud99", application.NightlySuiteKind, "lampas"); err == nil || !strings.Contains(err.Error(), "no way to reach cloud99") {
		t.Fatalf("expected a host that is not in the book refused, got %v", err)
	}
	if err := h.Run(context.Background(), "cloud14", "todo", "lampas"); err == nil {
		t.Fatal("expected a kind of run it does not know refused")
	}
}

// mw-gq6.2153: the follower writes the ask on the host of a run over ssh, and the
// run there reads it only when the follower began it.
func TestTheNightlyHostBookAsksARunOnAHostToHandItselfOn(t *testing.T) {
	log := aBookOfHostsOverSSH(t)
	h := testNightlyHosts(t)
	for _, kind := range []string{application.NightlySuiteKind, application.NightlyTimingKind, application.NightlyShadowKind} {
		if err := h.AskHandOn(context.Background(), "cloud14", kind, "lampas"); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.DropHandOn(context.Background(), "cloud14", application.NightlySuiteKind, "lampas"); err != nil {
		t.Fatal(err)
	}
	calls, _ := os.ReadFile(log)
	for _, want := range []string{
		"mw@cloud14 bash -lc 'mw suite '\\''lampas'\\'' --hand-on '\\''ask'\\'''",
		"mw@cloud14 bash -lc 'mw timing '\\''lampas'\\'' --hand-on '\\''ask'\\'''",
		"mw@cloud14 bash -lc 'mw suite '\\''lampas'\\'' --shadow-hand-on '\\''ask'\\'''",
		"mw@cloud14 bash -lc 'mw suite '\\''lampas'\\'' --hand-on '\\''drop'\\'''",
	} {
		if !strings.Contains(string(calls), want) {
			t.Errorf("expected %q run over ssh, got %q", want, calls)
		}
	}
}

func TestMwSuiteAndTimingHandOnWriteTheAskOnlyAHandedRunReads(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	run := func(cmd *cobra.Command, args ...string) error {
		cmd.SetOut(io.Discard)
		cmd.SetErr(io.Discard)
		cmd.SetArgs(args)
		return cmd.Execute()
	}
	for _, c := range []struct {
		cmd        func() *cobra.Command
		flag, kind string
	}{
		{newSuiteCmd, "--hand-on", application.NightlySuiteKind},
		{newSuiteCmd, "--shadow-hand-on", shadowStateKind},
		{newTimingCmd, "--hand-on", application.NightlyTimingKind},
	} {
		asks := runHandOns(home, c.kind)
		for _, step := range []struct {
			word  string
			asked bool
		}{{"ask", true}, {"drop", false}} {
			if err := run(c.cmd(), "lampas", c.flag, step.word); err != nil {
				t.Fatal(err)
			}
			if got := asks.Asked(context.Background(), "lampas"); got != step.asked {
				t.Fatalf("after %s %s of the %s run expected asked=%v, got %v", c.flag, step.word, c.kind, step.asked, got)
			}
		}
		if err := run(c.cmd(), "lampas", c.flag, "now"); err == nil {
			t.Errorf("expected %s now refused", c.flag)
		}
	}

	t.Setenv(application.HandOnEnv, "")
	if got := askedHandOn(application.NightlySuiteKind); got != nil {
		t.Fatalf("expected a run nobody handed here to read no ask, got %v", got)
	}
	t.Setenv(application.HandOnEnv, application.HandOnRead)
	if got := askedHandOn(application.NightlySuiteKind); got == nil {
		t.Fatal("expected a run the follower began here to read the ask")
	}
	if said, there := os.LookupEnv(application.HandOnEnv); there {
		t.Fatalf("expected the variable taken out of the environment, got %q", said)
	}
}
