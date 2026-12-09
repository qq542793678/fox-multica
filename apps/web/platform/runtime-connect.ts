/**
 * One switch for the web onboarding runtime step: "Use this computer"
 * (desktop download), "Connect from the terminal" (CLI), and "Use a cloud
 * computer".
 *
 * The runtime stack is not open to members yet, so the step shows three
 * "Coming soon" cards and only Skip advances. Build the web image with
 * `NEXT_PUBLIC_RUNTIME_CONNECT_ENABLED=1` to restore the interactive fork.
 */
export function runtimeConnectEnabled(): boolean {
  return process.env.NEXT_PUBLIC_RUNTIME_CONNECT_ENABLED === "1";
}
