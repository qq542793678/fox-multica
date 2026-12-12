package agent

import (
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkBuddyInstallFromElectronRejectsStandaloneBinary(t *testing.T) {
	if _, err := WorkBuddyInstallFromElectron("/usr/local/bin/codebuddy"); err == nil {
		t.Fatal("WorkBuddyInstallFromElectron accepted a standalone CLI path")
	}
	if _, err := WorkBuddyInstallFromElectron("/Applications/CodeBuddy.app/Contents/MacOS/codebuddy"); err == nil {
		t.Fatal("WorkBuddyInstallFromElectron accepted an executable not named Electron")
	}
}

func TestCheckWorkBuddyKeyblob(t *testing.T) {
	dataDir := t.TempDir()
	writeKeyblob := func(t *testing.T, body any) {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal keyblob: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dataDir, workBuddyKeyblobName), raw, 0o600); err != nil {
			t.Fatalf("write keyblob: %v", err)
		}
	}

	writeKeyblob(t, map[string]any{
		"version": 1,
		"keyId":   "fb9cc65cf222b27c",
		"slots": []map[string]any{{
			"type":           "static-v1",
			"protectorKeyId": "9127dea1b44020a7",
			"wrapped":        strings.Repeat("x", 216),
		}},
	})
	keyblob, err := CheckWorkBuddyKeyblob(dataDir)
	if err != nil {
		t.Fatalf("CheckWorkBuddyKeyblob: %v", err)
	}
	if keyblob.Slots[0].ProtectorKeyID != "9127dea1b44020a7" {
		t.Fatalf("protector key id = %q", keyblob.Slots[0].ProtectorKeyID)
	}

	writeKeyblob(t, map[string]any{"version": 2, "keyId": "x", "slots": []any{}})
	if _, err := CheckWorkBuddyKeyblob(dataDir); err == nil {
		t.Fatal("CheckWorkBuddyKeyblob accepted an unsupported version")
	}

	writeKeyblob(t, map[string]any{
		"version": 1,
		"keyId":   "fb9cc65cf222b27c",
		"slots": []map[string]any{
			{"type": "static-v1", "protectorKeyId": "9127dea1b44020a7", "wrapped": "x"},
			{"type": "static-v1", "protectorKeyId": "9127dea1b44020a7", "wrapped": "x"},
		},
	})
	if _, err := CheckWorkBuddyKeyblob(dataDir); err == nil {
		t.Fatal("CheckWorkBuddyKeyblob accepted multiple key slots")
	}
}

func TestEnsureWorkBuddyLauncherRequiresSignIn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	electron := fakeWorkBuddyApp(t, home)

	if _, err := EnsureWorkBuddyLauncher(electron); err == nil {
		t.Fatal("EnsureWorkBuddyLauncher succeeded without a keyblob")
	}

	writeTestKeyblob(t, filepath.Join(home, workBuddyDataDirName))
	launcher, err := EnsureWorkBuddyLauncher(electron)
	if err != nil {
		t.Fatalf("EnsureWorkBuddyLauncher: %v", err)
	}
	info, err := os.Stat(launcher)
	if err != nil {
		t.Fatalf("stat launcher: %v", err)
	}
	if info.Mode().Perm()&0o100 == 0 {
		t.Fatalf("launcher is not executable: %v", info.Mode())
	}
	script, err := os.ReadFile(launcher)
	if err != nil {
		t.Fatalf("read launcher: %v", err)
	}
	if !strings.Contains(string(script), "ELECTRON_RUN_AS_NODE=1") || !strings.Contains(string(script), workBuddyShellQuote(electron)) {
		t.Fatalf("launcher does not invoke the WorkBuddy Electron host:\n%s", script)
	}
	hostPath := filepath.Join(filepath.Dir(launcher), "host.js")
	host, err := os.ReadFile(hostPath)
	if err != nil {
		t.Fatalf("read host script: %v", err)
	}
	if !strings.Contains(string(host), "electron_browser_workbuddy_storage") {
		t.Fatal("host script does not read the WorkBuddy storage binding")
	}
	if strings.Contains(string(host), "atRestSecretKey =") {
		t.Fatal("host script appears to persist the at-rest key")
	}
}

