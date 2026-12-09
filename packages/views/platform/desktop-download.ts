/**
 * Whether members can install the desktop client yet.
 *
 * The client is not built, so in-app "download desktop" entries hide or show a
 * "Coming soon" badge while this is false. Flip it (or wire it to a build-time
 * switch) once the client ships.
 */
export function desktopDownloadsAvailable(): boolean {
  return false;
}
