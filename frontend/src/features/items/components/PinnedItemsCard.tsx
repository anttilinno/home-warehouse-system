import { Trans } from "@lingui/react/macro";
import { useQueries } from "@tanstack/react-query";
import { Link } from "react-router";
import { Window } from "@/components/retro";
import { useWorkspace } from "@/features/workspace/useWorkspace";
import { itemsApi } from "@/lib/api/items";
import { useFavoriteItems } from "../hooks/useFavoriteItems";

// ponytail: one GET per pin (shares the detail-page cache key), capped at
// MAX_PINS. Add a /favorites/items endpoint (GetFavoriteItems sqlc query
// already exists) if users pin dozens.
const MAX_PINS = 12;

// F1 — the "Pinned" view: the user's pinned items as quick links on the
// dashboard. Renders nothing until something is pinned.
export function PinnedItemsCard() {
  const { currentWorkspaceId: wsId } = useWorkspace();
  const { ids } = useFavoriteItems();
  const shown = ids.slice(0, MAX_PINS);
  const items = useQueries({
    queries: shown.map((id) => ({
      queryKey: ["items", wsId as string, "detail", id],
      queryFn: () => itemsApi.get(wsId as string, id),
      enabled: Boolean(wsId),
    })),
  });

  if (shown.length === 0) return null;

  return (
    <div className="mb-sp-5">
      <Window title={<Trans>Pinned</Trans>} titlebarVariant="butter">
        <ul className="flex flex-wrap gap-sp-2">
          {shown.map((id, i) => {
            const item = items[i]?.data;
            if (!item) return null;
            return (
              <li key={id}>
                <Link
                  to={`/items/${id}`}
                  className="inline-block border-2 border-border-ink bg-bg-panel px-[10px] py-[4px] text-13 font-semibold text-fg-ink bevel-raised-ink hover:brightness-103 focus-visible:outline focus-visible:outline-2 focus-visible:outline-border-ink"
                >
                  <span aria-hidden="true">★</span> {item.name}
                </Link>
              </li>
            );
          })}
        </ul>
      </Window>
    </div>
  );
}
