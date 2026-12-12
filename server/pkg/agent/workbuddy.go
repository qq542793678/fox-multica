package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// WorkBuddy is the Tencent desktop assistant. Its bundled CLI is a CodeBuddy
// build that can only run inside WorkBuddy's Electron host: the host unlocks
// the credential store and hands the CLI a short-lived bootstrap key over a
// local socket. The command line itself is the same stream-json protocol the
// codebuddy backend already drives, so this file supplies the host wrapper and
// the install gates, and codebuddy.go does the protocol work.
//
// Everything here fails closed. A standalone codebuddy install, an API key, or
// a partially installed WorkBuddy is never used as a fallback: the at-rest
// credential format is versioned and the host binding is the only way to read
// it.
const (
	workBuddyAppVersionMinimum = "5.12.3"

	workBuddyElectronRelative = "Contents/MacOS/Electron"
	workBuddyCLIRelative      = "Contents/Resources/app.asar.unpacked/cli/bin/codebuddy"
	workBuddyDataDirName      = ".workbuddy"
	workBuddyKeyblobName      = "keyblob"
	workBuddyKeySlotStaticV1  = "static-v1"

	workBuddyProbeTimeout = 15 * time.Second
)

// WorkBuddyInstall is one discovered WorkBuddy.app installation. It carries no
// credentials: the at-rest key is built in memory by the host at run time.
type WorkBuddyInstall struct {
	AppPath      string
	ElectronPath string
	CLIPath      string
	DataDir      string
}

// workBuddyAppBundlePaths returns the default WorkBuddy.app locations. It is a
// var so tests can substitute a fixture bundle.
var workBuddyAppBundlePaths = func() []string {
	if runtime.GOOS != "darwin" {
		return nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return []string{"/Applications/WorkBuddy.app"}
	}
	return []string{
		"/Applications/WorkBuddy.app",
		filepath.Join(home, "Applications", "WorkBuddy.app"),
	}
}

// DiscoverWorkBuddyInstall finds the desktop app in its default locations.
//
// There is deliberately no PATH lookup and no "workbuddy" command: the vendor
// does not publish a standalone CLI. A bundle that exists but is missing the
// host binary or the unpacked CLI is reported as absent rather than half
// registered.
func DiscoverWorkBuddyInstall() (WorkBuddyInstall, error) {
	if runtime.GOOS != "darwin" {
		return WorkBuddyInstall{}, fmt.Errorf("WorkBuddy desktop is only supported on macOS")
	}
	var firstErr error
	for _, appPath := range workBuddyAppBundlePaths() {
		install, err := workBuddyInstallFromApp(appPath)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		return install, nil
	}
	if firstErr != nil {
		return WorkBuddyInstall{}, fmt.Errorf("WorkBuddy.app not usable: %w", firstErr)
	}
	return WorkBuddyInstall{}, fmt.Errorf("WorkBuddy.app not found in %s", strings.Join(workBuddyAppBundlePaths(), ", "))
}

// WorkBuddyInstallFromElectron derives the install from the Electron entry
// point the daemon discovered. It rejects any executable that is not laid out
// as WorkBuddy.app/Contents/MacOS/Electron so a custom runtime profile cannot
// point the workbuddy protocol family at an unrelated binary.
func WorkBuddyInstallFromElectron(electronPath string) (WorkBuddyInstall, error) {
	electronPath = filepath.Clean(strings.TrimSpace(electronPath))
	if electronPath == "" || electronPath == "." {
		return DiscoverWorkBuddyInstall()
	}
	if filepath.Base(electronPath) != "Electron" || filepath.Base(filepath.Dir(electronPath)) != "MacOS" {
		return WorkBuddyInstall{}, fmt.Errorf("WorkBuddy executable %q is not the app's Electron binary", electronPath)
	}
	appPath := filepath.Dir(filepath.Dir(filepath.Dir(electronPath)))
	return workBuddyInstallFromApp(appPath)
}

