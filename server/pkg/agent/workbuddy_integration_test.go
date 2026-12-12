//go:build agentintegration

package agent

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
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

// TestWorkBuddyTaskPermissionsAndToolPolicy runs one real free-model task that
// creates a directory and a file through Bash, then resumes the same session.
// It asserts the directory/file modes a task subprocess actually produced (the
// process-wide umask regression) and that every executed tool is whitelisted.
func TestWorkBuddyTaskPermissionsAndToolPolicy(t *testing.T) {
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
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	backend, err := New("workbuddy", Config{
		ExecutablePath: install.ElectronPath,
		BuiltinRuntime: true,
		Env:            map[string]string{},
		Logger:         logger,
	})
	if err != nil {
		t.Fatalf("New(workbuddy): %v", err)
	}
	allowed := map[string]bool{}
	for _, name := range WorkBuddyToolWhitelist {
		allowed[name] = true
	}
	workDir := t.TempDir()
	run := func(prompt, resume string) (Result, []string) {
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
		var tools []string
		for msg := range session.Messages {
			if msg.Type == MessageToolUse {
				tools = append(tools, msg.Tool)
			}
		}
		result := <-session.Result
		if result.Status != "completed" {
			t.Fatalf("status = %q, error = %q", result.Status, result.Error)
		}
		for _, tool := range tools {
			if !allowed[tool] {
				t.Fatalf("executed tool %q is outside the whitelist", tool)
			}
		}
		return result, tools
	}

	first, tools := run("只能用 Bash 工具执行这一条命令：mkdir -p wbperm && printf x > wbperm/f。执行完只回复 ok。", "")
	if len(tools) == 0 || tools[0] != "Bash" {
		t.Fatalf("task tools = %v, want a Bash call", tools)
	}
	dirInfo, err := os.Stat(filepath.Join(workDir, "wbperm"))
	if err != nil {
		t.Fatalf("task did not create wbperm: %v", err)
	}
	dirPerm := dirInfo.Mode().Perm()
	if dirPerm&0o055 != 0o055 {
		t.Fatalf("wbperm mode = %o, want a traversable directory (0755/0775)", dirPerm)
	}
	fileInfo, err := os.Stat(filepath.Join(workDir, "wbperm", "f"))
	if err != nil {
		t.Fatalf("task did not write wbperm/f: %v", err)
	}
	filePerm := fileInfo.Mode().Perm()
	if filePerm&0o044 != 0o044 {
		t.Fatalf("wbperm/f mode = %o, want a readable regular file (0644/0664)", filePerm)
	}
	if data, err := os.ReadFile(filepath.Join(workDir, "wbperm", "f")); err != nil || string(data) != "x" {
		t.Fatalf("wbperm/f content = %q, err = %v", data, err)
	}
	t.Logf("task permissions: dir=%o file=%o tools=%v", dirPerm, filePerm, tools)

	second, _ := run("只回复 ok", first.SessionID)
	if !strings.Contains(second.Output, "ok") {
		t.Fatalf("resumed turn output = %q", second.Output)
	}
	if second.SessionID != first.SessionID {
		t.Fatalf("resume session changed: %q -> %q", first.SessionID, second.SessionID)
	}

	// The host logs the mode each socket was CREATED with, before any chmod,
	// and when it restored the daemon's umask. Both runs must show the scoped
	// umask held only through the credential handshake.
	hostLog := logBuf.String()
	for _, want := range []string{
		"ready.sock created mode=0600",
		"bootstrap.sock created mode=0600",
		"umask restored before task tools",
	} {
		if !strings.Contains(hostLog, want) {
			t.Fatalf("host log is missing %q:\n%s", want, hostLog)
		}
	}
	t.Logf("second turn: status=completed session=%s", second.SessionID)
}
