import { afterEach, beforeAll, describe, expect, it, vi } from "vitest";
import { render, renderHook, waitFor } from "@testing-library/react";
import {
  QueryClient,
  QueryClientProvider,
  useMutation,
} from "@tanstack/react-query";
import { I18nProvider } from "@lingui/react";
import { http, HttpResponse } from "msw";
import type { ReactNode } from "react";
import { i18n } from "@/lib/i18n";
import { server } from "@/test/msw/server";
import { photosApi } from "@/lib/api/photos";
import { registerMutationDefaults } from "@/lib/offline/mutationDefaults";
import { MK } from "@/lib/offline/mutationKeys";
import {
  getCapturePhoto,
  listDeferredPhotos,
  putCapturePhoto,
} from "@/lib/offline/photoStore";
import { useDeferredCapturePhotos } from "./useDeferredCapturePhotos";

vi.mock("@/features/workspace/useWorkspace", () => ({
  useWorkspace: () => ({ currentWorkspaceId: "ws-1" }),
}));

// A member's capture is queued for approval (202), so there is no entity to
// attach its photo to. The photo must survive until the change is approved and
// then land on the entity the approval created.

function wrapper(client: QueryClient) {
  return ({ children }: { children: ReactNode }) => (
    <I18nProvider i18n={i18n}>
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    </I18nProvider>
  );
}

async function queueMemberCapture(client: QueryClient, photoId: string) {
  server.use(
    http.post("/api/workspaces/:ws/items", () =>
      HttpResponse.json(
        { status: "pending_approval", pending_change_id: "pc-1" },
        { status: 202 },
      ),
    ),
  );
  await putCapturePhoto(
    photoId,
    new File(["abc"], "box.jpg", { type: "image/jpeg" }),
  );
  registerMutationDefaults(client);
  const { result } = renderHook(
    () => useMutation({ mutationKey: MK.captureCreate }),
    { wrapper: wrapper(client) },
  );
  result.current.mutate({
    wsId: "ws-1",
    idemKey: "idem-1",
    kind: "item",
    body: { name: "Box" },
    code: "BOX1",
    photoId,
  } as never);
  await waitFor(() => expect(result.current.isError).toBe(true));
}

function myChanges(status: string, entityId?: string) {
  server.use(
    http.get("/api/workspaces/:ws/my-pending-changes", () =>
      HttpResponse.json({
        changes: [
          {
            id: "pc-1",
            entity_type: "item",
            entity_id: entityId,
            action: "create",
            method: "POST",
            path: "/items",
            status,
            created_at: "2026-12-01T00:00:00Z",
          },
        ],
        total: 1,
      }),
    ),
  );
}

describe("useDeferredCapturePhotos", () => {
  beforeAll(() => {
    i18n.load("en", {});
    i18n.activate("en");
  });
  afterEach(() => vi.restoreAllMocks());

  it("keeps the photo of a capture sent for approval and uploads it once approved", async () => {
    const client = new QueryClient({
      defaultOptions: { mutations: { retry: false } },
    });
    await queueMemberCapture(client, "photo-approved");

    // Parked, not dropped.
    await waitFor(async () =>
      expect(await listDeferredPhotos("ws-1")).toHaveLength(1),
    );
    expect(await getCapturePhoto("photo-approved")).toBeDefined();

    const upload = vi.spyOn(photosApi, "upload").mockResolvedValue({} as never);
    myChanges("approved", "item-9");
    render(<Mount />, { wrapper: wrapper(client) });

    await waitFor(() => expect(upload).toHaveBeenCalledTimes(1));
    const [ws, itemId, file] = upload.mock.calls[0];
    expect([ws, itemId, file.name]).toEqual(["ws-1", "item-9", "box.jpg"]);
    await waitFor(async () =>
      expect(await listDeferredPhotos("ws-1")).toHaveLength(0),
    );
    expect(await getCapturePhoto("photo-approved")).toBeUndefined();
  });

  it("drops the photo without uploading when the capture is rejected", async () => {
    const client = new QueryClient({
      defaultOptions: { mutations: { retry: false } },
    });
    await queueMemberCapture(client, "photo-rejected");
    await waitFor(async () =>
      expect(await listDeferredPhotos("ws-1")).toHaveLength(1),
    );

    const upload = vi.spyOn(photosApi, "upload").mockResolvedValue({} as never);
    myChanges("rejected");
    render(<Mount />, { wrapper: wrapper(client) });

    await waitFor(async () =>
      expect(await listDeferredPhotos("ws-1")).toHaveLength(0),
    );
    expect(upload).not.toHaveBeenCalled();
    expect(await getCapturePhoto("photo-rejected")).toBeUndefined();
  });
});

function Mount() {
  useDeferredCapturePhotos();
  return null;
}
