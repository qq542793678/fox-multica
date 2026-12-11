/**
 * The Multica CLI install commands, one per platform family.
 *
 * Three surfaces render install instructions — the runtimes "add computer"
 * dialog, onboarding's CLI card, and the landing download page. They read the
 * commands from here instead of each hardcoding a string, which is how Windows
 * silently went missing from all of them while scripts/install.ps1 sat in the
 * repo. The scripts' own headers are the source of truth.
 *
 * Deployments whose machines cannot reach GitHub can host the same scripts and
 * release archives themselves and expose the base URL through /api/config
 * (`cli_install_base_url`); see cliInstallCommands below. The default keeps
 * the public GitHub commands for every other deployment.
 */
export interface CliInstallCommandSet {
  macosLinux: string;
  windows: string;
}

export const CLI_INSTALL_COMMANDS: CliInstallCommandSet = {
  macosLinux:
    "curl -fsSL https://raw.githubusercontent.com/multica-ai/multica/main/scripts/install.sh | bash",
  windows:
    "irm https://raw.githubusercontent.com/multica-ai/multica/main/scripts/install.ps1 | iex",
};

/**
 * Resolve the install commands for an operator-hosted mirror base. An empty
 * base returns the public GitHub commands unchanged. A mirror serves the shell
 * installer extensionless (`<base>/install`) because edge WAFs commonly deny
 * `.sh` downloads, and the PowerShell installer as `<base>/install.ps1`.
 */
export function cliInstallCommands(baseUrl: string): CliInstallCommandSet {
  const base = baseUrl.trim().replace(/\/+$/, "");
  // Ignore anything that is not an absolute http(s) URL: a half-configured
  // deployment must keep showing working GitHub commands instead of a
  // relative mirror path that cannot be fetched.
  if (!/^https?:\/\//i.test(base)) return CLI_INSTALL_COMMANDS;
  return {
    macosLinux: `curl -fsSL ${base}/install | bash`,
    windows: `irm ${base}/install.ps1 | iex`,
  };
}

/**
 * The step-by-step setup guide a mirror publishes beside its installers. Empty
 * when no mirror is configured, so surfaces can hide the link instead of
 * pointing at a page that does not exist. Operators that publish their own
 * guide (a workspace doc) override this through /api/config `cli_guide_url`.
 */
export function cliMirrorGuideUrl(baseUrl: string): string {
  const base = baseUrl.trim().replace(/\/+$/, "");
  if (!/^https?:\/\//i.test(base)) return "";
  return `${base}/CONNECT.md`;
}
