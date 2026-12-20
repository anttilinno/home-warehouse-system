import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderHook } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { server } from "@/test/msw/server";
import { getRefreshToken, setRefreshToken } from "@/lib/api";

// Phase 05 Plan 05 — AUTH-12 frontend half (Pattern 3). useLogout must POST
// /auth/logout (server-side revocation, guarded by Plan 01) and then ALWAYS
// (finally) clear the in-memory refresh token + localStorage["workspace_id"] +
// the TanStack cache and navigate to /login — EVEN when the POST throws. This
// proves logout is not navigate-only: a failed/expired logout still logs the
// user out client-side.

const navigateMock = vi.fn();
const clearMock = vi.fn();

vi.mock("react-router", () => ({
  useNavigate: () => navigateMock,
}));

vi.mock("@tanstack/react-query", () => ({
  useQueryClient: () => ({ clear: clearMock }),
}));

// Import AFTER the mocks so the hook binds to the mocked router/query client.
const { useLogout } = await import("./useLogout");

const WS_KEY = "workspace_id";

beforeEach(() => {
  navigateMock.mockClear();
  clearMock.mockClear();
  localStorage.clear();
  localStorage.setItem(WS_KEY, "ws-A");
  setRefreshToken("a-refresh-token");
});

afterEach(() => {
  server.resetHandlers();
  localStorage.clear();
  setRefreshToken(null);
});

describe("useLogout (AUTH-12 frontend half)", () => {
  it("success path: POSTs /auth/logout then clears token + workspace + cache and navigates to /login", async () => {
    let logoutHit = false;
    server.use(
      http.post("/api/auth/logout", () => {
        logoutHit = true;
        return new HttpResponse(null, { status: 204 });
      }),
    );

    const { result } = renderHook(() => useLogout());
    await result.current();

    expect(logoutHit).toBe(true);
    expect(getRefreshToken()).toBeNull();
    expect(localStorage.getItem(WS_KEY)).toBeNull();
    expect(clearMock).toHaveBeenCalledTimes(1);
    expect(navigateMock).toHaveBeenCalledWith("/login", { replace: true });
  });

  it("failure path (POST 500): client state STILL cleared and navigate fired (finally)", async () => {
    server.use(
      http.post("/api/auth/logout", () =>
        HttpResponse.json({ detail: "boom" }, { status: 500 }),
      ),
    );

    const { result } = renderHook(() => useLogout());
    await result.current();

    // The POST threw, but the finally block ran: client logout is unconditional.
    expect(getRefreshToken()).toBeNull();
    expect(localStorage.getItem(WS_KEY)).toBeNull();
    expect(clearMock).toHaveBeenCalledTimes(1);
    expect(navigateMock).toHaveBeenCalledWith("/login", { replace: true });
  });

  describe("push subscription on a shared device", () => {
    function installSubscribedDevice() {
      const unsubscribe = vi.fn().mockResolvedValue(true);
      vi.stubGlobal("PushManager", function PushManager() {});
      vi.stubGlobal("Notification", {});
      Object.defineProperty(navigator, "serviceWorker", {
        configurable: true,
        value: {
          getRegistration: vi.fn().mockResolvedValue({
            pushManager: {
              getSubscription: vi.fn().mockResolvedValue({
                endpoint: "https://push.example/abc",
                unsubscribe,
              }),
            },
          }),
        },
      });
      return unsubscribe;
    }

    afterEach(() => {
      vi.unstubAllGlobals();
      // biome-ignore lint/performance/noDelete: undo the defineProperty stub
      delete (navigator as { serviceWorker?: unknown }).serviceWorker;
    });

    it("unsubscribes this device's push before logging out", async () => {
      const unsubscribe = installSubscribedDevice();
      let unsubscribed: unknown = null;
      server.use(
        http.post("/api/push/unsubscribe", async ({ request }) => {
          unsubscribed = await request.json();
          return new HttpResponse(null, { status: 204 });
        }),
        http.post(
          "/api/auth/logout",
          () => new HttpResponse(null, { status: 204 }),
        ),
      );

      const { result } = renderHook(() => useLogout());
      await result.current();

      expect(unsubscribed).toEqual({ endpoint: "https://push.example/abc" });
      expect(unsubscribe).toHaveBeenCalled();
      expect(navigateMock).toHaveBeenCalledWith("/login", { replace: true });
    });

    it("still logs out when the push unsubscribe fails", async () => {
      const unsubscribe = installSubscribedDevice();
      server.use(
        http.post("/api/push/unsubscribe", () =>
          HttpResponse.json({ detail: "boom" }, { status: 500 }),
        ),
        http.post(
          "/api/auth/logout",
          () => new HttpResponse(null, { status: 204 }),
        ),
      );

      const { result } = renderHook(() => useLogout());
      await result.current();

      expect(unsubscribe).toHaveBeenCalled();
      expect(getRefreshToken()).toBeNull();
      expect(navigateMock).toHaveBeenCalledWith("/login", { replace: true });
    });
  });
});
