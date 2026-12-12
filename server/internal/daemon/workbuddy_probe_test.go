package daemon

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

// workBuddyFixture stages a fake WorkBuddy.app plus the sign-in state the
// registration gate expects. The Electron binary is a shell script because the
// gate only needs it to answer `--version` for the bundled CLI and `-e` for the
// storage binding probe; a real WorkBuddy install is never touched.
type workBuddyFixture struct {
	electron string
	plist    string
}

func newWorkBuddyFixture(t *testing.T, appVersion string) workBuddyFixture {
	t.Helper()
	app := filepath.Join(t.TempDir(), "WorkBuddy.app")
	root := filepath.Join(app, "Contents")
	electron := filepath.Join(root, "MacOS", "Electron")
	cli := filepath.Join(root, "Resources", "app.asar.unpacked", "cli", "bin", "codebuddy")
	for _, name := range []string{electron, cli} {
		if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	script := `#!/bin/sh
if [ "$1" = "-e" ]; then
  printf '%s\n' '{"version":1,"keyId":"9127dea1b44020a7"}'
  exit 0
fi
printf '%s\n' '2.181.0'
`
	if err := os.WriteFile(electron, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cli, nil, 0o700); err != nil {
		t.Fatal(err)
	}
	plist := filepath.Join(root, "Info.plist")
	fixture := workBuddyFixture{electron: electron, plist: plist}
	fixture.setAppVersion(t, appVersion)

	home := t.TempDir()
	t.Setenv("HOME", home)
	dataDir := filepath.Join(home, ".workbuddy")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	keyblob := `{"version":1,"keyId":"fb9cc65cf222b27c","slots":[{"type":"static-v1","protectorKeyId":"9127dea1b44020a7","wrapped":"AAAA"}]}`
	if err := os.WriteFile(filepath.Join(dataDir, "keyblob"), []byte(keyblob), 0o600); err != nil {
		t.Fatal(err)
	}
	return fixture
}

func (f workBuddyFixture) setAppVersion(t *testing.T, version string) {
	t.Helper()
	plist := `<?xml version="1.0"?><plist version="1.0"><dict><key>CFBundleShortVersionString</key><string>` +
		version + `</string></dict></plist>`
	if err := os.WriteFile(f.plist, []byte(plist), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestQAWorkBuddyKnownDowngradeDemotes is the regression for a confirmed app
// version rejection being reported as a transient probe failure: the registered
// runtime stayed online and kept claiming tasks it could not run.
func TestQAWorkBuddyKnownDowngradeDemotes(t *testing.T) {
	fixture := newWorkBuddyFixture(t, "5.12.2")
	daemon := &Daemon{logger: slog.New(slog.NewTextHandler(io.Discard, nil)), agentVersions: map[string]string{}}
	probe := daemon.probeBuiltinRuntime(context.Background(), "workbuddy", AgentEntry{Path: fixture.electron})
	if !strings.Contains(probe.reason, "below the required") {
		t.Fatalf("unexpected rejection reason %q", probe.reason)
	}
	if !demotableBuiltinProbeVerdict(probe.verdict) {
		t.Fatalf("known downgrade cannot demote previously registered runtime: verdict=%v reason=%q", probe.verdict, probe.reason)
	}
}

// TestWorkBuddyDowngradeDemotesAndUpgradeRecovers covers the whole lifecycle:
// a supported install registers, a confirmed downgrade demotes the registered
// runtime without waiting out the transient retry, and restoring the supported
// version clears the hold and registers it again.
func TestWorkBuddyDowngradeDemotesAndUpgradeRecovers(t *testing.T) {
	stubProbeRetry(t, time.Millisecond, 0)
	fixture := newWorkBuddyFixture(t, "5.12.3")
	d := freshDaemon("")
	d.cfg.Agents = map[string]AgentEntry{"workbuddy": {Path: fixture.electron}}

	runtimes, demotable, unavailable := d.detectBuiltinRuntimes(context.Background())
	if len(runtimes) != 1 || runtimes[0]["type"] != "workbuddy" || runtimes[0]["version"] != "2.181.0" {
		t.Fatalf("supported install did not register: runtimes=%v demotable=%v unavailable=%v", runtimes, demotable, unavailable)
	}

	fixture.setAppVersion(t, "5.12.2")
	runtimes, demotable, unavailable = d.detectBuiltinRuntimes(context.Background())
	if len(runtimes) != 0 {
		t.Fatalf("downgraded install stayed registered: %v", runtimes)
	}
	if _, ok := unavailable["workbuddy"]; ok {
		t.Fatalf("confirmed downgrade was treated as transient: %v", unavailable)
	}
	verdict, ok := demotable["workbuddy"]
	if !ok {
		t.Fatalf("confirmed downgrade produced no demotion: demotable=%v unavailable=%v", demotable, unavailable)
	}
	if !strings.Contains(verdict.reason, "below the required 5.12.3") {
		t.Fatalf("demotion reason = %q", verdict.reason)
	}

	d.mu.Lock()
	d.markProvidersDemotedLocked(demotable)
	held := d.providerDemotedLocked("workbuddy")
	d.mu.Unlock()
	if !held {
		t.Fatal("demotion record was not stored; a register already in flight could revive the runtime")
	}

	fixture.setAppVersion(t, "5.12.3")
	runtimes, demotable, unavailable = d.detectBuiltinRuntimes(context.Background())
	if len(runtimes) != 1 || runtimes[0]["type"] != "workbuddy" {
		t.Fatalf("supported version did not recover: runtimes=%v demotable=%v unavailable=%v", runtimes, demotable, unavailable)
	}
	d.mu.Lock()
	held = d.providerDemotedLocked("workbuddy")
	d.mu.Unlock()
	if held {
		t.Fatal("demotion hold survived recovery; converge would keep refusing the register")
	}
}
