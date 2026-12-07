package claude

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// aClaude writes a stand-in claude that records its arguments and the token it
// was given, and prints a stream.
func aClaude(t *testing.T, body string) (program, record string) {
	t.Helper()
	dir := t.TempDir()
	program = filepath.Join(dir, "claude")
	record = filepath.Join(dir, "record")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + record + "\nprintf 'token=%s\\n' \"$CLAUDE_CODE_OAUTH_TOKEN\" >> " + record + "\n" + body
	if err := os.WriteFile(program, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return program, record
}

func TestUsageEventsRunsClaudeHeadlessWithTheTokenInTheEnvironmentOnly(t *testing.T) {
	program, record := aClaude(t, "echo '{\"type\":\"rate_limit_event\"}'\n")
	envFile := filepath.Join(t.TempDir(), "claude.env")
	const token = "sk-ant-oat01-FILETOKEN"
	if err := os.WriteFile(envFile, []byte("export CLAUDE_CODE_OAUTH_TOKEN="+token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e := UsageEvents{program: program, claudeEnvFile: envFile}
	got, err := e.Stream(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "rate_limit_event") {
		t.Errorf("stream = %q", got)
	}
	raw, _ := os.ReadFile(record)
	seen := string(raw)
	for _, want := range []string{"stream-json", "--verbose", "-p", "token=" + token} {
		if !strings.Contains(seen, want) {
			t.Errorf("claude was run with %q, want %q in it", seen, want)
		}
	}
	args := seen[:strings.Index(seen, "token=")]
	if strings.Contains(args, token) {
		t.Errorf("the token is in the arguments: %q", args)
	}
}

func TestUsageEventsErrorNeverHoldsTheToken(t *testing.T) {
	program, _ := aClaude(t, "echo 'Invalid API key' >&2\nexit 1\n")
	envFile := filepath.Join(t.TempDir(), "claude.env")
	const token = "sk-ant-oat01-FILETOKEN"
	os.WriteFile(envFile, []byte("CLAUDE_CODE_OAUTH_TOKEN="+token+"\n"), 0o600)
	_, err := UsageEvents{program: program, claudeEnvFile: envFile}.Stream(context.Background(), t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "Invalid API key") || strings.Contains(err.Error(), token) {
		t.Errorf("err = %v, want claude's words and no token", err)
	}
}
