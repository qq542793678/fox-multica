//go:build agentintegration

package agent

import (
	"context"
	"log/slog"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestWorkBuddyInstallGate exercises the real app/CLI/keyblob/storage-binding
// gate on this host without spending a model request.
func TestWorkBuddyInstallGate(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("WorkBuddy desktop is macOS-only")
	}
	install, err := DiscoverWorkBuddyInstall()
	if err != nil {
		t.Skipf("WorkBuddy not installed: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	probe, err := ValidateWorkBuddyRuntime(ctx, install)
	if err != nil {
		t.Fatalf("ValidateWorkBuddyRuntime: %v", err)
	}
	if probe.CLIVersion != "2.181.0" {
		t.Fatalf("CLI version = %q, want 2.181.0", probe.CLIVersion)
	}
	if len(probe.KeyID) != 16 {
		t.Fatalf("storage key id = %q", probe.KeyID)
	}
	t.Logf("workbuddy gate: app=%s cli=%s key=%s", install.AppPath, probe.CLIVersion, probe.KeyID)
}

// TestWorkBuddyLauncherVersionProbe verifies the generated host wrapper boots
// the Electron credential bootstrap and reaches the bundled CLI without
// spending a model request.
func TestWorkBuddyLauncherVersionProbe(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("WorkBuddy desktop is macOS-only")
	}
	install, err := DiscoverWorkBuddyInstall()
	if err != nil {
		t.Skipf("WorkBuddy not installed: %v", err)
	}
	launcher, err := EnsureWorkBuddyLauncher(install.ElectronPath)
	if err != nil {
		t.Fatalf("EnsureWorkBuddyLauncher: %v", err)
	}
	out, err := exec.Command(launcher, "--version").CombinedOutput()
	if err != nil {
		t.Fatalf("launcher --version: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "2.181.0") {
		t.Fatalf("launcher --version output = %q", out)
	}
}

// TestWorkBuddyResumeRealRun verifies --resume across two turns on the free
// model, so the continuity path is exercised without spending credits.
func TestWorkBuddyResumeRealRun(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("WorkBuddy desktop is macOS-only")
	}
	if os.Getenv("MULTICA_RUN_REAL_AGENT_SMOKE") != "1" {
		t.Skip("set MULTICA_RUN_REAL_AGENT_SMOKE=1 to run a real WorkBuddy task")
	}
	install, err := DiscoverWorkBuddyInstall()
	if err != nil {
		t.Skipf("WorkBuddy not installed: %v", err)
	}
	backend, err := New("workbuddy", Config{
		ExecutablePath: install.ElectronPath,
		BuiltinRuntime: true,
		Env:            map[string]string{},
		Logger:         slog.Default(),
	})
	if err != nil {
		t.Fatalf("New(workbuddy): %v", err)
	}
	workDir := t.TempDir()
	runTurn := func(prompt, resume string) Result {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		session, err := backend.Execute(ctx, prompt, ExecOptions{
			Cwd:             workDir,
			Model:           "hy4flash-free",
			ResumeSessionID: resume,
		})
		if err != nil {
			t.Fatalf("Execute: %v", err)
		}
		for range session.Messages {
		}
		result := <-session.Result
		if result.Status != "completed" {
			t.Fatalf("status = %q, error = %q", result.Status, result.Error)
		}
		return result
	}

	first := runTurn("请记住数字 42，然后只回复 ok", "")
	if first.SessionID == "" {
		t.Fatal("first turn returned no session id")
	}
	second := runTurn("我刚才让你记住的数字是多少？只回复数字", first.SessionID)
	if !strings.Contains(second.Output, "42") {
		t.Fatalf("resumed turn output = %q, want the remembered number", second.Output)
	}
	t.Logf("workbuddy resume: session=%s second_output=%q", first.SessionID, second.Output)
}

// TestWorkBuddyRealRun drives one real WorkBuddy task through the Go backend:
// Electron host bootstrap, stream-json transport, the tool whitelist and the
// strict empty MCP config. It spends membership credits (glm-5.3-flash) and is
// therefore only run when MULTICA_RUN_REAL_AGENT_SMOKE=1.
func TestWorkBuddyRealRun(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("WorkBuddy desktop is macOS-only")
	}
	if os.Getenv("MULTICA_RUN_REAL_AGENT_SMOKE") != "1" {
		t.Skip("set MULTICA_RUN_REAL_AGENT_SMOKE=1 to run a real WorkBuddy task")
	}
	install, err := DiscoverWorkBuddyInstall()
	if err != nil {
		t.Skipf("WorkBuddy not installed: %v", err)
	}

	backend, err := New("workbuddy", Config{
		ExecutablePath: install.ElectronPath,
		BuiltinRuntime: true,
		Env:            map[string]string{},
		Logger:         slog.Default(),
	})
	if err != nil {
		t.Fatalf("New(workbuddy): %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	session, err := backend.Execute(ctx, "运行 pwd，然后只回复 ok", ExecOptions{
		Cwd:   t.TempDir(),
		Model: "glm-5.3-flash",
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	var toolUses []string
	for msg := range session.Messages {
		if msg.Type == MessageToolUse {
			toolUses = append(toolUses, msg.Tool)
		}
	}
	result := <-session.Result
	if result.Status != "completed" {
		t.Fatalf("status = %q, error = %q", result.Status, result.Error)
	}
	if !strings.Contains(result.Output, "ok") {
		t.Fatalf("output = %q, want it to contain ok", result.Output)
	}
	if result.SessionID == "" {
		t.Fatal("result has no session id; --resume continuity would be lost")
	}
	t.Logf("workbuddy run: status=%s duration=%dms session=%s tool_uses=%v usage=%v",
		result.Status, result.DurationMs, result.SessionID, toolUses, result.Usage)
}