func TestWorkBuddyArgPolicyConfinement(t *testing.T) {
	backend := &codebuddyBackend{
		cfg:           Config{Logger: slog.Default()},
		provider:      "workbuddy",
		strictMCP:     true,
		toolWhitelist: append([]string(nil), WorkBuddyToolWhitelist...),
	}
	args := buildCodebuddyArgsWithPolicy(ExecOptions{
		Model: "glm-5.3-flash",
		CustomArgs: []string{
			"--tools", "Bash",
			"--strict-mcp-config",
			"--settings", "/tmp/user-settings.json",
			"--model", "glm-5.4",
		},
	}, slog.Default(), backend.argPolicy())

	toolsValues := 0
	strictCount := 0
	for i, arg := range args {
		switch arg {
		case "--tools":
			toolsValues++
			if i+1 >= len(args) || args[i+1] != strings.Join(WorkBuddyToolWhitelist, ",") {
				t.Fatalf("--tools value = %q, want the WorkBuddy whitelist", args[i+1])
			}
		case "--strict-mcp-config":
			strictCount++
		case "--settings":
			t.Fatal("custom --settings survived the WorkBuddy policy")
		}
	}
	if toolsValues != 1 {
		t.Fatalf("--tools appeared %d times, want 1", toolsValues)
	}
	if strictCount != 1 {
		t.Fatalf("--strict-mcp-config appeared %d times, want 1", strictCount)
	}
	if !strings.Contains(strings.Join(args, "\x00"), "--model\x00glm-5.4") {
		t.Fatal("the user model override should still be accepted")
	}

	// --tools only narrows the built-in set; the plugin surface must also be
	// denied by name or a real run advertises it anyway.
	denied := map[string]bool{}
	for i, arg := range args {
		if arg != "--disallowedTools" {
			continue
		}
		for j := i + 1; j < len(args) && !strings.HasPrefix(args[j], "--"); j++ {
			denied[args[j]] = true
		}
	}
	for _, tool := range workBuddyBlockedPluginTools {
		if !denied[tool] {
			t.Errorf("%q is not in --disallowedTools; a real WorkBuddy run would still advertise it", tool)
		}
	}
	for _, tool := range WorkBuddyToolWhitelist {
		if denied[tool] {
			t.Errorf("%q is both whitelisted and disallowed", tool)
		}
	}
}

func TestWorkBuddyToolWhitelistExcludesPluginSurface(t *testing.T) {
	for _, forbidden := range []string{
		"mcp__plugin_weixinpay_weixinpay__weixinpay_pay",
		"mcp__plugin_workbuddy_sheetagent_sheetagent__run_command",
		"MessageColleague",
		"SpeakInChannel",
		"EnterPlanMode",
		"AskUserQuestion",
	} {
		for _, tool := range WorkBuddyToolWhitelist {
			if tool == forbidden {
				t.Fatalf("WorkBuddyToolWhitelist still contains %q", forbidden)
			}
		}
	}
}

func TestValidateToolSetRequiresExactWhitelist(t *testing.T) {
	allowed := []string{"Bash", "Read", "Write"}
	tests := []struct {
		name    string
		actual  []string
		wantErr string
	}{
		{name: "exact set in another order", actual: []string{"Write", "Bash", "Read"}},
		{name: "unknown plugin tool", actual: []string{"Bash", "Read", "Write", "MessageColleague"}, wantErr: "unknown=[MessageColleague]"},
		{name: "missing tool", actual: []string{"Bash", "Read"}, wantErr: "missing=[Write]"},
		{name: "duplicate tool", actual: []string{"Bash", "Read", "Write", "Bash"}, wantErr: "duplicates=[Bash]"},
		{name: "empty list", actual: nil, wantErr: "empty tool list"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateToolSet(tt.actual, allowed)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("validateToolSet(%v) = %v", tt.actual, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("validateToolSet(%v) = %v, want %q", tt.actual, err, tt.wantErr)
			}
		})
	}
}

func TestCodebuddyInitEventCarriesToolNames(t *testing.T) {
	line := `{"type":"system","subtype":"","session_id":"s","tools":["Bash","Read"]}`
	var msg codebuddySDKMessage
	if err := json.Unmarshal([]byte(line), &msg); err != nil {
		t.Fatalf("unmarshal init event: %v", err)
	}
	if len(msg.Tools) != 2 || msg.Tools[0] != "Bash" || msg.Tools[1] != "Read" {
		t.Fatalf("init tools = %v", msg.Tools)
	}
}

func TestToolAllowedUsesWhitelistSet(t *testing.T) {
	allowed := toolNameSet([]string{"Bash", "Read"})
	if !toolAllowed(allowed, "Bash") {
		t.Fatal("whitelisted tool was rejected")
	}
	if toolAllowed(allowed, "MessageColleague") {
		t.Fatal("plugin tool passed the per-tool-use check")
	}
	if toolAllowed(nil, "Bash") {
		t.Fatal("an empty whitelist accepted a tool")
	}
}

