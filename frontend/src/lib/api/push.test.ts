import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { pushApi, pushSupported, vapidKeyToBytes } from "./push";

// Web push subscribe flow with fake browser APIs (jsdom has no PushManager /
// service worker). fetch is stubbed to assert the backend payload shape.

type FetchMock = ReturnType<typeof vi.fn>;
let fetchMock: FetchMock;

const SUB_JSON = {
  endpoint: "https://push.example/abc",
  keys: { p256dh: "p-key", auth: "a-key" },
};

function fakeSubscription() {
  return {
    endpoint: SUB_JSON.endpoint,
    toJSON: () => SUB_JSON,
    unsubscribe: vi.fn().mockResolvedValue(true),
  };
}

function installBrowser(opts: {
  registration?: boolean;
  permission?: NotificationPermission;
  existing?: ReturnType<typeof fakeSubscription> | null;
}) {
  const created = fakeSubscription();
  const pushManager = {
    subscribe: vi.fn().mockResolvedValue(created),
    getSubscription: vi.fn().mockResolvedValue(opts.existing ?? null),
  };
  vi.stubGlobal("PushManager", function PushManager() {});
  vi.stubGlobal("Notification", {
    requestPermission: vi.fn().mockResolvedValue(opts.permission ?? "granted"),
  });
  Object.defineProperty(navigator, "serviceWorker", {
    configurable: true,
    value: {
      getRegistration: vi
        .fn()
        .mockResolvedValue(
          opts.registration === false ? undefined : { pushManager },
        ),
    },
  });
  return { pushManager, created };
}

function calls(): [string, RequestInit][] {
  return fetchMock.mock.calls as [string, RequestInit][];
}

beforeEach(() => {
  fetchMock = vi.fn().mockResolvedValue(new Response(null, { status: 204 }));
  vi.stubGlobal("fetch", fetchMock);
});
afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  // biome-ignore lint/performance/noDelete: undo the defineProperty stub
  delete (navigator as { serviceWorker?: unknown }).serviceWorker;
});

describe("vapidKeyToBytes", () => {
  it("decodes base64url without padding", () => {
    // "-_8" uses both base64url-only characters (- and _).
    expect(Array.from(vapidKeyToBytes("-_8"))).toEqual([251, 255]);
    expect(Array.from(vapidKeyToBytes("AQID"))).toEqual([1, 2, 3]);
  });
});

describe("pushApi", () => {
  it("is unsupported in a browser without PushManager", () => {
    expect(pushSupported()).toBe(false);
  });

  it("enable: asks permission, subscribes with the VAPID key, POSTs the subscription", async () => {
    const { pushManager } = installBrowser({});
    expect(pushSupported()).toBe(true);

    await expect(pushApi.enable("AQID")).resolves.toBe("ok");

    const opts = pushManager.subscribe.mock.calls[0][0];
    expect(opts.userVisibleOnly).toBe(true);
    expect(Array.from(opts.applicationServerKey)).toEqual([1, 2, 3]);
    const [url, init] = calls()[0];
    expect(url).toContain("/push/subscribe");
    expect(init.method).toBe("POST");
    expect(JSON.parse(String(init.body))).toMatchObject(SUB_JSON);
  });

  it("enable: permission denied → no subscription, no POST", async () => {
    const { pushManager } = installBrowser({ permission: "denied" });
    await expect(pushApi.enable("AQID")).resolves.toBe("denied");
    expect(pushManager.subscribe).not.toHaveBeenCalled();
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("enable: no service worker registered → no-worker", async () => {
    installBrowser({ registration: false });
    await expect(pushApi.enable("AQID")).resolves.toBe("no-worker");
  });

  it("enable: server rejects → the browser subscription is rolled back", async () => {
    const { created } = installBrowser({});
    fetchMock.mockResolvedValue(
      new Response(JSON.stringify({ detail: "boom" }), { status: 500 }),
    );
    await expect(pushApi.enable("AQID")).rejects.toBeTruthy();
    expect(created.unsubscribe).toHaveBeenCalled();
  });

  it("disable: POSTs the endpoint to unsubscribe and unsubscribes the browser", async () => {
    const existing = fakeSubscription();
    installBrowser({ existing });
    await pushApi.disable();
    const [url, init] = calls()[0];
    expect(url).toContain("/push/unsubscribe");
    expect(JSON.parse(String(init.body))).toEqual({
      endpoint: SUB_JSON.endpoint,
    });
    expect(existing.unsubscribe).toHaveBeenCalled();
  });

  it("disable: no subscription on this device → no request", async () => {
    installBrowser({});
    await pushApi.disable();
    expect(fetchMock).not.toHaveBeenCalled();
  });
});
