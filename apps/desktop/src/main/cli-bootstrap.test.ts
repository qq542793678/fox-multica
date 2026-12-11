// @vitest-environment node
import { beforeEach, describe, expect, it, vi } from "vitest";

const fetchMock = vi.fn();

vi.mock("electron", () => ({
  app: { getPath: () => "/tmp/cli-bootstrap-test" },
  net: { fetch: (...args: unknown[]) => fetchMock(...args) },
}));

import {
  CLI_RELEASE_PATHS,
  parseChecksums,
  parseReleaseTag,
  resolveCliInstallPlan,
} from "./cli-bootstrap";

const ASSET = "multica-cli-0.14.3-darwin-arm64.tar.gz";
const CHECKSUM = "a".repeat(64);

function jsonResponse(text: string, status = 200) {
  return {
    ok: status >= 200 && status < 300,
    status,
    statusText: status === 404 ? "Not Found" : "OK",
    text: async () => text,
  };
}

function checksumManifest(...names: string[]) {
  return names.map((name) => `${CHECKSUM}  ${name}`).join("\n") + "\n";
}

function requestedUrls(): string[] {
  return fetchMock.mock.calls.map(([url]) => String(url));
}

describe("resolveCliInstallPlan", () => {
  beforeEach(() => {
    fetchMock.mockReset();
  });

  it("resolves the versioned checksums even though the mirror's root checksums.txt 404s", async () => {
    // Mirrors the production 天灵灵 mirror: `<base>/latest` is a plain tag,
    // per-release files live under `<base>/<tag>/`, and the root manifest
    // does not exist. The old implementation requested the root path and
    // failed bootstrap with a 404.
    fetchMock.mockImplementation(async (url: string) => {
      if (url === CLI_RELEASE_PATHS.latestUrl) return jsonResponse("v0.14.3\n");
      if (url === CLI_RELEASE_PATHS.checksumsUrl("v0.14.3")) {
        return jsonResponse(checksumManifest(ASSET));
      }
      return jsonResponse("not found", 404);
    });

    await expect(resolveCliInstallPlan("darwin", "arm64")).resolves.toEqual({
      releaseTag: "v0.14.3",
      assetName: ASSET,
      expectedChecksum: CHECKSUM,
      url: `${CLI_RELEASE_PATHS.latestUrl.replace(/\/latest$/, "")}/v0.14.3/${ASSET}`,
    });

    const urls = requestedUrls();
    expect(urls).toContain("https://tianlingling.bangbangtown.cn/downloads/cli/latest");
    expect(urls).toContain(
      "https://tianlingling.bangbangtown.cn/downloads/cli/v0.14.3/checksums.txt",
    );
    // Regression: the root manifest must never be requested.
    expect(urls).not.toContain(
      "https://tianlingling.bangbangtown.cn/downloads/cli/checksums.txt",
    );
  });

  it("accepts pre-release tags from latest", async () => {
    fetchMock.mockImplementation(async (url: string) => {
      if (url === CLI_RELEASE_PATHS.latestUrl) return jsonResponse("v0.14.3-rc.1");
      return jsonResponse(checksumManifest(ASSET));
    });

    await expect(resolveCliInstallPlan("darwin", "arm64")).resolves.toMatchObject({
      releaseTag: "v0.14.3-rc.1",
      url: `https://tianlingling.bangbangtown.cn/downloads/cli/v0.14.3-rc.1/${ASSET}`,
    });
  });

  it("fails closed when latest cannot be fetched", async () => {
    fetchMock.mockResolvedValue(jsonResponse("nope", 404));

    await expect(resolveCliInstallPlan("darwin", "arm64")).rejects.toThrow(
      /latest fetch failed: 404/,
    );
    expect(requestedUrls()).toEqual([CLI_RELEASE_PATHS.latestUrl]);
  });

  it("rejects a tag that could escape the release directory", async () => {
    fetchMock.mockResolvedValue(jsonResponse("../../etc/passwd"));

    await expect(resolveCliInstallPlan("darwin", "arm64")).rejects.toThrow(
      /unexpected release tag/,
    );
    expect(requestedUrls()).toEqual([CLI_RELEASE_PATHS.latestUrl]);
  });

  it("refuses a release that publishes no archive for this platform", async () => {
    fetchMock.mockImplementation(async (url: string) => {
      if (url === CLI_RELEASE_PATHS.latestUrl) return jsonResponse("v0.14.3");
      return jsonResponse(checksumManifest("multica-cli-0.14.3-linux-amd64.tar.gz"));
    });

    await expect(resolveCliInstallPlan("darwin", "arm64")).rejects.toThrow(
      /no release asset found for current platform: -darwin-arm64\.tar\.gz/,
    );
  });
});

describe("parseReleaseTag", () => {
  it.each(["v0.14.3", "0.14.3", "v1.0.0-rc.2", " v0.14.3\n"])(
    "accepts %s",
    (tag) => {
      expect(parseReleaseTag(tag)).toBe(tag.trim());
    },
  );

  it.each(["", "latest", "v0.14", "v0.14.3/../../x", "v0.14.3?x=1"])(
    "rejects %s",
    (tag) => {
      expect(() => parseReleaseTag(tag)).toThrow(/unexpected release tag/);
    },
  );
});

describe("parseChecksums", () => {
  it("maps filenames to lowercase sha256 and ignores blank or malformed lines", () => {
    const manifest = [
      `${"A".repeat(64)}  ${ASSET}`,
      "",
      "not-a-checksum  other.tar.gz",
      `${"b".repeat(64)} *multica_legacy.tar.gz`,
    ].join("\n");

    expect(parseChecksums(manifest)).toEqual(
      new Map([
        [ASSET, "a".repeat(64)],
        ["multica_legacy.tar.gz", "b".repeat(64)],
      ]),
    );
  });
});
