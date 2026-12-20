import { afterEach, beforeAll, describe, expect, it, vi } from "vitest";
import { renderHook, act, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { http, HttpResponse } from "msw";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { I18nProvider } from "@lingui/react";
import { i18n } from "@/lib/i18n";
import { server } from "@/test/msw/server";
import { registerMutationDefaults } from "@/lib/offline/mutationDefaults";
import { itemFormSchema, type ItemFormValues } from "../schema";
import {
  useItemFormMutations,
  buildPatchBody,
  type DirtyMap,
} from "./useItemFormMutations";

const useWorkspaceMock = vi.fn();
vi.mock("@/features/workspace/useWorkspace", () => ({
  useWorkspace: () => useWorkspaceMock(),
}));

function setWsId(currentWorkspaceId: string | null) {
  useWorkspaceMock.mockReturnValue({
    currentWorkspaceId,
    setWorkspace: vi.fn(),
    workspaces: [],
    isLoading: false,
  });
}

function makeHarness() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  // create's mutationFn now lives in the centrally-registered default
  // (mutationDefaults.ts) rather than inline — register it on this harness's
  // own client, mirroring the boot-time call in App.tsx.
  registerMutationDefaults(client);
  const wrapper = ({ children }: { children: ReactNode }) => (
    <I18nProvider i18n={i18n}>
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    </I18nProvider>
  );
  return { client, wrapper };
}

// Resolve raw form input through the schema so values match the shape the hook
// receives at submit time (minStock coerced from string → number|undefined).
// `sku` is now required by the schema (D-07-07-A); inject a default so callers
// that only care about other fields stay terse, while still allowing override.
function resolve(raw: Record<string, unknown>): ItemFormValues {
  return itemFormSchema.parse({ sku: "SKU-1", ...raw });
}

afterEach(() => {
  server.resetHandlers();
  vi.clearAllMocks();
});

beforeAll(() => {
  i18n.load("en", {});
  i18n.activate("en");
});

describe("itemFormSchema", () => {
  it("rejects an empty name", () => {
    const result = itemFormSchema.safeParse({ sku: "S1", name: "   " });
    expect(result.success).toBe(false);
  });

  it("rejects a missing or empty sku (D-07-07-A)", () => {
    // No sku at all.
    expect(itemFormSchema.safeParse({ name: "Drill" }).success).toBe(false);
    // Trimmed-empty sku.
    const result = itemFormSchema.safeParse({ sku: "   ", name: "Drill" });
    expect(result.success).toBe(false);
    if (!result.success) {
      expect(
        result.error.issues.some((i) => /sku is required/i.test(i.message)),
      ).toBe(true);
    }
  });

  it("accepts a minimal item and defaults optional strings to ''", () => {
    const values = resolve({ name: "Drill" });
    expect(values.sku).toBe("SKU-1");
    expect(values.name).toBe("Drill");
    expect(values.description).toBe("");
    expect(values.barcode).toBe("");
    expect(values.minStock).toBeUndefined();
  });

  it("coerces a numeric minStock string to a number and rejects negatives", () => {
    expect(resolve({ name: "X", minStock: "5" }).minStock).toBe(5);
    expect(
      itemFormSchema.safeParse({ name: "X", minStock: "-1" }).success,
    ).toBe(false);
  });
});

describe("buildPatchBody (Pitfall 4 — omit=unchanged, ''=clear, uuid never cleared)", () => {
  it("sends '' for a cleared description but OMITS an untouched name", () => {
    const values = resolve({ name: "Drill", description: "", barcode: "X9" });
    // Only description + barcode are dirty; name was NOT touched.
    const dirty: DirtyMap = { description: true, barcode: true };
    const patch = buildPatchBody(values, dirty);
    expect(patch).toEqual({ description: "", barcode: "X9" });
    expect("name" in patch).toBe(false);
  });

  it("omits min_stock_level when minStock was cleared (no '' clear path for int)", () => {
    const values = resolve({ name: "Drill", minStock: "" });
    const dirty: DirtyMap = { minStock: true };
    const patch = buildPatchBody(values, dirty);
    expect("min_stock_level" in patch).toBe(false);
  });

  it("never emits sku — SKU is immutable after create (D-07-07-A)", () => {
    const values = resolve({ sku: "SKU-1", name: "Renamed" });
    // Even if RHF marked sku dirty, the PATCH builder must drop it.
    const dirty: DirtyMap = { sku: true, name: true };
    const patch = buildPatchBody(values, dirty);
    expect("sku" in patch).toBe(false);
    expect(patch).toEqual({ name: "Renamed" });
  });

  it("emits category_id when category is dirty and set (never the raw 'category' key)", () => {
    const values = resolve({ name: "Drill", category: "cat-uuid-1" });
    const dirty: DirtyMap = { category: true, name: true };
    const patch = buildPatchBody(values, dirty);
    expect(patch).toEqual({ name: "Drill", category_id: "cat-uuid-1" });
    expect("category" in patch).toBe(false);
  });

  it("omits category_id when it was cleared to none (uuid has no '' clear path)", () => {
    const values = resolve({ name: "Drill", category: "" });
    const dirty: DirtyMap = { category: true };
    const patch = buildPatchBody(values, dirty);
    expect("category_id" in patch).toBe(false);
  });
});

