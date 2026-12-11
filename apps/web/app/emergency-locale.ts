import { matchLocale, type SupportedLocale } from "@multica/core/i18n";
import { createBrowserCookieLocaleAdapter } from "@multica/core/i18n/browser";

// Last-resort locale for the emergency boundary: only an explicit choice
// counts. The product default (Simplified Chinese) applies otherwise, in step
// with the app's locale resolution.
export function resolveEmergencyLocale(): SupportedLocale {
  const adapter = createBrowserCookieLocaleAdapter();
  let cookieLocale: string | null = null;

  try {
    cookieLocale = adapter.getUserChoice();
  } catch {
    // A blocked cookie should not be able to break the last-resort UI.
  }

  return matchLocale(cookieLocale ? [cookieLocale] : []);
}
