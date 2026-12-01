import type { QueryClient } from "@tanstack/react-query";
import { msg } from "@lingui/core/macro";
import { queryClient } from "@/lib/queryClient";
import { i18n } from "@/lib/i18n";
import { toastWriteError } from "@/lib/formError";
import { itemsApi } from "@/lib/api/items";
import {
  containerApi,
  type Container,
  type CreateContainerBody,
} from "@/lib/api/container";
import {
  locationApi,
  type Location,
  type CreateLocationBody,
} from "@/lib/api/location";
import { inventoryApi } from "@/lib/api/inventory";
import { photosApi } from "@/lib/api/photos";
import { locationPhotosApi } from "@/lib/api/locationPhotos";
import type { Inventory, Item } from "@/lib/types";
import { MK } from "./mutationKeys";
import { PendingApprovalError } from "@/lib/api";
import {
  deferCapturePhoto,
  dropCapturePhoto,
  getCapturePhoto,
} from "./photoStore";

// Registered once at boot (App.tsx module scope). A resumed paused mutation
// (page reload → drain) runs ONLY these defaults, never the hook's
// onMutate/onError/onSuccess — so everything a replay needs (the request
// itself, FIFO ordering, the post-drain refetch) must live here. Optimistic
// cache patching stays in the hook (Prerequisite refactor, plan §"Prerequisite
// refactor"): the patched cache state was already persisted, so it survives
// reload without the hook re-running onMutate.
export interface ItemCreateVars {
  wsId: string;
  idemKey: string;
  body: Record<string, unknown>;
}

// Phase 3b — same shape as ItemCreateVars, body typed to the entity's create
// contract since containerApi/locationApi.create keep a strict body type
// (unlike itemsApi.create's loose Record<string, unknown>).
export interface ContainerCreateVars {
  wsId: string;
  idemKey: string;
  body: CreateContainerBody;
}

export interface LocationCreateVars {
  wsId: string;
  idemKey: string;
  body: CreateLocationBody;
}

// C-quantity — offline "recount stock" adjust. wsId travels in the vars (not a
// hook closure) so a hookless post-reload replay still has a target workspace.
// No idemKey: the PATCH is an absolute set, idempotent on replay.
export interface InventoryQuantityVars {
  wsId: string;
  id: string;
  quantity: number;
}

// C-create — offline creation of an inventory (stock) entry. Like the three
// entity creates it carries an Idempotency-Key (POST creates a row, so a lost-
// response replay must dedupe server-side; backend migration 009 + the
// inventory service check-then-store).
export interface InventoryCreateVars {
  wsId: string;
  idemKey: string;
  body: Record<string, unknown>;
}

// /capture — one label becomes one queued unit: create the entity, then attach
// the photo that was taken with it.
//
// `photoId` is a key into the idb blob side-store, NOT the File itself: the
// persister serialises with JSON.stringify, so a File in these vars would come
// back `undefined` after a reload-while-offline and the photo would vanish
// silently. An id is a string, survives the round trip, and the bytes are read
// back from IndexedDB when the mutation actually runs.
//
// It stays optional — a capture with no photo is the common case, and a
// photoId whose blob has gone missing still creates the entity (losing the
// photo beats losing the whole capture).
export interface CaptureVars {
  wsId: string;
  idemKey: string;
  kind: "item" | "location";
  body: Record<string, unknown>;
  photoId?: string;
  // The scanned label, carried verbatim alongside the body it was folded into
  // (`sku`/`barcode` for an item, `name` for a location). It is what the
  // already-queued check matches on: offline, short-code resolution cannot run,
  // so the queue itself is the only place a second scan of the same label can
  // be noticed.
  code: string;
}

// A member's capture is queued for approval (PendingApprovalError): there is no
// entity yet, so the photo is parked under the pending change instead of being
// dropped in onSettled. useDeferredCapturePhotos uploads it once approved.
async function captureMutationFn(vars: CaptureVars): Promise<Item | Location> {
  try {
    return await createCapture(vars);
  } catch (err) {
    if (err instanceof PendingApprovalError && vars.photoId) {
      await deferCapturePhoto({
        changeId: err.pendingChangeId,
        wsId: vars.wsId,
        kind: vars.kind,
        photoId: vars.photoId,
      });
    }
    throw err;
  }
}

async function createCapture(vars: CaptureVars): Promise<Item | Location> {
  const headers = { "Idempotency-Key": vars.idemKey };
  // Read, don't take: a failed attempt must leave the bytes in place for the
  // retry. dropCapturePhoto in onSettled is what finally clears them.
  const photo = vars.photoId ? await getCapturePhoto(vars.photoId) : undefined;

  if (vars.kind === "location") {
    const location = await locationApi.create(
      vars.wsId,
      // Double cast: vars.body is the loose Record the capture page builds (it
      // has to serialise through the persister), and Record<string, unknown>
      // does not structurally overlap CreateLocationBody's required `name`.
      // CapturePage always sets it — see captureLocationBody.
      vars.body as unknown as CreateLocationBody,
      headers,
    );
    if (photo) {
      await locationPhotosApi.upload(vars.wsId, location.id, photo);
    }
    return location;
  }

  const item = await itemsApi.create(vars.wsId, vars.body, headers);
  if (photo) {
    await photosApi.upload(vars.wsId, item.id, photo);
  }
  return item;
}