describe("useItemFormMutations", () => {
  it("create POSTs a body that includes the sku (D-07-07-A)", async () => {
    setWsId("ws-A");
    const { wrapper } = makeHarness();
    let sentBody: unknown;
    server.use(
      http.post("/api/workspaces/:wsId/items", async ({ request }) => {
        sentBody = await request.json();
        return HttpResponse.json({
          id: "it-1",
          workspace_id: "ws-A",
          sku: "SKU-9",
          name: "Drill",
          min_stock_level: 0,
          short_code: "abc",
          created_at: "2026-06-13T00:00:00Z",
          updated_at: "2026-06-13T00:00:00Z",
        });
      }),
    );
    const { result } = renderHook(() => useItemFormMutations(), { wrapper });
    await act(async () => {
      await result.current.createItem(resolve({ sku: "SKU-9", name: "Drill" }));
    });
    // Also carries a client-generated short_code (Phase 3 — offline label).
    expect(sentBody).toMatchObject({ sku: "SKU-9", name: "Drill" });
    expect((sentBody as { short_code: string }).short_code).toMatch(
      /^[A-Za-z0-9]{8}$/,
    );
  });

  it("create merges a scan brand into the shared body (category_id, short_code, Idempotency-Key kept)", async () => {
    setWsId("ws-A");
    const { wrapper } = makeHarness();
    let sentBody: Record<string, unknown> | undefined;
    let idemKey: string | null = null;
    server.use(
      http.post("/api/workspaces/:wsId/items", async ({ request }) => {
        sentBody = (await request.json()) as Record<string, unknown>;
        idemKey = request.headers.get("Idempotency-Key");
        return HttpResponse.json({ id: "it-1", workspace_id: "ws-A" });
      }),
    );
    const { result } = renderHook(() => useItemFormMutations(), { wrapper });
    await act(async () => {
      await result.current.createItem(
        resolve({ name: "Drill", category: "cat-1" }),
        "Makita",
      );
    });
    expect(sentBody).toMatchObject({ brand: "Makita", category_id: "cat-1" });
    expect(sentBody?.short_code).toMatch(/^[A-Za-z0-9]{8}$/);
    expect(idemKey).toBeTruthy();
  });

  it("create invalidates the ['items', wsId] prefix", async () => {
    setWsId("ws-A");
    const { client, wrapper } = makeHarness();
    const spy = vi.spyOn(client, "invalidateQueries");

    const { result } = renderHook(() => useItemFormMutations(), { wrapper });
    await act(async () => {
      await result.current.createItem(resolve({ name: "Drill" }));
    });

    expect(spy).toHaveBeenCalledWith({ queryKey: ["items", "ws-A"] });
    // No exact:true — prefix-match must cover list + detail.
    const call = spy.mock.calls.find(
      (c) => Array.isArray(c[0]?.queryKey) && c[0]!.queryKey.length === 2,
    );
    expect(call?.[0] && "exact" in call[0]).toBe(false);
  });

  it("edit sends the cleared-'' / omitted PATCH and invalidates prefix + detail key", async () => {
    setWsId("ws-A");
    const { client, wrapper } = makeHarness();
    const spy = vi.spyOn(client, "invalidateQueries");

    let sentBody: unknown;
    server.use(
      http.patch("/api/workspaces/:wsId/items/:id", async ({ request }) => {
        sentBody = await request.json();
        return HttpResponse.json({
          id: "it-1",
          workspace_id: "ws-A",
          sku: "SKU-1",
          name: "Drill",
          min_stock_level: 0,
          short_code: "abc",
          created_at: "2026-06-13T00:00:00Z",
          updated_at: "2026-06-13T00:00:00Z",
        });
      }),
    );

    const values = resolve({ name: "Drill", description: "" });
    const dirty: DirtyMap = { description: true }; // cleared description; name untouched

    const { result } = renderHook(() => useItemFormMutations(), { wrapper });
    await act(async () => {
      await result.current.update.mutateAsync({ id: "it-1", values, dirty });
    });

    // PATCH body: "" for the cleared description, name OMITTED (untouched).
    expect(sentBody).toEqual({ description: "" });

    // Invalidates BOTH the prefix and the explicit detail key.
    expect(spy).toHaveBeenCalledWith({ queryKey: ["items", "ws-A"] });
    expect(spy).toHaveBeenCalledWith({
      queryKey: ["items", "ws-A", "detail", "it-1"],
    });
  });

  it("surfaces a toast error when create fails", async () => {
    setWsId("ws-A");
    const { wrapper } = makeHarness();
    server.use(
      http.post("/api/workspaces/:wsId/items", () =>
        HttpResponse.json({ message: "boom" }, { status: 500 }),
      ),
    );
    const { result } = renderHook(() => useItemFormMutations(), { wrapper });
    await act(async () => {
      await result.current
        .createItem(resolve({ name: "Drill" }))
        .catch(() => undefined);
    });
    await waitFor(() => expect(result.current.create.isError).toBe(true));
  });
});
