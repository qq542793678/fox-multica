package agent

import (
	"bytes"
	"context"
	"encoding/json"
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
	return runCodebuddyExecutable(t, whitelist, opts, fakeCodebuddyCLI(t, lines...))
}

func runCodebuddyExecutable(t *testing.T, whitelist []string, opts ExecOptions, executable string) Result {
	t.Helper()
	backend := &codebuddyBackend{
		cfg: Config{
			ExecutablePath: executable,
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

// fakeCodebuddyCLICapturingControl stages a CLI that emits the given events,
// then waits for the backend's control_response and writes it to a capture
// file before reporting success. This drives the permission bridge end to end
// instead of calling the handler directly.
func fakeCodebuddyCLICapturingControl(t *testing.T, lines ...string) (executable, capture string) {
	t.Helper()
	dir := t.TempDir()
	capture = filepath.Join(dir, "control-response.jsonl")
	executable = filepath.Join(dir, "codebuddy")
	script := "#!/bin/sh\ncat <<'EOF'\n" + strings.Join(lines, "\n") + "\nEOF\n" +
		// Skip the user prompt the backend writes first, then capture the first
		// control_response the permission bridge sends back.
		"while IFS= read -r line; do\n" +
		"  case \"$line\" in *control_response*) printf '%s\\n' \"$line\" > " + shellQuote(capture) + "; break;; esac\n" +
		"done\n" +
		`printf '%s\n' '{"type":"result","subtype":"success","result":"done","session_id":"s"}'` + "\n"
	if err := os.WriteFile(executable, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return executable, capture
}

// readControlVerdict decodes the captured control_response and asserts the
// framing, the echoed request id, and the allow/deny verdict.
func readControlVerdict(t *testing.T, capture, requestID string, wantAllowed bool) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(capture)
	if err != nil {
		t.Fatalf("the permission bridge sent no control_response: %v", err)
	}
	var frame map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(raw), &frame); err != nil {
		t.Fatalf("unmarshal control response %q: %v", raw, err)
	}
	if frame["type"] != "control_response" {
		t.Fatalf("frame type = %v, want control_response", frame["type"])
	}
	outer, ok := frame["response"].(map[string]any)
	if !ok {
		t.Fatalf("response = %v", frame["response"])
	}
	if outer["request_id"] != requestID {
		t.Fatalf("request_id = %v, want %q", outer["request_id"], requestID)
	}
	verdict, ok := outer["response"].(map[string]any)
	if !ok {
		t.Fatalf("inner response = %v", outer["response"])
	}
	if verdict["allowed"] != wantAllowed {
		t.Fatalf("allowed = %v, want %v (verdict=%v)", verdict["allowed"], wantAllowed, verdict)
	}
	wantBehavior := "deny"
	if wantAllowed {
		wantBehavior = "allow"
	}
	if verdict["behavior"] != wantBehavior {
		t.Fatalf("behavior = %v, want %q", verdict["behavior"], wantBehavior)
	}
	if !wantAllowed {
		if reason, _ := verdict["message"].(string); reason == "" {
			t.Fatalf("denial carries no message: %v", verdict)
		}
	}
	return verdict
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

// A first turn that asks for a tool before its advertised list has been
// validated must be denied at the permission bridge, not merely failed later.
func TestCodebuddyControlRequestDeniedBeforeToolListValidated(t *testing.T) {
	executable, capture := fakeCodebuddyCLICapturingControl(t,
		`{"type":"control_request","request_id":"perm-first","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"pwd"}}}`,
	)
	result := runCodebuddyExecutable(t, []string{"Bash", "Read"}, ExecOptions{}, executable)
	verdict := readControlVerdict(t, capture, "perm-first", false)
	if reason, _ := verdict["message"].(string); !strings.Contains(reason, "not validated") {
		t.Fatalf("denial message = %q, want the unvalidated-list diagnostic", reason)
	}
	if result.Status != "failed" {
		t.Fatalf("status = %q, want failed (the run also had no init list)", result.Status)
	}
}

// A resume turn runs through the same bridge: once its list is validated, a
// request for a tool outside the whitelist must still be denied.
func TestCodebuddyControlRequestDeniedOnResumeForUnknownTool(t *testing.T) {
	executable, capture := fakeCodebuddyCLICapturingControl(t,
		`{"type":"system","subtype":"init","tools":["Bash","Read"]}`,
		`{"type":"control_request","request_id":"perm-resume","request":{"subtype":"can_use_tool","tool_name":"MessageColleague","input":{}}}`,
	)
	runCodebuddyExecutable(t, []string{"Bash", "Read"}, ExecOptions{ResumeSessionID: "previous-session"}, executable)
	verdict := readControlVerdict(t, capture, "perm-resume", false)
	if reason, _ := verdict["message"].(string); !strings.Contains(reason, "outside the runtime whitelist") {
		t.Fatalf("denial message = %q, want the whitelist diagnostic", reason)
	}
}

// A request that cannot be parsed is denied rather than auto-approved.
func TestCodebuddyControlRequestDeniedWhenUnparseable(t *testing.T) {
	executable, capture := fakeCodebuddyCLICapturingControl(t,
		`{"type":"system","subtype":"init","tools":["Bash","Read"]}`,
		`{"type":"control_request","request_id":"perm-bad","request":"not-an-object"}`,
	)
	runCodebuddyExecutable(t, []string{"Bash", "Read"}, ExecOptions{}, executable)
	verdict := readControlVerdict(t, capture, "perm-bad", false)
	if reason, _ := verdict["message"].(string); !strings.Contains(reason, "could not be parsed") {
		t.Fatalf("denial message = %q, want the parse diagnostic", reason)
	}
}

// The control case: a validated run asking for a whitelisted tool is allowed
// and its input is passed through unchanged.
func TestCodebuddyControlRequestAllowsWhitelistedTool(t *testing.T) {
	executable, capture := fakeCodebuddyCLICapturingControl(t,
		`{"type":"system","subtype":"init","tools":["Bash","Read"]}`,
		`{"type":"control_request","request_id":"perm-ok","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"pwd"}}}`,
	)
	result := runCodebuddyExecutable(t, []string{"Bash", "Read"}, ExecOptions{}, executable)
	verdict := readControlVerdict(t, capture, "perm-ok", true)
	input, ok := verdict["updatedInput"].(map[string]any)
	if !ok || input["command"] != "pwd" {
		t.Fatalf("updatedInput = %v, want the original tool input", verdict["updatedInput"])
	}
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