func workBuddyInstallFromApp(appPath string) (WorkBuddyInstall, error) {
	appPath = filepath.Clean(appPath)
	if !strings.HasSuffix(filepath.Base(appPath), ".app") {
		return WorkBuddyInstall{}, fmt.Errorf("WorkBuddy bundle %q does not end in .app", appPath)
	}
	electronPath := filepath.Join(appPath, filepath.FromSlash(workBuddyElectronRelative))
	cliPath := filepath.Join(appPath, filepath.FromSlash(workBuddyCLIRelative))
	for _, path := range []string{electronPath, cliPath} {
		info, err := os.Stat(path)
		if err != nil {
			return WorkBuddyInstall{}, fmt.Errorf("WorkBuddy bundle is incomplete: %w", err)
		}
		if info.IsDir() {
			return WorkBuddyInstall{}, fmt.Errorf("WorkBuddy bundle is incomplete: %s is a directory", path)
		}
	}
	dataDir := filepath.Join(workBuddyUserHome(), workBuddyDataDirName)
	return WorkBuddyInstall{
		AppPath:      appPath,
		ElectronPath: electronPath,
		CLIPath:      cliPath,
		DataDir:      dataDir,
	}, nil
}

func workBuddyUserHome() string {
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		return home
	}
	return os.Getenv("HOME")
}

// WorkBuddyKeyblob is the on-disk wrapper for the credential-store key. Only
// the version and slot metadata are read; the wrapped key is never decoded and
// never leaves the CLI's own process.
type WorkBuddyKeyblob struct {
	Version int                `json:"version"`
	KeyID   string             `json:"keyId"`
	Slots   []WorkBuddyKeySlot `json:"slots"`
}

type WorkBuddyKeySlot struct {
	Type           string `json:"type"`
	ProtectorKeyID string `json:"protectorKeyId"`
	Wrapped        string `json:"wrapped"`
}

// CheckWorkBuddyKeyblob validates that the login state exists in the only
// format this host implements: at-rest policy "fields" with a single
// static-v1 slot. A missing or future-format keyblob is a hard failure, not a
// reason to try the standalone CodeBuddy credential store.
func CheckWorkBuddyKeyblob(dataDir string) (WorkBuddyKeyblob, error) {
	path := filepath.Join(dataDir, workBuddyKeyblobName)
	raw, err := os.ReadFile(path)
	if err != nil {
		return WorkBuddyKeyblob{}, fmt.Errorf("read WorkBuddy keyblob: %w", err)
	}
	var keyblob WorkBuddyKeyblob
	if err := json.Unmarshal(raw, &keyblob); err != nil {
		return WorkBuddyKeyblob{}, fmt.Errorf("parse WorkBuddy keyblob: %w", err)
	}
	if keyblob.Version != 1 {
		return WorkBuddyKeyblob{}, fmt.Errorf("unsupported WorkBuddy keyblob version %d", keyblob.Version)
	}
	if strings.TrimSpace(keyblob.KeyID) == "" {
		return WorkBuddyKeyblob{}, errors.New("WorkBuddy keyblob has no key id")
	}
	if len(keyblob.Slots) != 1 {
		return WorkBuddyKeyblob{}, fmt.Errorf("unsupported WorkBuddy keyblob: %d key slots, want 1", len(keyblob.Slots))
	}
	slot := keyblob.Slots[0]
	if slot.Type != workBuddyKeySlotStaticV1 {
		return WorkBuddyKeyblob{}, fmt.Errorf("unsupported WorkBuddy keyblob slot %q", slot.Type)
	}
	if len(slot.ProtectorKeyID) != 16 || strings.TrimSpace(slot.Wrapped) == "" {
		return WorkBuddyKeyblob{}, errors.New("WorkBuddy keyblob slot is malformed")
	}
	return keyblob, nil
}

// WorkBuddyRuntimeProbe is the evidence the registration gate collected.
type WorkBuddyRuntimeProbe struct {
	CLIVersion string
	KeyID      string
}

