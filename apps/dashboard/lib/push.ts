import { SHARE_PARAM } from "./pending-shares";

/** What turning on notifications needs to know about a browser. */

export type PushDevice = {
  userAgent: string;
  touchPoints: number;
  /** Opened from the Home Screen or as an installed app. */
  installed: boolean;
  /** The browser can receive pushes and show notifications here. */
  capable: boolean;
};

export type PushSupport = "supported" | "needs-install" | "needs-update" | "unsupported";

/** An iPad says it is a Mac. No Mac has a touch screen. */
function isIPad({ userAgent, touchPoints }: Pick<PushDevice, "userAgent" | "touchPoints">) {
  return /iPad/.test(userAgent) || (/Macintosh/.test(userAgent) && touchPoints > 1);
}

export function isAppleMobile(device: Pick<PushDevice, "userAgent" | "touchPoints">) {
  return /iPhone|iPod/.test(device.userAgent) || isIPad(device);
}

/** iPhones and iPads allow pushes only for apps on the Home Screen, from iOS 16.4 on. */
export function pushSupport(device: PushDevice): PushSupport {
  if (isAppleMobile(device) && !device.installed) return "needs-install";
  if (device.capable) return "supported";
  return isAppleMobile(device) ? "needs-update" : "unsupported";
}

/** The name of this device in the list of test results. */
export function deviceLabel(device: Pick<PushDevice, "userAgent" | "touchPoints">) {
  const { userAgent } = device;
  if (isIPad(device)) return "iPad";
  if (isAppleMobile(device)) return "iPhone";
  const browser = [["Edge", /Edg/], ["Opera", /OPR/], ["Firefox", /Firefox/], ["Chrome", /Chrome/], ["Safari", /Safari/]] as const;
  const system = [["Android", /Android/], ["Mac", /Macintosh/], ["Windows", /Windows/], ["ChromeOS", /CrOS/], ["Linux", /Linux/]] as const;
  const find = (names: readonly (readonly [string, RegExp])[]) => names.find(([, pattern]) => pattern.test(userAgent))?.[0];
  return [find(browser) ?? "Browser", find(system)].filter(Boolean).join(" on ");
}

/** The server's key, in the form that browsers take. */
export function decodeKey(key: string) {
  return Uint8Array.from(atob(key.replace(/-/g, "+").replace(/_/g, "/")), (character) => character.charCodeAt(0));
}

/** Whether a subscription was made with this key. A push service refuses messages signed with another. */
export function hasKey(subscribed: ArrayBuffer | null | undefined, key: Uint8Array) {
  if (!subscribed || subscribed.byteLength !== key.length) return false;
  return new Uint8Array(subscribed).every((byte, index) => byte === key[index]);
}

/**
 * Whether a page was opened without saying which post or share the person came
 * for. A lost tap on a notification opens the app like that, on its first page.
 */
export function opensWithoutTarget({ pathname, search }: Pick<Location, "pathname" | "search">) {
  return !pathname.startsWith("/threads/") && !new URLSearchParams(search).has(SHARE_PARAM);
}
