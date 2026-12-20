import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { favoritesApi } from "./favorites";

let fetchMock: ReturnType<typeof vi.fn>;

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "content-type": "application/json" },
  });
}

beforeEach(() => {
  fetchMock = vi.fn();
  vi.stubGlobal("fetch", fetchMock);
});
afterEach(() => {
  vi.unstubAllGlobals();
});

describe("favoritesApi", () => {
  it("list GETs /workspaces/{ws}/favorites", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse({ items: [] }));
    const res = await favoritesApi.list("ws-1");
    expect(fetchMock.mock.calls[0][0]).toContain("/workspaces/ws-1/favorites");
    expect(res.items).toEqual([]);
  });

  it("toggleItem POSTs an ITEM favorite for the target id", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse({ added: true }));
    const res = await favoritesApi.toggleItem("ws-1", "it-1");
    const [url, init] = fetchMock.mock.calls[0];
    expect(url).toContain("/workspaces/ws-1/favorites");
    expect(init.method).toBe("POST");
    expect(JSON.parse(init.body)).toEqual({
      favorite_type: "ITEM",
      target_id: "it-1",
    });
    expect(res.added).toBe(true);
  });
});