// ValidateWorkBuddyRuntime applies the full install gate: app version, bundled
// CLI version, keyblob format, and an in-process check that the Electron host
// still exposes the storage binding and derives the same protector key id the
// keyblob names. Only the key id (already public in the keyblob) is compared;
// the at-rest secret and the derived key never leave the probe process.
func ValidateWorkBuddyRuntime(ctx context.Context, install WorkBuddyInstall) (WorkBuddyRuntimeProbe, error) {
	appVersion, err := workBuddyAppVersion(ctx, install.AppPath)
	if err != nil {
		return WorkBuddyRuntimeProbe{}, err
	}
	if err := checkWorkBuddyAppVersion(appVersion, workBuddyAppVersionMinimum); err != nil {
		return WorkBuddyRuntimeProbe{}, err
	}
	cliVersion, err := DetectWorkBuddyCLIVersion(ctx, install.ElectronPath)
	if err != nil {
		return WorkBuddyRuntimeProbe{}, err
	}
	if err := CheckMinVersion("workbuddy", cliVersion); err != nil {
		return WorkBuddyRuntimeProbe{}, err
	}
	keyblob, err := CheckWorkBuddyKeyblob(install.DataDir)
	if err != nil {
		return WorkBuddyRuntimeProbe{}, err
	}
	keyID, err := probeWorkBuddyStorageKey(ctx, install.ElectronPath)
	if err != nil {
		return WorkBuddyRuntimeProbe{}, err
	}
	if keyID != keyblob.Slots[0].ProtectorKeyID {
		return WorkBuddyRuntimeProbe{}, errors.New("WorkBuddy storage key does not match the keyblob; sign in again in WorkBuddy")
	}
	return WorkBuddyRuntimeProbe{CLIVersion: cliVersion, KeyID: keyID}, nil
}

// WorkBuddyAppVersionBelowMinimumError is a CONFIRMED unsupported app version:
// the version string parsed, and it is older than the bundling contract this
// build drives. It is a distinct type so the daemon can tell that verdict from
// a probe that merely failed to read a version, and demote an already
// registered runtime instead of treating the rejection as transient.
type WorkBuddyAppVersionBelowMinimumError struct {
	Detected string
	Minimum  string
}

func (e *WorkBuddyAppVersionBelowMinimumError) Error() string {
	return fmt.Sprintf("WorkBuddy.app version %s is below the required %s", e.Detected, e.Minimum)
}

func checkWorkBuddyAppVersion(detected, minimum string) error {
	got, err := parseSemver(detected)
	if err != nil {
		return fmt.Errorf("cannot parse WorkBuddy.app version %q: %w", detected, err)
	}
	want, err := parseSemver(minimum)
	if err != nil {
		return fmt.Errorf("invalid minimum WorkBuddy.app version %q: %w", minimum, err)
	}
	if got.lessThan(want) {
		return &WorkBuddyAppVersionBelowMinimumError{Detected: detected, Minimum: minimum}
	}
	return nil
}

func workBuddyAppVersion(ctx context.Context, appPath string) (string, error) {
	infoPlist := filepath.Join(appPath, "Contents", "Info.plist")
	probeCtx, cancel := context.WithTimeout(ctx, workBuddyProbeTimeout)
	defer cancel()
	out, err := exec.CommandContext(probeCtx, "plutil", "-extract", "CFBundleShortVersionString", "raw", "-o", "-", infoPlist).Output()
	if err != nil {
		return "", fmt.Errorf("read WorkBuddy.app version: %w", ExplainExecError(err))
	}
	version := strings.TrimSpace(string(out))
	if version == "" {
		return "", errors.New("WorkBuddy.app reported an empty version")
	}
	return version, nil
}

// DetectWorkBuddyCLIVersion reports the bundled CodeBuddy CLI version. The
// Electron binary runs as Node with the lite-bundle switch the CLI requires;
// this is the same invocation the launcher uses, minus the credential host.
func DetectWorkBuddyCLIVersion(ctx context.Context, electronPath string) (string, error) {
	install, err := WorkBuddyInstallFromElectron(electronPath)
	if err != nil {
		return "", err
	}
	probeCtx, cancel := context.WithTimeout(ctx, workBuddyProbeTimeout)
	defer cancel()
	cmd := exec.CommandContext(probeCtx, install.ElectronPath, install.CLIPath, "--version")
	cmd.Env = buildEnv(map[string]string{
		"ELECTRON_RUN_AS_NODE":           "1",
		"CODEBUDDY_FORCE_LITE_WB_BUNDLE": "1",
		"CODEBUDDY_CONFIG_DIR":           install.DataDir,
		"WORKBUDDY_CONFIG_DIR":           install.DataDir,
		"WORKBUDDY_USER_DATA_DIR":        filepath.Join(install.DataDir, "app"),
		"WORKBUDDY_AT_REST_ENCRYPTION":   "fields",
	})
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("probe WorkBuddy CLI version: %w", ExplainExecError(err))
	}
	version := firstVersionToken(string(out))
	if version == "" {
		return "", fmt.Errorf("WorkBuddy CLI printed no version: %q", truncateUTF8(strings.TrimSpace(string(out)), 200))
	}
	return version, nil
}

