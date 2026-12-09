import { describe, expect, it } from "vitest";
import { locales, localeLabels } from "./types";

describe("landing language switcher", () => {
  it("offers only English and Simplified Chinese while ja/ko copy is kept", () => {
    expect(locales).toEqual(["en", "zh-Hans"]);
    for (const locale of locales) expect(localeLabels[locale]).toBeTruthy();
  });
});
