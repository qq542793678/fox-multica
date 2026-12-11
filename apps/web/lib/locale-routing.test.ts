import { describe, expect, it } from "vitest";
import {
  isSupportedLocale,
  resolveLocaleFromSignals,
} from "./locale-routing";

describe("locale routing", () => {
  it("accepts only app-supported locale identifiers", () => {
    expect(isSupportedLocale("en")).toBe(true);
    expect(isSupportedLocale("zh-Hans")).toBe(true);
    expect(isSupportedLocale("ko")).toBe(true);
    expect(isSupportedLocale("ja")).toBe(true);
    expect(isSupportedLocale("zh")).toBe(false);
    expect(isSupportedLocale(null)).toBe(false);
  });

  it("normalizes legacy landing zh cookies to the app locale", () => {
    expect(resolveLocaleFromSignals({ cookieLocale: "zh" })).toBe("zh-Hans");
  });

  it("keeps the language the visitor picked", () => {
    expect(resolveLocaleFromSignals({ cookieLocale: "en" })).toBe("en");
    expect(resolveLocaleFromSignals({ cookieLocale: "ko" })).toBe("ko");
    expect(resolveLocaleFromSignals({ cookieLocale: "ja-JP" })).toBe("ja");
  });

  it("defaults to Simplified Chinese when no choice is stored", () => {
    expect(resolveLocaleFromSignals({})).toBe("zh-Hans");
    expect(resolveLocaleFromSignals({ cookieLocale: null })).toBe("zh-Hans");
    expect(resolveLocaleFromSignals({ cookieLocale: "" })).toBe("zh-Hans");
  });
});
