import { Trans, useLingui } from "@lingui/react/macro";
import { Link } from "react-router";
import {
  RetroBadge,
  type RetroBadgeVariant,
  RetroTable,
  Window,
} from "@/components/retro";
import type { RecentActivity } from "@/lib/types";
import { actionLabel, entityHref, entityLabel } from "@/lib/entityLabels";
import { formatRelativeTime } from "../relativeTime";

// Keys match warehouse.activity_action_enum verbatim (CREATE/UPDATE/DELETE/
// MOVE/LOAN/RETURN — db/schema.sql); the backend returns action unmapped.
const ENTITY_LINK =
  "text-fg-ink underline underline-offset-2 focus-visible:outline focus-visible:outline-2 focus-visible:outline-border-ink focus-visible:outline-offset-2";

// The entity cell: translated type with the name as a secondary line, linked to
// the entity's page — except after a DELETE, when there is nothing to open.
function EntityCell({ row }: Readonly<{ row: RecentActivity }>) {
  const { t } = useLingui();
  const label = entityLabel(t, row.entity_type);
  const href =
    row.action.toUpperCase() === "DELETE"
      ? undefined
      : entityHref(row.entity_type, row.entity_id);
  const name = row.entity_name && (
    <span className="block text-12 text-fg-muted">{row.entity_name}</span>
  );
  if (!href) {
    return (
      <>
        <span className="block">{label}</span>
        {name}
      </>
    );
  }
  return (
    <Link to={href} className={`block ${ENTITY_LINK}`}>
      <span className="block">{label}</span>
      {name}
    </Link>
  );
}

const ACTION_BADGES: Record<string, RetroBadgeVariant> = {
  CREATE: "ok",
  UPDATE: "warn",
  DELETE: "danger",
  MOVE: "info",
  LOAN: "info",
  RETURN: "info",
};

// Retro-os dashboard (sketch 006) — the Recent activity card: the loading /
// error / table switch over RecentActivity. Extracted verbatim from
// DashboardPage to lift the activity-query view branches and the row map out of
// the page body. Time is relative under 24h, absolute after (DASH-02); the
// Action badge tone comes from ACTION_BADGES (T-13-10 — no server status).
export function RecentActivityCard({
  data,
  isError,
}: Readonly<{ data: RecentActivity[] | undefined; isError: boolean }>) {
  const { t } = useLingui();
  return (
    <Window title={<Trans>Recent activity</Trans>} bodyClassName="">
      {!data && !isError && (
        <p className="p-sp-4 font-mono text-13 text-fg-muted">
          <Trans>Loading…</Trans>
        </p>
      )}
      {isError && (
        <p className="p-sp-4 text-13 font-semibold text-danger">
          <Trans>Could not load activity.</Trans>
        </p>
      )}
      {data && (
        <RetroTable>
          <thead>
            <tr>
              <th>
                <Trans>Time</Trans>
              </th>
              <th>
                <Trans>Action</Trans>
              </th>
              <th>
                <Trans>Entity</Trans>
              </th>
              <th className="max-md:hidden">
                <Trans>Actor</Trans>
              </th>
            </tr>
          </thead>
          <tbody>
            {data.map((row) => (
              <tr key={row.id}>
                {/* DASH-02: relative under 24h, absolute after (../relativeTime). */}
                <td className="mono">{formatRelativeTime(row.created_at)}</td>
                {/* Badge DERIVED from `action` via ACTION_BADGES — RecentActivity
                    has NO status field (T-13-10), so it lives in the Action
                    column rather than a separate Status column repeating it. */}
                <td>
                  <RetroBadge
                    variant={
                      ACTION_BADGES[row.action.toUpperCase()] ?? "neutral"
                    }
                  >
                    {actionLabel(t, row.action)}
                  </RetroBadge>
                </td>
                <td>
                  <EntityCell row={row} />
                </td>
                {/* Actor: the backend joins auth.users for user_name; "—" for
                    system rows. Desktop only — phone width is tight. */}
                <td className="max-md:hidden">{row.user_name || "—"}</td>
              </tr>
            ))}
            {data.length === 0 && (
              <tr>
                <td colSpan={4} className="text-fg-muted">
                  <Trans>No activity yet.</Trans>
                </td>
              </tr>
            )}
          </tbody>
        </RetroTable>
      )}
    </Window>
  );
}
