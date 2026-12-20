import { get, post } from "@/lib/api";

// Web push (Settings → Notifications). USER-scoped, like notifications.ts.
// The backend sends; this module only manages THIS device's subscription:
// - GET  /push/status       → { enabled, device_count, vapid_public_key? }
//   (vapid_public_key absent = web push not configured on the server)
// - POST /push/subscribe    → PushSubscription.toJSON() shape + user_agent
// - POST /push/unsubscribe  → { endpoint }
// "Is push on here?" is the browser's own subscription, not the backend's
// per-user `enabled` (which is true when ANY of the user's devices is on).

export interface PushStatus {
  enabled: boolean;
  device_count: number;
  vapid_public_key?: string;
}

export type EnablePushResult = "ok" | "denied" | "no-worker";

export function pushSupported(): boolean {
  return (
    typeof navigator !== "undefined" &&
    "serviceWorker" in navigator &&
    typeof window !== "undefined" &&
    "PushManager" in window &&
    "Notification" in window
  );
}

// getRegistration(), not .ready: .ready never settles when no SW is
// registered (vite dev server), which would hang the toggle forever.
function registration(): Promise<ServiceWorkerRegistration | undefined> {
  return navigator.serviceWorker.getRegistration();
}

/** The base64url VAPID key as the bytes PushManager.subscribe expects. */
export function vapidKeyToBytes(base64url: string): Uint8Array<ArrayBuffer> {
  const pad = "=".repeat((4 - (base64url.length % 4)) % 4);
  const raw = atob((base64url + pad).replace(/-/g, "+").replace(/_/g, "/"));
  return Uint8Array.from(raw, (c) => c.charCodeAt(0));
}

export const pushApi = {
  getStatus(): Promise<PushStatus> {
    return get<PushStatus>("/push/status");
  },

  async currentSubscription(): Promise<PushSubscription | null> {
    if (!pushSupported()) return null;
    const reg = await registration();
    return (await reg?.pushManager.getSubscription()) ?? null;
  },

  async enable(vapidPublicKey: string): Promise<EnablePushResult> {
    // Permission first: it must run inside the click's user activation, which
    // some browsers drop across an earlier await.
    if ((await Notification.requestPermission()) !== "granted") return "denied";
    const reg = await registration();
    if (!reg) return "no-worker";
    const sub = await reg.pushManager.subscribe({
      userVisibleOnly: true,
      applicationServerKey: vapidKeyToBytes(vapidPublicKey),
    });
    const { endpoint, keys } = sub.toJSON();
    try {
      await post("/push/subscribe", {
        endpoint,
        keys,
        user_agent: navigator.userAgent,
      });
    } catch (err) {
      // Never leave a browser subscription the server doesn't know about:
      // the toggle would read "on" while nothing can ever arrive.
      await sub.unsubscribe();
      throw err;
    }
    return "ok";
  },

  /** Unsubscribes this device (server first, browser always). */
  async disable(): Promise<void> {
    const sub = await pushApi.currentSubscription();
    if (!sub) return;
    try {
      await post("/push/unsubscribe", { endpoint: sub.endpoint });
    } finally {
      await sub.unsubscribe();
    }
  },
};
