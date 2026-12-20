import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useLingui } from "@lingui/react/macro";
import { plural } from "@lingui/core/macro";
import { itemsApi } from "@/lib/api/items";
import { retroToast } from "@/components/retro";
import { PendingApprovalError } from "@/lib/api";
import { toastWriteError, toastPendingApproval } from "@/lib/formError";
import { useWorkspace } from "@/features/workspace/useWorkspace";

/** Bulk set-category arg (F8). */
export interface SetCategoryArg {
  ids: string[];
  categoryId: string;
}

/** Delete arg: the id plus its archived state (the defensive guard reads it). */
export interface DeleteItemArg {
  id: string;
  isArchived: boolean;
}

/**
 * Archive / restore / delete mutations for items. Each invalidates the
 * `["items", wsId]` PREFIX (no `exact:true` — the prefix covers both the list
 * and any detail key per the SSE invalidation contract). Errors surface a
 * non-auto-dismissing retroToast.error.
 *
 * `del` is defensive: it refuses a non-archived id before the network call (the
 * UI also blocks it, but the hook enforces ITEM-06's archived-only delete).
 */
export function useItemMutations() {
  const { currentWorkspaceId: wsId } = useWorkspace();
  const queryClient = useQueryClient();
  const { t } = useLingui();

  function invalidateItems() {
    // Prefix-match (default exact:false) — covers list + detail (Phase 6).
    queryClient.invalidateQueries({ queryKey: ["items", wsId as string] });
  }

  const archive = useMutation({
    mutationFn: (id: string) => itemsApi.archive(wsId as string, id),
    onSuccess: invalidateItems,
    onError: (err) => toastWriteError(err, t`Couldn't archive that item.`),
  });

  const restore = useMutation({
    mutationFn: (id: string) => itemsApi.restore(wsId as string, id),
    onSuccess: invalidateItems,
    onError: (err) => toastWriteError(err, t`Couldn't restore that item.`),
  });

  const del = useMutation({
    mutationFn: ({ id, isArchived }: DeleteItemArg) => {
      // Defensive: delete is archived-only (ITEM-06). Reject BEFORE the call so
      // a UI bug can never hard-delete a live item.
      if (!isArchived) {
        return Promise.reject(new Error("Only archived items can be deleted."));
      }
      return itemsApi.del(wsId as string, id);
    },
    onSuccess: invalidateItems,
    onError: (err) => {
      if (err instanceof PendingApprovalError) return toastPendingApproval();
      // The archived-only guard surfaces a hint; a real network failure too.
      retroToast.error(
        err instanceof Error && err.message.includes("archived")
          ? t`Only archived items can be deleted.`
          : t`Couldn't delete that item.`,
      );
    },
  });

  // F8 bulk move-to-category: one PATCH per item (no batch item-update route),
  // settled together so one summary toast covers the whole selection. A
  // member's PATCH comes back as a queued approval, not a failure.
  const setCategory = useMutation({
    mutationFn: async ({ ids, categoryId }: SetCategoryArg) => {
      const results = await Promise.allSettled(
        ids.map((id) =>
          itemsApi.update(wsId as string, id, { category_id: categoryId }),
        ),
      );
      const rejected = results.flatMap((r) =>
        r.status === "rejected" ? [r.reason] : [],
      );
      const pending = rejected.filter((e) => e instanceof PendingApprovalError);
      return {
        done: results.length - rejected.length,
        pending: pending.length,
        failed: rejected.length - pending.length,
      };
    },
    onSuccess: ({ done, pending, failed }) => {
      invalidateItems();
      if (done > 0)
        retroToast.success(
          t`${plural(done, { one: "Moved # item.", other: "Moved # items." })}`,
        );
      if (pending > 0) toastPendingApproval();
      if (failed > 0)
        retroToast.error(
          t`${plural(failed, { one: "Couldn't move # item.", other: "Couldn't move # items." })}`,
        );
    },
  });

  return { archive, restore, del, setCategory };
}
