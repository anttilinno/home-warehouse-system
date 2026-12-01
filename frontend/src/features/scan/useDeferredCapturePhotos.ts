import { useEffect, useRef } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { msg } from "@lingui/core/macro";
import { retroToast } from "@/components/retro";
import { useWorkspace } from "@/features/workspace/useWorkspace";
import { i18n } from "@/lib/i18n";
import { myChangesApi, type MyChangeDTO } from "@/lib/api/myChanges";
import { photosApi } from "@/lib/api/photos";
import { locationPhotosApi } from "@/lib/api/locationPhotos";
import {
  getCapturePhoto,
  listDeferredPhotos,
  settleDeferredPhoto,
  type DeferredPhoto,
} from "@/lib/offline/photoStore";

// A member's /capture is queued for approval, so its photo cannot be uploaded
// with it (captureMutationFn parks it). This watches the member's own changes —
// ["my-changes", wsId], which the pendingchange.* SSE events invalidate — and,
// once a parked capture is approved, uploads the photo to the entity the
// approval created. A rejected capture just drops its photo.
//
// Only fetches my-changes while something is parked. Mounted once in the shell.
export function useDeferredCapturePhotos(): void {
  const { currentWorkspaceId: wsId } = useWorkspace();
  const queryClient = useQueryClient();
  const inFlight = useRef(new Set<string>());

  const deferred = useQuery({
    queryKey: ["deferred-capture-photos", wsId],
    queryFn: () => listDeferredPhotos(wsId as string),
    enabled: Boolean(wsId),
  });
  const parked = deferred.data ?? [];

  const changes = useQuery({
    queryKey: ["my-changes", wsId],
    queryFn: () => myChangesApi.list(wsId as string),
    enabled: Boolean(wsId) && parked.length > 0,
    retry: false,
  });

  useEffect(() => {
    if (!changes.data) return;
    const byId = new Map(changes.data.changes.map((c) => [c.id, c]));
    for (const d of parked) {
      const change = byId.get(d.changeId);
      if (!change || change.status === "pending") continue;
      if (inFlight.current.has(d.changeId)) continue;
      inFlight.current.add(d.changeId);
      void attach(d, change).finally(() => {
        inFlight.current.delete(d.changeId);
        void queryClient.invalidateQueries({
          queryKey: ["deferred-capture-photos", d.wsId],
        });
      });
    }
  }, [changes.data, parked, queryClient]);
}

// One attempt: a failed upload is reported and dropped rather than retried
// forever on every refetch.
async function attach(d: DeferredPhoto, change: MyChangeDTO): Promise<void> {
  try {
    const photo = await getCapturePhoto(d.photoId);
    if (change.status === "approved" && change.entity_id && photo) {
      if (d.kind === "location") {
        await locationPhotosApi.upload(d.wsId, change.entity_id, photo);
      } else {
        await photosApi.upload(d.wsId, change.entity_id, photo);
      }
    }
  } catch {
    retroToast.error(
      i18n._(msg`Couldn't attach the photo to an approved capture.`),
    );
  } finally {
    await settleDeferredPhoto(d);
  }
}
