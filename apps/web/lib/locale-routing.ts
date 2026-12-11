import {
  DEFAULT_LOCALE,
  matchLocale,
  SUPPORTED_LOCALES,
  type SupportedLocale,
} from "@multica/core/i18n";

export const MULTICA_LOCALE_HEADER = "x-multica-locale";

export function isSupportedLocale(
  value: string | null,
): value is SupportedLocale {
  return (
    value !== null &&
    (SUPPORTED_LOCALES as readonly string[]).includes(value)
  );
}

// A remembered language choice wins; everyone else gets the product default.
// The deployment is Chinese-first, so the browser's Accept-Language no longer
// decides the app language: an English-UI browser still opens 天灵灵 in
// Chinese until the member picks a language in Settings (which persists the
// cookie and the account's `user.language`).
export function resolveLocaleFromSignals({
  cookieLocale,
}: {
  cookieLocale?: string | null;
}): SupportedLocale {
  if (cookieLocale) return matchLocale([cookieLocale]);
  return DEFAULT_LOCALE;
}
