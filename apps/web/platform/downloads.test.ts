import { afterEach, describe, expect, it, vi } from "vitest";
import { downloadsEnabled } from "./downloads";

describe("downloadsEnabled", () => {
  afterEach(() => vi.unstubAllEnvs());

  it("stays off by default", () => {
    expect(downloadsEnabled()).toBe(false);
  });

  it("turns on for every download entry when the build sets the switch", () => {
    vi.stubEnv("NEXT_PUBLIC_DOWNLOADS_ENABLED", "1");
    expect(downloadsEnabled()).toBe(true);
  });
});
