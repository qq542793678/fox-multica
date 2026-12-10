import type { MikaOnboardingLanguage } from "@multica/core/onboarding";

export type MikaContentLang = MikaOnboardingLanguage;

interface LocalizedText {
  en: string;
  zh: string;
  ko: string;
  ja: string;
}

export interface MikaOnboardingDefinition {
  title: string;
  language: MikaContentLang;
}

/**
 * 小精灵's name, description, avatar, permissions, and system instructions are
 * NOT here — they are server constants delivered by `POST /api/agents/mika`.
 * Keeping them out of the client is what lets Multica update 小精灵's prompt by
 * deploying, and stops a client from minting an agent that claims 小精灵's
 * identity.
 *
 * The chat title stays client-side: it names a session this member is opening,
 * in the language they are currently using.
 */
const MIKA_CHAT_TITLE: LocalizedText = {
  en: "Getting started with 小精灵",
  zh: "和 小精灵 开始",
  ko: "小精灵와 시작하기",
  ja: "小精灵 と始める",
};

export function getMikaOnboarding(
  lang: MikaContentLang,
): MikaOnboardingDefinition {
  return {
    title: MIKA_CHAT_TITLE[lang],
    language: lang,
  };
}
