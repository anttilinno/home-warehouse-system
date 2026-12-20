import { useMemo } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useLingui } from "@lingui/react/macro";
import { favoritesApi } from "@/lib/api/favorites";
import { toastWriteError } from "@/lib/formError";
import { useWorkspace } from "@/features/workspace/useWorkspace";

/**
 * The current user's pinned item ids (one GET /favorites, shared by the list
 * rows, the detail page and the dashboard card) plus a toggle mutation.
 * Order is newest pin first (backend ORDER BY created_at DESC).
 */
export function useFavoriteItems() {
  const { currentWorkspaceId: wsId } = useWorkspace();
  const queryClient = useQueryClient();
  const { t } = useLingui();
  const queryKey = ["favorites", wsId as string];

  const query = useQuery({
    queryKey,
    queryFn: () => favoritesApi.list(wsId as string),
    enabled: Boolean(wsId),
  });

  const ids = useMemo(
    () =>
      (query.data?.items ?? []).flatMap((f) =>
        f.favorite_type === "ITEM" && f.item_id ? [f.item_id] : [],
      ),
    [query.data],
  );
  const idSet = useMemo(() => new Set(ids), [ids]);

  const toggle = useMutation({
    mutationFn: (itemId: string) =>
      favoritesApi.toggleItem(wsId as string, itemId),
    onSuccess: () => queryClient.invalidateQueries({ queryKey }),
    onError: (err) => toastWriteError(err, t`Couldn't update the pin.`),
  });

  return {
    ids,
    isPinned: (id: string) => idSet.has(id),
    toggle: toggle.mutate,
  };
}
