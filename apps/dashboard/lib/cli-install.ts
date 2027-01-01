/**
 * The commands that install the Agentbox CLI. Every dashboard serves the scripts
 * itself, from `public/install.sh` and `public/install.ps1`.
 */
export const PUBLIC_SITE = "https://agentbox.ashray.xyz";

export function installCommand(origin: string, windows: boolean) {
  return windows ? `irm ${origin}/install.ps1 | iex` : `curl -fsSL ${origin}/install.sh | sh`;
}

/** Installs the CLI and signs in, on one line. */
export function connectCommand(baseURL: string, windows: boolean) {
  const login = `login --base-url ${baseURL}`;
  // The installer updates the PATH of the PowerShell it runs in. A shell script can't do
  // that, and an older copy may come first on the PATH, so there the line names the file.
  return windows
    ? `${installCommand(baseURL, true)}; agentbox ${login}`
    : `${installCommand(baseURL, false)} && ~/.local/bin/agentbox ${login}`;
}
