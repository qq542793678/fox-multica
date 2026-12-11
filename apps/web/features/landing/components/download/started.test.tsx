import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { createEnDict } from "../../i18n/en";
import { DownloadStarted } from "./started";

vi.mock("../../i18n", () => ({
  useLocale: () => ({ t: { download: createEnDict().download } }),
}));

vi.mock("../../utils/use-github-stars", () => ({
  useGithubStars: () => null,
  formatStarCount: (count: number) => String(count),
}));

const dict = createEnDict().download.started;

describe("DownloadStarted", () => {
  it("opens the installed 地灵灵 app over the dll:// scheme", () => {
    render(
      <DownloadStarted
        downloadKey="macArm64Dmg"
        href="https://downloads.test/mac-arm64.dmg"
        onBack={() => {}}
      />,
    );

    expect(
      screen.getByRole("link", { name: dict.signIn.open }),
    ).toHaveAttribute("href", "dll://open");
  });
});
