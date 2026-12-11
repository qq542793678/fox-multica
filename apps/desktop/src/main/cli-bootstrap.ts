import { app, net } from "electron";
import { execFile } from "child_process";
import { createHash } from "crypto";
import { createReadStream, createWriteStream, existsSync } from "fs";
import { chmod, mkdir, rename, rm } from "fs/promises";
import { join, dirname } from "path";
import { pipeline } from "stream/promises";
import { tmpdir } from "os";
import { Readable } from "stream";

import { selectPlatformReleaseAssetName } from "./cli-release-asset";

// Desktop prefers the bundled `multica` CLI shipped inside the app for
// same-repo builds, but it can also repair or bootstrap a managed copy in
// userData on first launch when the bundled binary is missing or unusable.
//
// The mirror is the operator-hosted 天灵灵 installer base (verified
// 2026-12-11). Its layout mirrors scripts/install.sh:
//
//   <base>/latest                     → the current release tag, e.g. `v0.14.3`
//   <base>/<tag>/checksums.txt        → sha256 manifest for that release
//   <base>/<tag>/multica-cli-*.tar.gz → the archives themselves
//
// There is deliberately no `<base>/checksums.txt`: the mirror publishes
// per-release directories only, so a root lookup 404s (QA reproduced this on
// 2026-12-11). Every install therefore resolves `latest` first and stays
// version-pinned for the whole download.
//
// Never point this at the upstream multica-ai GitHub release — that would
// install a Multica-branded CLI against the 地灵灵 server.
const CLI_INSTALL_BASE = "https://tianlingling.bangbangtown.cn/downloads/cli";

interface CliReleasePaths {
  latestUrl: string;
  checksumsUrl: (releaseTag: string) => string;
  assetUrl: (releaseTag: string, assetName: string) => string;
}

export const CLI_RELEASE_PATHS: CliReleasePaths = {
  latestUrl: `${CLI_INSTALL_BASE}/latest`,
  checksumsUrl: (releaseTag) => `${CLI_INSTALL_BASE}/${releaseTag}/checksums.txt`,
  assetUrl: (releaseTag, assetName) => `${CLI_INSTALL_BASE}/${releaseTag}/${assetName}`,
};

// A mirror publishes a release tag (`v0.14.3`, or a pre-release such as
// `v0.14.3-rc.1`). Validate before it is interpolated into a URL so a
// malformed or hostile `latest` file can never escape the release directory.
const RELEASE_TAG_PATTERN = /^v?\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$/;

export function parseReleaseTag(text: string): string {
  const tag = text.trim();
  if (!RELEASE_TAG_PATTERN.test(tag)) {
    throw new Error(
      `unexpected release tag from ${CLI_RELEASE_PATHS.latestUrl}: ${JSON.stringify(tag)}`,
    );
  }
  return tag;
}

function binaryName(): string {
  return process.platform === "win32" ? "multica.exe" : "multica";
}

export function managedCliPath(): string {
  return join(app.getPath("userData"), "bin", binaryName());
}

function run(cmd: string, args: string[], cwd?: string): Promise<void> {
  return new Promise((resolve, reject) => {
    execFile(cmd, args, { cwd }, (err) => (err ? reject(err) : resolve()));
  });
}

async function downloadToFile(url: string, dest: string): Promise<void> {
  const res = await net.fetch(url, { redirect: "follow" });
  if (!res.ok || !res.body) {
    throw new Error(`download failed: ${res.status} ${res.statusText}`);
  }
  await mkdir(dirname(dest), { recursive: true });
  // Electron's net.fetch returns a web ReadableStream; adapt to a Node stream for pipeline.
  const nodeStream = Readable.fromWeb(res.body as Parameters<typeof Readable.fromWeb>[0]);
  await pipeline(nodeStream, createWriteStream(dest));
}

// Fetch goreleaser's published checksums.txt and parse it into a
// filename → sha256 lookup. Format is `<hex>  <filename>` per line.
async function fetchText(url: string, what: string): Promise<string> {
  const res = await net.fetch(url, { redirect: "follow" });
  if (!res.ok) {
    throw new Error(`${what} fetch failed: ${res.status} ${res.statusText}`);
  }
  return res.text();
}

// Parse goreleaser's published checksums.txt into a filename → sha256 lookup.
// Format is `<hex>  <filename>` per line.
export function parseChecksums(text: string): Map<string, string> {
  const map = new Map<string, string>();
  for (const rawLine of text.split("\n")) {
    const line = rawLine.trim();
    if (!line) continue;
    const match = line.match(/^([a-f0-9]{64})\s+\*?(\S+)$/i);
    if (match) map.set(match[2], match[1].toLowerCase());
  }
  return map;
}

