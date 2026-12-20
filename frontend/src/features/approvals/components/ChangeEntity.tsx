import { useLingui } from "@lingui/react/macro";
import { entityLabel } from "@/lib/entityLabels";

// The Entity cell of a pending change (approvals + my-changes): translated type
// with the entity's name beneath; a short id (full id in title) only when the
// backend could not resolve a name.
export function ChangeEntity({
  change,
}: Readonly<{
  change: {
    entity_type: string;
    entity_id?: string | null;
    entity_name?: string;
  };
}>) {
  const { t } = useLingui();
  const id = change.entity_id;
  return (
    <>
      <span className="block font-semibold">
        {entityLabel(t, change.entity_type)}
      </span>
      {change.entity_name ? (
        <span className="block text-12 text-fg-muted">
          {change.entity_name}
        </span>
      ) : (
        id && (
          <span className="block font-mono text-12 text-fg-muted" title={id}>
            {id.length > 8 ? `${id.slice(0, 8)}…` : id}
          </span>
        )
      )}
    </>
  );
}
