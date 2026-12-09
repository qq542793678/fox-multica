/**
 * One switch for every "download the desktop app" entry: the landing hero
 * CTA, the login-card prompt, and the onboarding welcome prompt.
 *
 * The desktop client is not built yet, so this defaults to off. Build the web
 * image with `NEXT_PUBLIC_DOWNLOADS_ENABLED=1` to turn all three on together.
 */
export function downloadsEnabled(): boolean {
  return process.env.NEXT_PUBLIC_DOWNLOADS_ENABLED === "1";
}
