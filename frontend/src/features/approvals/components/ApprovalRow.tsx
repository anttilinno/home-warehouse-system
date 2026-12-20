import type { MouseEvent } from "react";
import { useLingui } from "@lingui/react/macro";
import { RetroBadge } from "@/components/retro";
import { lifecycleVerb, type PendingChangeDTO } from "@/lib/api/pendingChanges";
import { ChangeEntity } from "./ChangeEntity";
import { ChangePreview } from "./ChangePreview";

const ACTION_VARIANT: Record<
  PendingChangeDTO["action"],
  "info" | "warn" | "danger"
> = {
  create: "info",
  update: "warn",
  delete: "danger",
};

const TOGGLE =
  "cursor-pointer px-sp-2 font-mono text-13 text-fg-ink focus-visible:outline focus-visible:outline-2 focus-visible:outline-border-ink focus-visible:outline-offset-2";

// One /approvals row plus, when open, a detail row previewing the change. The
// row click stays the selection gesture; the toggle is its own button and stops
// propagation so expanding never (de)selects.
export function ApprovalRow({
  change,
  selected,
  open,
  onRowClick,
  onToggle,
}: Readonly<{
  change: PendingChangeDTO;
  selected: boolean;
  open: boolean;
  onRowClick: (id: string, e: MouseEvent) => void;
  onToggle: (id: string) => void;
}>) {
  const { t } = useLingui();
  const detailId = `approval-detail-${change.id}`;
  return (
    <>
      <tr
        aria-selected={selected}
        onClick={(e) => onRowClick(change.id, e)}
        className={`cursor-pointer ${selected ? "bg-titlebar-blue/30" : ""}`}
      >
        <td>
          <span className="font-semibold">{change.requester_name || "—"}</span>
          {change.requester_email && (
            <span className="block font-mono text-11 text-fg-muted">
              {change.requester_email}
            </span>
          )}
        </td>
        <td>
          <ChangeEntity change={change} />
        </td>
        <td>
          <RetroBadge variant={ACTION_VARIANT[change.action]}>
            {lifecycleVerb(change.path) ?? change.action}
          </RetroBadge>
        </td>
        <td className="font-mono tabular-nums text-fg-muted">
          {change.created_at ? change.created_at.slice(0, 10) : "—"}
        </td>
        <td className="text-right">
          <button
            type="button"
            className={TOGGLE}
            aria-expanded={open}
            aria-controls={open ? detailId : undefined}
            aria-label={open ? t`Hide change` : t`Show change`}
            onClick={(e) => {
              e.stopPropagation();
              onToggle(change.id);
            }}
          >
            {open ? "▾" : "▸"}
          </button>
        </td>
      </tr>
      {open && (
        <tr id={detailId}>
          <td colSpan={5} className="bg-bg-panel-2">
            <ChangePreview change={change} />
          </td>
        </tr>
      )}
    </>
  );
}