export interface CliInstallPlan {
  releaseTag: string;
  assetName: string;
  expectedChecksum: string;
  url: string;
}

/**
 * Resolve everything needed to install one CLI release: the tag published at
 * `<base>/latest`, that release's checksums manifest, and the archive URL for
 * this platform. The mirror has no root `checksums.txt` (it 404s), so the
 * version must be resolved first — requesting the root path would make the
 * fallback bootstrap fail even though the mirror is healthy.
 */
export async function resolveCliInstallPlan(
  platform: NodeJS.Platform = process.platform,
  arch: string = process.arch,
): Promise<CliInstallPlan> {
  const releaseTag = parseReleaseTag(
    await fetchText(CLI_RELEASE_PATHS.latestUrl, "latest"),
  );
  const checksums = parseChecksums(
    await fetchText(CLI_RELEASE_PATHS.checksumsUrl(releaseTag), "checksums.txt"),
  );
  const assetName = selectPlatformReleaseAssetName(checksums.keys(), platform, arch);
  const expectedChecksum = checksums.get(assetName);
  if (!expectedChecksum) {
    throw new Error(
      `no checksum for ${assetName} in checksums.txt — refusing to install unverified binary`,
    );
  }
  return {
    releaseTag,
    assetName,
    expectedChecksum,
    url: CLI_RELEASE_PATHS.assetUrl(releaseTag, assetName),
  };
}

async function sha256OfFile(path: string): Promise<string> {
  const hash = createHash("sha256");
  await pipeline(createReadStream(path), hash);
  return hash.digest("hex");
}

async function verifyChecksum(
  archivePath: string,
  assetName: string,
  expected: string,
): Promise<void> {
  const actual = await sha256OfFile(archivePath);
  if (actual.toLowerCase() !== expected) {
    throw new Error(
      `checksum mismatch for ${assetName}: expected ${expected}, got ${actual}`,
    );
  }
}

async function extractArchive(archive: string, dest: string): Promise<void> {
  await mkdir(dest, { recursive: true });
  // Modern OSes all ship a `tar` that auto-detects tar.gz and zip:
  // - macOS/Linux: GNU tar or bsdtar
  // - Windows 10+: bsdtar is bundled as `tar.exe` since build 17063
  await run("tar", ["-xf", archive, "-C", dest]);
}

async function installFresh(): Promise<string> {
  const target = managedCliPath();
  const { assetName, expectedChecksum, url } = await resolveCliInstallPlan();

  const workDir = join(tmpdir(), `multica-cli-${Date.now()}`);
  await mkdir(workDir, { recursive: true });

  try {
    const archivePath = join(workDir, assetName);
    console.log(`[cli-bootstrap] downloading ${url}`);
    await downloadToFile(url, archivePath);

    console.log(`[cli-bootstrap] verifying ${assetName} against checksums.txt`);
    await verifyChecksum(archivePath, assetName, expectedChecksum);

    console.log(`[cli-bootstrap] extracting ${assetName}`);
    await extractArchive(archivePath, workDir);

    const extractedBin = join(workDir, binaryName());
    if (!existsSync(extractedBin)) {
      throw new Error(
        `archive ${assetName} did not contain ${binaryName()} at its root`,
      );
    }

    await mkdir(dirname(target), { recursive: true });
    await rm(target, { force: true }).catch(() => {});
    await rename(extractedBin, target);
    await chmod(target, 0o755);

    // macOS: ad-hoc sign so spawning the child never hits a gatekeeper quirk.
    // Non-fatal: unsigned binaries still execute when the parent app is trusted.
    if (process.platform === "darwin") {
      await run("codesign", ["-s", "-", "--force", target]).catch((err) => {
        console.warn("[cli-bootstrap] ad-hoc codesign failed:", err);
      });
    }

    console.log(`[cli-bootstrap] installed CLI at ${target}`);
    return target;
  } finally {
    await rm(workDir, { recursive: true, force: true }).catch(() => {});
  }
}

/**
 * Returns the path to a usable `multica` binary. If one is already present at
 * the managed userData location, returns it immediately. Otherwise downloads
 * the latest release asset for the current platform and installs it.
 */
export async function ensureManagedCli(
  options: { forceInstall?: boolean } = {},
): Promise<string> {
  const target = managedCliPath();
  if (existsSync(target) && !options.forceInstall) return target;
  return installFresh();
}
