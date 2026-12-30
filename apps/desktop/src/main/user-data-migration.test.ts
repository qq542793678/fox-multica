// @vitest-environment node
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "fs";
import { tmpdir } from "os";
import { join } from "path";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { migrateLegacyUserData } from "./user-data-migration";

describe("migrateLegacyUserData", () => {
  let root: string;

  beforeEach(() => {
    root = mkdtempSync(join(tmpdir(), "dll-user-data-"));
  });

  afterEach(() => {
    rmSync(root, { recursive: true, force: true });
    vi.restoreAllMocks();
  });

  it("moves the legacy profile directory to the new name", () => {
    const legacy = join(root, "地灵灵");
    const target = join(root, "天灵灵");
    mkdirSync(legacy);
    writeFileSync(join(legacy, "Preferences"), "keep-me");

    expect(migrateLegacyUserData(legacy, target)).toBe("migrated");
    expect(existsSync(legacy)).toBe(false);
    expect(readFileSync(join(target, "Preferences"), "utf8")).toBe("keep-me");
  });

  it("does nothing when the new directory already exists", () => {
    const legacy = join(root, "地灵灵");
    const target = join(root, "天灵灵");
    mkdirSync(legacy);
    writeFileSync(join(legacy, "Preferences"), "legacy");
    mkdirSync(target);
    writeFileSync(join(target, "Preferences"), "current");

    expect(migrateLegacyUserData(legacy, target)).toBe("target-exists");
    expect(readFileSync(join(target, "Preferences"), "utf8")).toBe("current");
    expect(readFileSync(join(legacy, "Preferences"), "utf8")).toBe("legacy");
  });

  it("does nothing when there is no legacy directory", () => {
    const legacy = join(root, "地灵灵");
    const target = join(root, "天灵灵");

    expect(migrateLegacyUserData(legacy, target)).toBe("no-legacy");
    expect(existsSync(target)).toBe(false);
  });

  it("leaves the legacy directory untouched when the move fails", () => {
    const legacy = join(root, "地灵灵");
    mkdirSync(legacy);
    writeFileSync(join(legacy, "Preferences"), "legacy");
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});

    // A target path inside a regular file cannot be created by rename.
    const blocker = join(root, "blocker");
    writeFileSync(blocker, "");

    expect(
      migrateLegacyUserData(legacy, join(blocker, "天灵灵")),
    ).toBe("failed");
    expect(readFileSync(join(legacy, "Preferences"), "utf8")).toBe("legacy");
    expect(warn).toHaveBeenCalled();
  });
});
