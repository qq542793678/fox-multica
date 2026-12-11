import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { configStore } from "@multica/core/config";
import { CliSection } from "./cli-section";

vi.mock("../../i18n", () => ({
  useLocale: () => ({
    t: {
      download: {
        cli: {
          title: "Prefer the CLI?",
          sub: "For servers and headless setups.",
          installLabel: "Install",
          platformGroup: "Choose your platform",
          platformMacosLinux: "macOS / Linux",
          platformWindows: "Windows",
          startLabel: "Start daemon",
          copyLabel: "Copy",
          copiedLabel: "Copied",
        },
      },
    },
  }),
}));

const WINDOWS_CMD =
  "irm https://raw.githubusercontent.com/multica-ai/multica/main/scripts/install.ps1 | iex";

describe("CliSection", () => {
  afterEach(() => {
    configStore.setState({
      daemonConfigStatus: "loading",
      daemonSetupTarget: "unknown",
      daemonServerUrl: "",
      daemonAppUrl: "",
    });
  });

  // The switch itself is covered in @multica/views; this checks the landing
  // dictionary is wired into it and the daemon block stays shared.
  it("wires the platform switch into the install block", async () => {
    const user = userEvent.setup();
    render(<CliSection />);

    await user.click(screen.getByRole("tab", { name: "Windows" }));

    expect(screen.getByText(WINDOWS_CMD)).toBeInTheDocument();
    expect(screen.getByText("multica setup")).toBeInTheDocument();
  });

  it("shows the self-hosted setup command instead of the cloud one", () => {
    configStore.setState({
      daemonConfigStatus: "ready",
      daemonSetupTarget: "self_host",
      daemonServerUrl: "https://api.example.com",
      daemonAppUrl: "https://app.example.com",
    });

    render(<CliSection />);

    expect(
      screen.getByText(
        "multica setup self-host --server-url https://api.example.com --app-url https://app.example.com",
      ),
    ).toBeInTheDocument();
    expect(screen.queryByText("multica setup")).not.toBeInTheDocument();
  });
});
