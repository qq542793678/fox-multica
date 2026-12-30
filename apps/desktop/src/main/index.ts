// Main-process entry. Keep this file — and everything it imports statically —
// small: on Windows and Linux the OS starts a new process for every
// dll:// link, and that process only has to hand the link to the running
// instance (Electron's `second-instance` event) and quit. Anything imported
// here is paid on every link click, so the application itself lives in
// main-app.ts and is loaded only once this process holds the
// single-instance lock.
import { app } from "electron";
import { join } from "path";
import { migrateLegacyUserData } from "./user-data-migration";

// --- Dev / production isolation -------------------------------------------
// Give dev mode a separate app name and userData path so it gets its own
// single-instance lock file and doesn't conflict with the packaged production
// app. Must run BEFORE requestSingleInstanceLock() because the lock location
// is derived from the userData path. (Same approach VS Code uses for
// Stable / Insiders coexistence.)

// DESKTOP_APP_SUFFIX lets parallel worktrees run dev Electron side-by-side
// without fighting for the shared single-instance lock. The suffix is
// appended to the app name + userData path, so each worktree gets its own
// lock file. Default (no env var) keeps behavior unchanged — the common
// single-worktree case still lands at "天灵灵 Canary".
const DEV_APP_NAME = process.env.DESKTOP_APP_SUFFIX
  ? `天灵灵 Canary ${process.env.DESKTOP_APP_SUFFIX}`
  : "天灵灵 Canary";

// The packaged app was previously named 地灵灵. Its userData directory is
// moved to the new name once, before the single-instance lock is taken, so
// existing users keep their profile and login after updating. Dev profiles
// are disposable and never migrated (a worktree running an older branch may
// still be using its Canary directory).
const APP_NAME = app.isPackaged ? "天灵灵" : DEV_APP_NAME;
const USER_DATA_PATH = join(app.getPath("appData"), APP_NAME);

if (app.isPackaged) {
  migrateLegacyUserData(join(app.getPath("appData"), "地灵灵"), USER_DATA_PATH);
}

// Pin the production app name in code. Electron's Linux WM_CLASS is set from
// app.getName() when the first BrowserWindow is realized; the packaged ASAR's
// package.json `productName` already steers app.getName() to "天灵灵", but
// anchoring it here makes WM_CLASS ↔ StartupWMClass (declared in
// electron-builder.yml) survive a regression in productName / the build
// pipeline. Must run before requestSingleInstanceLock().
app.setName(APP_NAME);
app.setPath("userData", USER_DATA_PATH);

// --- Single instance lock ------------------------------------------------

if (!app.requestSingleInstanceLock()) {
  app.quit();
} else {
  // The main process is built as CommonJS, so this compiles to
  // `Promise.resolve().then(() => require(...))`: main-app loads synchronously
  // in a microtask, before Electron delivers any app event, and its
  // pre-`ready` listeners (`open-url`, `second-instance`) are still registered
  // in time. An ESM build would load it asynchronously and lose that
  // guarantee. A load failure is rethrown as an uncaught
  // exception so it surfaces the same way a throw in this file would.
  import("./main-app").catch((error: unknown) => {
    process.nextTick(() => {
      throw error;
    });
  });
}
