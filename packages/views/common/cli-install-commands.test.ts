// @vitest-environment node
import { describe, expect, it } from "vitest";
import {
  CLI_INSTALL_COMMANDS,
  cliInstallCommands,
  cliMirrorGuideUrl,
} from "./cli-install-commands";

describe("cliInstallCommands", () => {
  it("keeps the public GitHub commands when no mirror is configured", () => {
    expect(cliInstallCommands("")).toBe(CLI_INSTALL_COMMANDS);
    expect(cliInstallCommands("   ")).toBe(CLI_INSTALL_COMMANDS);
  });

  it("points at the operator-hosted scripts and trims trailing slashes", () => {
    expect(cliInstallCommands("https://downloads.example.com/cli///")).toEqual({
      macosLinux:
        "curl -fsSL https://downloads.example.com/cli/install | bash",
      windows: "irm https://downloads.example.com/cli/install.ps1 | iex",
    });
  });

  it("falls back to GitHub for a half-configured non-http value", () => {
    expect(cliInstallCommands("/downloads/cli")).toBe(CLI_INSTALL_COMMANDS);
    expect(cliInstallCommands("ftp://downloads.example.com/cli")).toBe(
      CLI_INSTALL_COMMANDS,
    );
  });
});

describe("cliMirrorGuideUrl", () => {
  it("points at the guide published beside a mirror's installers", () => {
    expect(cliMirrorGuideUrl("https://downloads.example.com/cli///")).toBe(
      "https://downloads.example.com/cli/CONNECT.md",
    );
  });

  it("returns empty for missing or half-configured mirrors", () => {
    expect(cliMirrorGuideUrl("")).toBe("");
    expect(cliMirrorGuideUrl("   ")).toBe("");
    expect(cliMirrorGuideUrl("/downloads/cli")).toBe("");
    expect(cliMirrorGuideUrl("ftp://downloads.example.com/cli")).toBe("");
  });
});
