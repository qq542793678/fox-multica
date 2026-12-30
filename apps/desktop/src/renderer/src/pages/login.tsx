import { LoginPage } from "@multica/views/auth";
import { DragStrip } from "@multica/views/platform";
import { MulticaIcon } from "@multica/ui/components/common/multica-icon";

// Multica License Part I 1(b): the branding waiver requires the "Built on
// Multica" attribution to stay visible in the 地灵灵 client. Rendered as a
// constant rather than JSX text because it is a brand string, not UI copy that
// goes through the translation catalogue.
const BRAND_ATTRIBUTION = "本系统基于 Multica 开发 · Built on Multica";

export function DesktopLoginPage() {
  const handleGoogleLogin = () => {
    // Ask main to mint a one-time nonce and open the web login page in the
    // default browser. The deep-link callback is accepted only with that nonce.
    void window.desktopAPI.startBrowserLogin();
  };
  // This window cannot use passkeys, so a sign-in that needs one continues in
  // the browser. Saying it is a passkey sign-in keeps the browser from handing
  // back a session it already has for what may be another account.
  const handlePasskeyLogin = () => {
    void window.desktopAPI.startBrowserLogin({ method: "passkey" });
  };

  return (
    <div className="relative flex h-screen flex-col">
      <DragStrip />
      <LoginPage
        logo={<MulticaIcon mode="intro" size={48} />}
        onSuccess={() => {
          // Auth store update triggers AppContent re-render → shows DesktopShell.
          // Initial workspace navigation happens in routes.tsx via IndexRedirect.
        }}
        onGoogleLogin={handleGoogleLogin}
        onBrowserLogin={handlePasskeyLogin}
      />
      <p className="pointer-events-auto absolute inset-x-0 bottom-3 text-center text-xs text-muted-foreground">
        <button
          type="button"
          className="underline-offset-4 hover:underline"
          onClick={() => void window.desktopAPI.openExternal("https://www.multica.ai")}
        >
          {BRAND_ATTRIBUTION}
        </button>
      </p>
    </div>
  );
}
