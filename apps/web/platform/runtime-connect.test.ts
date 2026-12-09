import { afterEach, describe, expect, it, vi } from "vitest";
import { runtimeConnectEnabled } from "./runtime-connect";

describe("runtimeConnectEnabled", () => {
  afterEach(() => vi.unstubAllEnvs());

  it("stays off by default", () => {
    expect(runtimeConnectEnabled()).toBe(false);
  });

  it("turns on the interactive fork when the build sets the switch", () => {
    vi.stubEnv("NEXT_PUBLIC_RUNTIME_CONNECT_ENABLED", "1");
    expect(runtimeConnectEnabled()).toBe(true);
  });
});
