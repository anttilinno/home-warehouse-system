import { Trans, useLingui } from "@lingui/react/macro";
import { useQuery } from "@tanstack/react-query";
import { RetroBadge, type RetroBadgeVariant } from "@/components/retro";
import { activityApi, type ActivityLogEntry } from "@/lib/api/activity";
import { formatRelativeTime } from "@/features/dashboard/relativeTime";

const BADGES: Record<string, RetroBadgeVariant> = {
  CREATED: "ok",
  RESTORED: "ok",
  UPDATED: "warn",
  ARCHIVED: "neutral",
};

/**
 * The item's archive publishes item.deleted and its restore item.created (and
 * the activity tap logs those as DELETE / CREATE), so on a live item page:
 * DELETE = archived, and a CREATE with an older DELETE below it = restored.
 * Rows arrive newest first.
 */
export function changeKind(rows: ActivityLogEntry[], index: number): string {
  const action = rows[index].action.toUpperCase();
  if (action === "UPDATE") return "UPDATED";
  if (action === "DELETE") return "ARCHIVED";
  if (action === "CREATE") {
    const olderDelete = rows
      .slice(index + 1)
      .some((r) => r.action.toUpperCase() === "DELETE");
    return olderDelete ? "RESTORED" : "CREATED";
  }
  return action;
}

// F2 — the HISTORY tab's CHANGES section: who created / edited / archived the
// item and when, from GET /activity/ITEM/{id}. Keyed under ["items", wsId, …]
// so the item SSE + mutation prefix invalidation refreshes it for free.
export function ItemChangesList({
  wsId,
  itemId,
}: Readonly<{ wsId: string; itemId: string }>) {
  const { t } = useLingui();
  const query = useQuery({
    queryKey: ["items", wsId, "activity", itemId],
    queryFn: () => activityApi.listByEntity(wsId, "ITEM", itemId),
    enabled: Boolean(wsId) && Boolean(itemId),
  });
  const rows = query.data?.items ?? [];
  const labels: Record<string, string> = {
    CREATED: t`CREATED`,
    RESTORED: t`RESTORED`,
    UPDATED: t`UPDATED`,
    ARCHIVED: t`ARCHIVED`,
  };

  return (
    <div className="flex flex-col gap-sp-2">
      <p className="text-10 font-bold uppercase tracking-14 text-fg-muted">
        <Trans>Changes</Trans>
      </p>
      {query.isLoading && (
        <p className="font-mono text-13 text-fg-muted">
          <Trans>Loading…</Trans>
        </p>
      )}
      {query.isError && (
        <p className="text-13 font-semibold text-danger">
          <Trans>Couldn't load the change history.</Trans>
        </p>
      )}
      {query.isSuccess && rows.length === 0 && (
        <p className="text-13 text-fg-muted">
          <Trans>No changes recorded yet.</Trans>
        </p>
      )}
      {rows.length > 0 && (
        <ul className="flex flex-col gap-sp-1">
          {rows.map((row, i) => {
            const kind = changeKind(rows, i);
            const actor = row.metadata?.user_name;
            return (
              <li key={row.id} className="flex items-center gap-sp-2 text-13">
                <RetroBadge variant={BADGES[kind] ?? "neutral"}>
                  {labels[kind] ?? kind}
                </RetroBadge>
                <span className="min-w-0 flex-1 truncate">
                  {typeof actor === "string" && actor ? actor : "—"}
                </span>
                <span className="font-mono text-12 text-fg-muted">
                  {formatRelativeTime(row.occurred_at)}
                </span>
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}
