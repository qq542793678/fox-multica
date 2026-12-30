import { existsSync, renameSync } from "fs";

export type UserDataMigrationResult =
  | "migrated"
  | "target-exists"
  | "no-legacy"
  | "failed";

/**
 * One-time move of the packaged userData directory after the client's display
 * name changed (地灵灵 -> 天灵灵). Electron derives the default userData path
 * from the app name, so without this the updated app would start with a fresh
 * profile (logged out, lost window/theme/updater preferences and cached voice
 * models) while the old directory sits unused.
 *
 * The move is a plain rename inside the same appData directory (same volume)
 * and runs before `requestSingleInstanceLock()` so the lock file follows the
 * profile. If the new directory already exists it wins untouched. If the move
 * fails (legacy profile still in use by a running old build, locked files on
 * Windows) the legacy directory is left alone and the app starts fresh rather
 * than copying a possibly-live profile into a divergent one.
 */
export function migrateLegacyUserData(
  legacyPath: string,
  targetPath: string,
): UserDataMigrationResult {
  if (legacyPath === targetPath) return "no-legacy";
  if (existsSync(targetPath)) return "target-exists";
  if (!existsSync(legacyPath)) return "no-legacy";
  try {
    renameSync(legacyPath, targetPath);
    return "migrated";
  } catch (error) {
    console.warn(
      `[user-data] failed to migrate ${legacyPath} -> ${targetPath}:`,
      error,
    );
    return "failed";
  }
}
