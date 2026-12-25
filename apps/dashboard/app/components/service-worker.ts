"use client";

/** Installs `public/sw.js`, or finds it installed, and waits until it runs. Rejects where there are no service workers. */
export async function startServiceWorker() {
  await navigator.serviceWorker.register("/sw.js", { updateViaCache: "none" });
  return navigator.serviceWorker.ready;
}
