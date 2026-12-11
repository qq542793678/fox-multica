// @vitest-environment node
import { describe, expect, it } from "vitest";
import { CLI_INSTALL_COMMANDS, cliInstallCommands } from "./cli-install-commands";

describe("cliInstallCommands", () => {
  it("keeps the public GitHub commands when no mirror is configured", () => {
    expect(cliInstallCommands("")).toBe(CLI_INSTALL_COMMANDS);
    expect(cliInstallCommands("   ")).toBe(CLI_INSTALL_COMMANDS);
  });

  it("points at the operator-hosted scripts and trims trailing slashes", () => {
    expect(cliInstallCommands("https://downloads.example.com/cli///")).toEqual({
      macosLinux:
        "curl -fsSL https://downloads.example.com/cli/install.sh | bash",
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
