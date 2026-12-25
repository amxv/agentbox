"use client";

import { decodeKey, deviceLabel, hasKey, pushSupport, type PushSupport } from "@/lib/push";
import { apiFetch, NoAnswerError } from "./api-fetch";
import { startServiceWorker } from "./service-worker";

/**
 * Notifications on this device. The browser keeps one subscription, and the
 * server sends to it. The server knows whose it is, and so does this device,
 * because another person may sign in on it.
 */

export type NotificationState = Exclude<PushSupport, "supported"> | "off" | "blocked" | "on";

export type TestResult = { label: string; this_device: boolean; error?: string; removed?: boolean };

const SUBSCRIPTIONS = "/api/push/subscriptions";
/** Whose notifications this device shows. */
const PERSON_KEY = "agentbox:notifications";

export function thisDevice() {
  const { userAgent, maxTouchPoints } = navigator;
  return {
    userAgent,
    touchPoints: maxTouchPoints,
    installed: window.matchMedia("(display-mode: standalone)").matches || "standalone" in navigator && navigator.standalone === true,
    capable: "serviceWorker" in navigator && "PushManager" in window && "Notification" in window
  };
}

async function request<T>(url: string, method = "GET", body?: object) {
  const response = await apiFetch(url, {
    method,
    cache: "no-store",
    ...(body ? { headers: { "content-type": "application/json" }, body: JSON.stringify(body) } : {})
  });
  const data = await response.json().catch(() => ({})) as T & { error?: string };
  if (!response.ok) throw new Error(data.error ?? `HTTP ${response.status}`);
  return data;
}

/** Whether notifications are on here, for this person or for anyone, going by what the device remembers. */
export function hasNotifications(userId?: string) {
  const person = window.localStorage.getItem(PERSON_KEY);
  return person !== null && (userId === undefined || person === userId);
}

/** Closes what is on screen about a thread, or about everything. */
export async function clearNotifications(threadId?: string) {
  if (!hasNotifications()) return;
  try {
    const registration = await navigator.serviceWorker.getRegistration();
    const shown = await registration?.getNotifications(threadId === undefined ? undefined : { tag: threadId }) ?? [];
    for (const notification of shown) notification.close();
  } catch {
    // They stay until the person closes them.
  }
}

async function currentSubscription() {
  if (!thisDevice().capable) return null;
  const registration = await navigator.serviceWorker.getRegistration();
  return await registration?.pushManager.getSubscription() ?? null;
}

export async function notificationState(userId: string): Promise<NotificationState> {
  const support = pushSupport(thisDevice());
  if (support !== "supported") return support;
  if (Notification.permission === "denied") return "blocked";
  const on = Notification.permission === "granted" && window.localStorage.getItem(PERSON_KEY) === userId && await currentSubscription();
  return on ? "on" : "off";
}

/** Subscribes with the server's key, or keeps the subscription that has it, and tells the server. */
async function subscribe() {
  const [registration, { public_key }] = await Promise.all([startServiceWorker(), request<{ public_key: string }>("/api/push/config")]);
  const key = decodeKey(public_key);
  let subscription = await registration.pushManager.getSubscription();
  if (subscription && !hasKey(subscription.options.applicationServerKey, key)) {
    await subscription.unsubscribe();
    subscription = null;
  }
  subscription ??= await registration.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: key }).catch((err) => {
    throw new Error(`The browser could not register for notifications: ${err instanceof Error ? err.message : String(err)}`);
  });
  const { endpoint, keys } = subscription.toJSON();
  await request(SUBSCRIPTIONS, "POST", { endpoint, keys, label: deviceLabel(thisDevice()) });
  return endpoint;
}

/** Call it straight from a tap. iPhones show the question at no other time. */
export async function turnOnNotifications(userId: string) {
  if (await Notification.requestPermission() !== "granted") return;
  await subscribe();
  window.localStorage.setItem(PERSON_KEY, userId);
}

async function forgetSubscription(subscription: PushSubscription | null) {
  await clearNotifications();
  void navigator.clearAppBadge?.().catch(() => undefined);
  window.localStorage.removeItem(PERSON_KEY);
  // The server also removes a device once its push service says that it is gone.
  await subscription?.unsubscribe().catch(() => undefined);
}

export async function turnOffNotifications() {
  const subscription = await currentSubscription();
  if (subscription) await request(SUBSCRIPTIONS, "DELETE", { endpoint: subscription.endpoint });
  await forgetSubscription(subscription);
}

/** For signing out. Only a missing connection may stop that, and then nothing has changed. */
export async function endNotifications() {
  if (window.localStorage.getItem(PERSON_KEY) === null) return;
  try {
    await turnOffNotifications();
  } catch (err) {
    if (err instanceof NoAnswerError) throw err;
    await forgetSubscription(await currentSubscription().catch(() => null));
  }
}

/**
 * Call it when the app opens. The server may have a new key or have lost the
 * device, and browsers sometimes drop a subscription. If someone else had
 * notifications on here, theirs end.
 */
export async function keepNotifications(userId: string) {
  const person = window.localStorage.getItem(PERSON_KEY);
  // `next dev` removes the service worker on every load.
  if (person === null || process.env.NODE_ENV !== "production") return;
  try {
    if (person !== userId) await forgetSubscription(await currentSubscription());
    else if (thisDevice().capable && Notification.permission === "granted") await subscribe();
  } catch {
    // The next visit tries again.
  }
}

const SETTINGS = "/api/push/settings";
type Settings = { every_post: boolean };

/** Whether this person hears about every post, on all of their devices. Otherwise it is once a minute per thread. */
export async function notifiesEveryPost() {
  return (await request<Settings>(SETTINGS)).every_post;
}

export async function saveNotifiesEveryPost(everyPost: boolean) {
  await request<Settings>(SETTINGS, "PATCH", { every_post: everyPost });
}

export async function sendTestNotification() {
  const { devices } = await request<{ devices: TestResult[] }>("/api/push/test", "POST", { endpoint: await subscribe() });
  if (devices.some((device) => device.this_device && device.removed)) await forgetSubscription(await currentSubscription());
  return devices;
}
