package agent

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeCodebuddyCLI stages an executable that prints the given stream-json
// lines and exits, so the tool-policy paths can be driven without a real CLI.
func fakeCodebuddyCLI(t *testing.T, lines ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "codebuddy")
	script := "#!/bin/sh\ncat <<'EOF'\n" + strings.Join(lines, "\n") + "\nEOF\n"
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func runFakeCodebuddy(t *testing.T, whitelist []string, lines ...string) Result {
	t.Helper()
	return runFakeCodebuddyWithOptions(t, whitelist, ExecOptions{}, lines...)
}

func runFakeCodebuddyWithOptions(t *testing.T, whitelist []string, opts ExecOptions, lines ...string) Result {
	t.Helper()
	backend := &codebuddyBackend{
		cfg: Config{
			ExecutablePath: fakeCodebuddyCLI(t, lines...),
			Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
		},
		provider:      "codebuddy",
		toolWhitelist: whitelist,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	opts.Cwd = t.TempDir()
	session, err := backend.Execute(ctx, "hi", opts)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	for range session.Messages {
	}
	return <-session.Result
}

// A whitelisted provider must not run when the catalog it advertises differs
// from the whitelist in any direction. Each case terminates before task work
// with the mismatch named in the error.
func TestCodebuddyFailsRunWhenAdvertisedToolsViolateWhitelist(t *testing.T) {
	resultLine := `{"type":"result","subtype":"success","result":"done","session_id":"s"}`
	tests := []struct {
		name    string
		init    string
		wantErr string
	}{
		{
			name:    "unknown plugin tool",
			init:    `{"type":"system","subtype":"init","tools":["Bash","MessageColleague"]}`,
			wantErr: "unknown=[MessageColleague]",
		},
		{
			name:    "duplicate",
			init:    `{"type":"system","subtype":"init","tools":["Bash","Bash"]}`,
			wantErr: "duplicates=[Bash]",
		},
		{
			name:    "missing whitelisted tool",
			init:    `{"type":"system","subtype":"init","tools":["Bash"]}`,
			wantErr: "missing=[Read]",
		},
		{
			name:    "init without a tool list",
			init:    `{"type":"system","subtype":"init"}`,
			wantErr: "empty tool list",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := runFakeCodebuddy(t, []string{"Bash", "Read"}, tt.init, resultLine)
			if result.Status != "failed" {
				t.Fatalf("status = %q, want failed", result.Status)
			}
			if !strings.Contains(result.Error, tt.wantErr) {
				t.Fatalf("error = %q, want it to contain %q", result.Error, tt.wantErr)
			}
		})
	}
}

func TestCodebuddyFailsRunWhenToolUseLeavesWhitelist(t *testing.T) {
	result := runFakeCodebuddy(t, []string{"Bash", "Read"},
		`{"type":"system","subtype":"init","tools":["Bash","Read"]}`,
		`{"type":"assistant","session_id":"s","message":{"content":[{"type":"tool_use","name":"MessageColleague","id":"tool-1","input":{}}]}}`,
		`{"type":"result","subtype":"success","result":"done","session_id":"s"}`,
	)
	if result.Status != "failed" {
		t.Fatalf("status = %q, want failed", result.Status)
	}
	if !strings.Contains(result.Error, "outside the runtime whitelist: MessageColleague") {
		t.Fatalf("error = %q, want the offending tool named", result.Error)
	}
}

func TestCodebuddyFailsRunWhenToolUsePrecedesToolList(t *testing.T) {
	result := runFakeCodebuddy(t, []string{"Bash", "Read"},
		`{"type":"assistant","session_id":"s","message":{"content":[{"type":"tool_use","name":"Bash","id":"tool-1","input":{}}]}}`,
		`{"type":"result","subtype":"success","result":"done","session_id":"s"}`,
	)
	if result.Status != "failed" {
		t.Fatalf("status = %q, want failed", result.Status)
	}
	if !strings.Contains(result.Error, "before advertising its tool list") {
		t.Fatalf("error = %q, want the missing-list diagnostic", result.Error)
	}
}

func TestCodebuddyAcceptsExactToolSet(t *testing.T) {
	result := runFakeCodebuddy(t, []string{"Bash", "Read"},
		`{"type":"system","subtype":"init","tools":["Read","Bash"]}`,
		`{"type":"result","subtype":"success","result":"done","session_id":"s"}`,
	)
	if result.Status != "completed" {
		t.Fatalf("status = %q, error = %q", result.Status, result.Error)
	}
}

// A resume turn launches a fresh CLI process, so its advertised tool list must
// be re-validated before its first tool runs, exactly like a first turn.
func TestCodebuddyValidatesToolListOnResume(t *testing.T) {
	result := runFakeCodebuddyWithOptions(t, []string{"Bash", "Read"},
		ExecOptions{ResumeSessionID: "previous-session"},
		`{"type":"system","subtype":"init","tools":["Bash","Read","MessageColleague"]}`,
		`{"type":"result","subtype":"success","result":"done","session_id":"previous-session"}`,
	)
	if result.Status != "failed" {
		t.Fatalf("status = %q, want failed", result.Status)
	}
	if !strings.Contains(result.Error, "unknown=[MessageColleague]") {
		t.Fatalf("error = %q, want the resume turn to reject the unknown tool", result.Error)
	}
}
