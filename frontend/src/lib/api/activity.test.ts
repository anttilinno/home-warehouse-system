import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { activityApi } from "./activity";

let fetchMock: ReturnType<typeof vi.fn>;

beforeEach(() => {
  fetchMock = vi.fn();
  vi.stubGlobal("fetch", fetchMock);
});
afterEach(() => {
  vi.unstubAllGlobals();
});

it("listByEntity GETs /workspaces/{ws}/activity/{TYPE}/{id}?limit=N", async () => {
  fetchMock.mockResolvedValueOnce(
    new Response(JSON.stringify({ items: [] }), {
      status: 200,
      headers: { "content-type": "application/json" },
    }),
  );
  const res = await activityApi.listByEntity("ws-1", "ITEM", "it-1", 20);
  expect(fetchMock.mock.calls[0][0]).toContain(
    "/workspaces/ws-1/activity/ITEM/it-1?limit=20",
  );
  expect(res.items).toEqual([]);
});