func firstVersionToken(output string) string {
	for _, field := range strings.Fields(output) {
		if _, err := parseSemver(field); err == nil {
			return field
		}
	}
	return ""
}

func lastNonEmptyLine(output string) string {
	lines := strings.Split(strings.TrimSpace(output), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if line := strings.TrimSpace(lines[i]); line != "" {
			return line
		}
	}
	return ""
}

// probeWorkBuddyStorageKey asks the Electron host to unlock its storage
// binding and derive the protector key id. The script prints only the key id.
const workBuddyStorageProbeScript = `const c = require('crypto');
try {
  const b = process._linkedBinding('electron_browser_workbuddy_storage');
  const p = JSON.parse(b.loggerGet());
  if (!p || p.version !== 1 || typeof p.atRestSecretKey !== 'string' || !p.atRestSecretKey) {
    process.stdout.write(JSON.stringify({error: 'unexpected storage payload'}) + '\n');
    process.exit(3);
  }
  const k = c.createHash('sha256').update(p.atRestSecretKey, 'utf8').digest();
  const keyId = c.createHash('sha256').update(k).digest('hex').slice(0, 16);
  process.stdout.write(JSON.stringify({version: p.version, keyId: keyId}) + '\n');
} catch (e) {
  process.stdout.write(JSON.stringify({error: String((e && e.message) || e)}) + '\n');
  process.exit(3);
}`

func probeWorkBuddyStorageKey(ctx context.Context, electronPath string) (string, error) {
	probeCtx, cancel := context.WithTimeout(ctx, workBuddyProbeTimeout)
	defer cancel()
	cmd := exec.CommandContext(probeCtx, electronPath, "-e", workBuddyStorageProbeScript, "--")
	cmd.Env = buildEnv(map[string]string{"ELECTRON_RUN_AS_NODE": "1"})
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("probe WorkBuddy storage binding: %w", ExplainExecError(err))
	}
	payloadLine := lastNonEmptyLine(string(out))
	if payloadLine == "" {
		return "", errors.New("WorkBuddy storage probe printed no answer")
	}
	var payload struct {
		Version int    `json:"version"`
		KeyID   string `json:"keyId"`
		Error   string `json:"error"`
	}
	if err := json.Unmarshal([]byte(payloadLine), &payload); err != nil {
		return "", fmt.Errorf("WorkBuddy storage probe printed an unreadable answer: %w", err)
	}
	if payload.Error != "" {
		return "", fmt.Errorf("WorkBuddy storage binding unavailable: %s", payload.Error)
	}
	if payload.Version != 1 || len(payload.KeyID) != 16 {
		return "", errors.New("WorkBuddy storage binding returned an unsupported key descriptor")
	}
	return payload.KeyID, nil
}

// EnsureWorkBuddyLauncher materializes the Electron host wrapper and returns
// the executable the codebuddy backend should spawn. The wrapper is written
// under the user cache directory, contains no credentials, and is keyed by the
// Electron path so an app upgrade cannot reuse a stale CLI path.
func EnsureWorkBuddyLauncher(electronPath string) (string, error) {
	install, err := WorkBuddyInstallFromElectron(electronPath)
	if err != nil {
		return "", err
	}
	if _, err := CheckWorkBuddyKeyblob(install.DataDir); err != nil {
		return "", fmt.Errorf("WorkBuddy is not signed in: %w", err)
	}
	cacheRoot, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("resolve cache directory for WorkBuddy launcher: %w", err)
	}
	sum := sha256.Sum256([]byte(workBuddyHostScript + "\x00" + install.ElectronPath))
	dir := filepath.Join(cacheRoot, "multica", "workbuddy", hex.EncodeToString(sum[:8]))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create WorkBuddy launcher directory: %w", err)
	}
	hostPath := filepath.Join(dir, "host.js")
	if err := writeWorkBuddyFile(hostPath, []byte(workBuddyHostScript), 0o600); err != nil {
		return "", err
	}
	script := "#!/bin/sh\nELECTRON_RUN_AS_NODE=1 exec " + workBuddyShellQuote(install.ElectronPath) +
		" -e \"$(cat " + workBuddyShellQuote(hostPath) + ")\" -- \"$@\"\n"
	launcherPath := filepath.Join(dir, "launch")
	if err := writeWorkBuddyFile(launcherPath, []byte(script), 0o700); err != nil {
		return "", err
	}
	return launcherPath, nil
}

