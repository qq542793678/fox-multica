import { render } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import museappLogo from "./museapp-logo.svg";
import workbuddyLogo from "./workbuddy-logo.svg";
import { ProviderLogo } from "./provider-logo";

// Vite inlines a small SVG as a data: URL and Next hands back a { src } object,
// so the test compares against the imported asset itself rather than a filename.
const museappSrc = typeof museappLogo === "string" ? museappLogo : museappLogo.src;
const workbuddySrc = typeof workbuddyLogo === "string" ? workbuddyLogo : workbuddyLogo.src;

describe("ProviderLogo", () => {
  it("draws the Muse app mark rather than the generic fallback", () => {
    const { container } = render(<ProviderLogo provider="museapp" className="h-4 w-4" />);
    const img = container.querySelector("img");
    expect(img).not.toBeNull();
    expect(img?.getAttribute("src")).toBe(museappSrc);
  });

  it("draws the official WorkBuddy mark", () => {
    const { container } = render(<ProviderLogo provider="workbuddy" className="h-4 w-4" />);
    const img = container.querySelector("img");
    expect(img).not.toBeNull();
    expect(img?.getAttribute("src")).toBe(workbuddySrc);
  });

  it("still falls back for a provider it has no mark for", () => {
    const { container } = render(<ProviderLogo provider="no-such-provider" />);
    expect(container.querySelector("img")).toBeNull();
    expect(container.querySelector("svg")).not.toBeNull();
  });
});
