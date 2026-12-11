export type SupportedLocale =
  | "en"
  | "zh-Hans"
  | "zh-Hant"
  | "ko"
  | "ja"
  | "fr"
  | "es"
  | "ru"
  | "pt-BR";

export const SUPPORTED_LOCALES: SupportedLocale[] = [
  "en",
  "zh-Hans",
  "zh-Hant",
  "ko",
  "ja",
  "fr",
  "es",
  "ru",
  "pt-BR",
];
// 天灵灵 is a Chinese-first deployment: a member who has not picked a
// language gets Simplified Chinese. Only an explicit choice (cookie,
// localStorage, or the account's `user.language`) overrides it.
export const DEFAULT_LOCALE: SupportedLocale = "zh-Hans";

export type LocaleResources = Record<string, Record<string, unknown>>;

export interface LocaleAdapter {
  getUserChoice(): string | null;
  getSystemPreferences(): string[];
  persist(locale: SupportedLocale): void;
}