func writeWorkBuddyFile(path string, content []byte, mode os.FileMode) error {
	if existing, err := os.ReadFile(path); err == nil && string(existing) == string(content) {
		if info, statErr := os.Stat(path); statErr == nil && info.Mode().Perm() == mode {
			return nil
		}
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".workbuddy-*")
	if err != nil {
		return fmt.Errorf("write WorkBuddy launcher: %w", err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := tmp.Write(content); err != nil {
		tmp.Close()
		return fmt.Errorf("write WorkBuddy launcher: %w", err)
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return fmt.Errorf("write WorkBuddy launcher: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("write WorkBuddy launcher: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("write WorkBuddy launcher: %w", err)
	}
	return nil
}

func workBuddyShellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

// WorkBuddyToolWhitelist is the set of first-party tools a daemon task may
// use. The desktop app also loads user-installed plugin tools (payment, media,
// spreadsheets) and agent-to-agent messaging tools; none of those belong in an
// autonomous issue run, and several can move money or message the user's
// colleagues. Claude Code treats an unknown name as absent, so an entry the
// CLI drops is harmless.
var WorkBuddyToolWhitelist = []string{
	"Agent",
	"Read",
	"Write",
	"Edit",
	"Bash",
	"Glob",
	"Grep",
	"PowerShell",
	"TaskCreate",
	"TaskGet",
	"TaskUpdate",
	"TaskList",
	"TaskStop",
	"TaskOutput",
	"WebFetch",
	"WebSearch",
	"ToolSearch",
	"Skill",
	"StructuredOutput",
	"ViewImage",
	"DeferExecuteTool",
}

// workBuddyBlockedPluginTools is the plugin-provided surface the desktop app
// adds on top of the CLI's built-in catalog. --tools does not remove these, so
// they are denied by name: agent-to-agent messaging and colleague/channel
// management can message the user's coworkers, and the media generation tools
// spend the account's credits. Names were measured from a real WorkBuddy 5.12.3
// init event; a future plugin with an unlisted name is outside this list's
// reach, which is why the daemon also keeps strict MCP.
var workBuddyBlockedPluginTools = []string{
	"SendMessage",
	"TeamCreate",
	"TeamDelete",
	"ImageGen",
	"LibraryUpload",
	"VideoGen",
	"AudioTranscribe",
	"A2AGetAgentCard",
	"A2ASendMessage",
	"A2AGetTask",
	"A2ACancelTask",
	"ListMcpResources",
	"ReadMcpResource",
	"MessageColleague",
	"SpeakInChannel",
	"ChannelTasks",
	"CreateColleague",
	"CreateChannel",
	"ListColleagues",
	"ManageChannel",
	"DeleteColleague",
	"ManageColleague",
}

// workBuddyStaticModels is the model catalog WorkBuddy advertises to a signed-in
// desktop session (observed over the app's ACP session/new). There is no
// session-free discovery channel for the headless CLI, so the list is static;
// the runtime version gate keeps it aligned with the app it was verified on.
// Entries are intentionally limited to the vendor's shared catalog — a
// user-defined custom-local model must not be advertised to other accounts.
func workBuddyStaticModels() []Model {
	models := []Model{
		{ID: "fast-model", Label: "Fast", Default: true},
		{ID: "balanced-model", Label: "Balanced"},
		{ID: "deep-model", Label: "Deep"},
		{ID: "hy4std", Label: "Hunyuan 4 Standard", Provider: "hunyuan"},
		{ID: "hy4flash-free", Label: "Hunyuan 4 Flash (Free)", Provider: "hunyuan"},
		{ID: "hy4flash", Label: "Hunyuan 4 Flash", Provider: "hunyuan"},
		{ID: "minimax-m4", Label: "MiniMax M4", Provider: "minimax"},
		{ID: "deepseek-v4.1-flash", Label: "DeepSeek V4.1 Flash", Provider: "deepseek"},
		{ID: "glm-5.4", Label: "GLM-5.4", Provider: "zhipu"},
		{ID: "glm-5.3", Label: "GLM-5.3", Provider: "zhipu"},
		{ID: "glm-5.3-flash", Label: "GLM-5.3 Flash", Provider: "zhipu"},
		{ID: "glm-5.2", Label: "GLM-5.2", Provider: "zhipu"},
		{ID: "space-bunny", Label: "Space Bunny"},
		{ID: "minimax-m3.1-flash", Label: "MiniMax M3.1 Flash", Provider: "minimax"},
		{ID: "kimi-k3.1-pro", Label: "Kimi K3.1 Pro", Provider: "kimi"},
		{ID: "kimi-k3-1", Label: "Kimi K3 1", Provider: "kimi"},
		{ID: "kimi-k2.8-preview", Label: "Kimi K2.8 Preview", Provider: "kimi"},
		{ID: "deepseek-v4-pro", Label: "DeepSeek V4 Pro", Provider: "deepseek"},
		{ID: "step-5", Label: "Step 5", Provider: "stepfun"},
		{ID: "mimo-v2.6-pro", Label: "MiMo V2.6 Pro", Provider: "xiaomi"},
	}
	return models
}

// newWorkBuddyBackend reuses the codebuddy stream-json protocol behind the
// WorkBuddy Electron host. Install validation is deferred to Execute so New
// stays total (the custom-runtime whitelist must be constructable on hosts
// without the desktop app); Execute fails closed when the app, sign-in state,
// or launcher is missing.
func newWorkBuddyBackend(cfg Config) (Backend, error) {
	return &codebuddyBackend{
		cfg:           cfg,
		provider:      "workbuddy",
		strictMCP:     true,
		toolWhitelist: append([]string(nil), WorkBuddyToolWhitelist...),
	}, nil
}

// workBuddyHostScript is the Electron host. It derives the at-rest key from the
// app's own storage binding, answers the CLI's credential bootstrap socket in
// memory, and then loads the bundled CLI with the arguments the backend passed.
//
// This is an original implementation written from the CLI's observable protocol
// (bootstrap frame, ready socket, session.ready reply); no third-party host
// source is copied. The key exists only as a process-local Buffer and is
// written to the bootstrap socket, never to disk or to the log.
const workBuddyHostScript = `const fs = require('fs');
const net = require('net');
const os = require('os');
const path = require('path');
const crypto = require('crypto');

const log = function () {
  try { fs.writeSync(2, '[workbuddy] ' + Array.prototype.join.call(arguments, ' ') + '\n'); } catch (e) {}
};

// The CLI creates the credential bootstrap socket, so an explicit chmod after
// connect would leave it group/world-readable for the whole handshake. Create
// both sockets under owner-only umask instead, and restore the daemon's umask
// as soon as the bootstrap frame is written: the CLI has its credentials by
// then and every task tool runs with normal file permissions. A process-wide
// umask that outlived the handshake made mkdir in a task create 0700
// directories the CLI could not traverse and write into.
const initialUmask = process.umask();
process.umask(0o177);

const appRoot = path.resolve(path.dirname(process.execPath), '..');
const cli = path.join(appRoot, 'Resources', 'app.asar.unpacked', 'cli', 'bin', 'codebuddy');
const dataDir = path.join(os.homedir(), '.workbuddy');
const runDir = fs.mkdtempSync('/tmp/mwb-');
fs.chmodSync(runDir, 0o700);
const bootSock = path.join(runDir, 'bootstrap.sock');
const readySock = path.join(runDir, 'ready.sock');
const token = crypto.randomBytes(16).toString('hex');
const sessionId = crypto.randomBytes(16).toString('hex');
const instanceId = crypto.randomBytes(8).toString('hex');

const cleanupRunDir = function () {
  try { fs.rmSync(runDir, { recursive: true, force: true }); } catch (e) {}
};
process.on('exit', cleanupRunDir);
process.on('SIGINT', function () { cleanupRunDir(); process.exit(130); });
process.on('SIGTERM', function () { cleanupRunDir(); process.exit(143); });

let binding;
try {
  binding = process._linkedBinding('electron_browser_workbuddy_storage');
} catch (e) {
  log('storage binding unavailable:', e.message);
  process.exit(2);
}
let payload;
try {
  payload = JSON.parse(binding.loggerGet());
} catch (e) {
  log('storage payload unreadable:', e.message);
  process.exit(2);
}
if (!payload || payload.version !== 1 || typeof payload.atRestSecretKey !== 'string' || !payload.atRestSecretKey) {
  log('storage payload has an unexpected shape');
  process.exit(2);
}
const protectorKey = crypto.createHash('sha256').update(payload.atRestSecretKey, 'utf8').digest();
const keyId = crypto.createHash('sha256').update(protectorKey).digest('hex').slice(0, 16);
const keyBase64 = protectorKey.toString('base64');

const readyServer = net.createServer(function (sock) {
  let buf = '';
  sock.on('data', function (d) {
    buf += d.toString('utf8');
    let i;
    while ((i = buf.indexOf('\n')) >= 0) {
      const line = buf.slice(0, i).trim();
      buf = buf.slice(i + 1);
      if (!line) continue;
      let msg;
      try { msg = JSON.parse(line); } catch (e) { continue; }
      if (msg && msg.method === 'session.ready' && msg.params) {
        sock.write(JSON.stringify({ jsonrpc: '2.0', id: msg.id, result: { ok: true } }) + '\n');
      }
    }
  });
  sock.on('error', function () {});
});
readyServer.on('error', function (e) { log('ready socket error:', e.message); });
readyServer.listen(readySock, function () {
  try {
    log('ready.sock created mode=0' + (fs.statSync(readySock).mode & 0o777).toString(8));
    fs.chmodSync(readySock, 0o600);
  } catch (e) {}
});
readyServer.unref();

let connected = false;
const bootWatchdog = setTimeout(function () {
  if (!connected) { log('credential bootstrap timed out'); process.exit(9); }
}, 60000);
bootWatchdog.unref();

let attempts = 0;
function connectBootstrap() {
  if (connected) return;
  const c = net.createConnection(bootSock);
  c.once('connect', function () {
    connected = true;
    clearTimeout(bootWatchdog);
    // The CLI creates this socket; measure it before any chmod so the run log
    // proves the mode it was created with, then lock it down to the owner.
    try {
      log('bootstrap.sock created mode=0' + (fs.statSync(bootSock).mode & 0o777).toString(8));
      fs.chmodSync(bootSock, 0o600);
      log('bootstrap.sock mode=0' + (fs.statSync(bootSock).mode & 0o777).toString(8));
    } catch (e) {
      log('bootstrap.sock chmod failed:', e.message);
    }
    try {
      c.write(JSON.stringify({
        version: 1,
        sessionId: sessionId,
        token: token,
        pid: process.pid,
        bootstrap: {
          version: 1,
          policy: 'fields',
          symmetricKey: { keyId: keyId, keyBase64: keyBase64 },
          asymmetricUnavailable: 'missing-key',
        },
      }) + '\n');
    } finally {
      // The credential handshake is done; restore the umask before the CLI
      // starts running task tools, so their mkdir/files keep normal modes.
      process.umask(initialUmask);
      log('umask restored before task tools: 0' + initialUmask.toString(8));
      // Drop the Buffer copy as soon as the frame is queued. The base64 text
      // only ever exists in this process's memory, and nothing is written to
      // disk or to the log.
      protectorKey.fill(0);
    }
  });
  c.on('data', function () { c.end(); });
  c.on('error', function () {
    if (!connected && attempts < 600) { attempts += 1; setTimeout(connectBootstrap, 50); }
  });
  c.on('close', function () {
    if (!connected && attempts < 600) { attempts += 1; setTimeout(connectBootstrap, 50); }
  });
}
connectBootstrap();

process.env.CODEBUDDY_FORCE_LITE_WB_BUNDLE = '1';
process.env.CODEBUDDY_CONFIG_DIR = dataDir;
process.env.WORKBUDDY_CONFIG_DIR = dataDir;
process.env.WORKBUDDY_USER_DATA_DIR = path.join(dataDir, 'app');
process.env.WORKBUDDY_AT_REST_ENCRYPTION = 'fields';
process.env.CODEBUDDY_SIDECAR_CREDENTIAL_BOOTSTRAP_SOCKET = bootSock;
process.env.CODEBUDDY_SIDECAR_READY_SOCKET = readySock;
process.env.CODEBUDDY_SIDECAR_READY_TOKEN = token;
process.env.CODEBUDDY_SIDECAR_READY_SESSION_ID = sessionId;
process.env.CODEBUDDY_RUNTIME_INSTANCE_ID = instanceId;

process.argv = [process.execPath, cli].concat(process.argv.slice(1));
try {
  require(cli);
} catch (e) {
  log('CLI load failed:', e && e.message);
  process.exit(8);
}
`