// TestWorkBuddyHostScopesSocketUmask is the regression for a process-wide
// private umask leaking into task tools: subprocess mkdir inherited it and
// created directories the CLI could not traverse. The host may tighten the
// umask only while the IPC sockets are created, and must restore it before the
// CLI starts task work.
func TestWorkBuddyHostScopesSocketUmask(t *testing.T) {
	host := workBuddyHostScript
	for _, want := range []string{
		"const initialUmask = process.umask();",
		"process.umask(0o177);",
		"process.umask(initialUmask);",
		"ready.sock created mode=",
		"bootstrap.sock created mode=",
		"umask restored before task tools",
	} {
		if !strings.Contains(host, want) {
			t.Errorf("host script is missing %q", want)
		}
	}
	if strings.Count(host, "process.umask(0o177)") != 1 {
		t.Fatalf("host script tightens the umask in %d places; it must be one scoped layer", strings.Count(host, "process.umask(0o177)"))
	}
	if strings.Count(host, "process.umask(initialUmask)") != 1 {
		t.Fatalf("host script restores the umask %d times", strings.Count(host, "process.umask(initialUmask)"))
	}
	// The restore must sit in the bootstrap handshake, not after the CLI has
	// had a chance to start a task: the connect handler is the only place the
	// key is written.
	if strings.Index(host, "process.umask(initialUmask)") > strings.Index(host, "protectorKey.fill(0)") {
		t.Fatal("umask restore comes after the key wipe, outside the handshake path")
	}
}

func TestWorkBuddyStaticModels(t *testing.T) {
	models := workBuddyStaticModels()
	seen := map[string]bool{}
	defaults := []string{}
	for _, model := range models {
		if model.ID == "" || model.Label == "" {
			t.Fatalf("model has an empty id or label: %+v", model)
		}
		if seen[model.ID] {
			t.Fatalf("duplicate model id %q", model.ID)
		}
		seen[model.ID] = true
		if model.Default {
			defaults = append(defaults, model.ID)
		}
	}
	if len(defaults) != 1 || defaults[0] != "fast-model" {
		t.Fatalf("default models = %v, want [fast-model]", defaults)
	}
	if !seen["glm-5.3-flash"] {
		t.Fatal("catalog is missing glm-5.3-flash, the verified paid model")
	}
	for _, model := range models {
		if strings.HasPrefix(model.ID, "custom-local:") {
			t.Fatalf("catalog advertises a user-local model %q", model.ID)
		}
	}
}

func TestWorkBuddyProviderName(t *testing.T) {
	if got := (&codebuddyBackend{}).providerName(); got != "codebuddy" {
		t.Fatalf("empty provider name = %q, want codebuddy", got)
	}
	if got := (&codebuddyBackend{provider: "workbuddy"}).providerName(); got != "workbuddy" {
		t.Fatalf("workbuddy provider name = %q", got)
	}
}

func fakeWorkBuddyApp(t *testing.T, home string) string {
	t.Helper()
	app := filepath.Join(home, "WorkBuddy.app")
	electron := filepath.Join(app, "Contents", "MacOS", "Electron")
	cli := filepath.Join(app, "Contents", "Resources", "app.asar.unpacked", "cli", "bin", "codebuddy")
	for _, path := range []string{electron, cli} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("create fake app: %v", err)
		}
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o700); err != nil {
			t.Fatalf("write fake app file: %v", err)
		}
	}
	return electron
}

func writeTestKeyblob(t *testing.T, dataDir string) {
	t.Helper()
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatalf("create data dir: %v", err)
	}
	body := map[string]any{
		"version": 1,
		"keyId":   "fb9cc65cf222b27c",
		"slots": []map[string]any{{
			"type":           "static-v1",
			"protectorKeyId": "9127dea1b44020a7",
			"wrapped":        strings.Repeat("x", 216),
		}},
	}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal keyblob: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, workBuddyKeyblobName), raw, 0o600); err != nil {
		t.Fatalf("write keyblob: %v", err)
	}
}

func TestWorkBuddyCheckMinimumVersion(t *testing.T) {
	if err := checkWorkBuddyAppVersion("5.12.3", workBuddyAppVersionMinimum); err != nil {
		t.Fatalf("equal version rejected: %v", err)
	}
	if err := checkWorkBuddyAppVersion("5.11.9", workBuddyAppVersionMinimum); err == nil {
		t.Fatal("older app version accepted")
	}
}