// `client` defaults to the app singleton; tests pass their own QueryClient
// instance so a locally-mounted hook still has a mutationFn to resolve.
export function registerMutationDefaults(
  client: QueryClient = queryClient,
): void {
  client.setMutationDefaults(MK.itemCreate, {
    mutationFn: (vars: ItemCreateVars): Promise<Item> =>
      itemsApi.create(vars.wsId, vars.body, {
        "Idempotency-Key": vars.idemKey,
      }),
    // Serial FIFO across every offline-queued write (resumePausedMutations
    // otherwise fires paused mutations concurrently).
    scope: { id: "offline-writes" },
    // Surfaces a replay failure (e.g. a 4xx on drain after reload) — the
    // hook's onError never mounts on a resumed paused mutation, so without
    // this the optimistic row just silently vanishes on the onSettled
    // invalidate below (A3).
    onError: (err, vars) => {
      const name = (vars.body?.name as string | undefined) ?? "item";
      toastWriteError(
        err,
        i18n._(msg`Couldn't sync "${name}" — it may have been removed.`),
      );
    },
    // Prefix-invalidate scoped to the authoring workspace (from variables, not
    // a hook closure — this also fires on a resume with no hook mounted) so
    // the temp optimistic row is replaced by the real server row.
    onSettled: (_data, _err, vars) =>
      client.invalidateQueries({ queryKey: ["items", vars.wsId] }),
  });

  client.setMutationDefaults(MK.containerCreate, {
    mutationFn: (vars: ContainerCreateVars): Promise<Container> =>
      containerApi.create(vars.wsId, vars.body, {
        "Idempotency-Key": vars.idemKey,
      }),
    scope: { id: "offline-writes" },
    onError: (err, vars) => {
      toastWriteError(
        err,
        i18n._(
          msg`Couldn't sync "${vars.body.name}" — it may have been removed.`,
        ),
      );
    },
    onSettled: (_data, _err, vars) =>
      client.invalidateQueries({ queryKey: ["containers", vars.wsId] }),
  });

  client.setMutationDefaults(MK.locationCreate, {
    mutationFn: (vars: LocationCreateVars): Promise<Location> =>
      locationApi.create(vars.wsId, vars.body, {
        "Idempotency-Key": vars.idemKey,
      }),
    scope: { id: "offline-writes" },
    onError: (err, vars) => {
      toastWriteError(
        err,
        i18n._(
          msg`Couldn't sync "${vars.body.name}" — it may have been removed.`,
        ),
      );
    },
    onSettled: (_data, _err, vars) =>
      client.invalidateQueries({ queryKey: ["locations", vars.wsId] }),
  });

  client.setMutationDefaults(MK.captureCreate, {
    mutationFn: captureMutationFn,
    // Same serial FIFO as the other offline writes.
    scope: { id: "offline-writes" },
    onError: (err, vars) => {
      const name = (vars.body?.name as string | undefined) ?? "capture";
      toastWriteError(err, i18n._(msg`Couldn't sync "${name}".`));
    },
    onSettled: (_data, err, vars) => {
      // Settled means no further retry will read these bytes — drop them, or
      // the side-store grows one orphan per photo capture forever. A capture
      // sent for approval keeps them: they were deferred (captureMutationFn).
      if (vars.photoId && !(err instanceof PendingApprovalError))
        void dropCapturePhoto(vars.photoId);
      return client.invalidateQueries({
        queryKey: [vars.kind === "location" ? "locations" : "items", vars.wsId],
      });
    },
  });

  client.setMutationDefaults(MK.inventoryQuantity, {
    mutationFn: (vars: InventoryQuantityVars): Promise<Inventory> =>
      inventoryApi.updateQuantity(vars.wsId, vars.id, vars.quantity),
    // Same serial FIFO scope as the creates: a recount enqueued after an
    // offline create drains after it.
    scope: { id: "offline-writes" },
    // Replay-failure toast (A3 parity): the hook's onError never mounts on a
    // resumed paused mutation. No client rollback here — the onSettled
    // invalidate below refetches the server-authoritative quantity, correcting
    // the persisted optimistic patch.
    onError: (err) =>
      toastWriteError(err, i18n._(msg`Couldn't sync a stock recount.`)),
    onSettled: (_data, _err, vars) =>
      client.invalidateQueries({ queryKey: ["inventory", vars.wsId] }),
  });

  client.setMutationDefaults(MK.inventoryCreate, {
    mutationFn: (vars: InventoryCreateVars): Promise<Inventory> =>
      inventoryApi.create(vars.wsId, vars.body, {
        "Idempotency-Key": vars.idemKey,
      }),
    scope: { id: "offline-writes" },
    onError: (err) =>
      toastWriteError(err, i18n._(msg`Couldn't sync a new stock entry.`)),
    onSettled: (_data, _err, vars) =>
      client.invalidateQueries({ queryKey: ["inventory", vars.wsId] }),
  });
}
