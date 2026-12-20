import { useQuery } from "@tanstack/react-query";
import { Trans } from "@lingui/react/macro";
import { get } from "@/lib/api";
import { lifecycleVerb, type PendingChangeDTO } from "@/lib/api/pendingChanges";
import { useWorkspace } from "@/features/workspace/useWorkspace";

type Fields = Record<string, unknown>;

// What the queued change would write. The payload is the member's request body
// (new values only), so for a plain update the entity's CURRENT values are read
// on expand (GET on the same path) to show old → new. Legacy rows that carry
// {old_values, new_values} use those directly. A failed read just drops "old".
function splitPayload(payload: PendingChangeDTO["payload"]): {
  next: Fields;
  prev?: Fields;
} {
  const p = payload ?? {};
  if (p.new_values && typeof p.new_values === "object") {
    return { next: p.new_values as Fields, prev: p.old_values as Fields };
  }
  return { next: p };
}

function show(value: unknown): string {
  if (value === null || value === undefined || value === "") return "—";
  return typeof value === "string" ? value : JSON.stringify(value);
}

export function ChangePreview({
  change,
}: Readonly<{ change: PendingChangeDTO }>) {
  const { currentWorkspaceId: wsId } = useWorkspace();
  const { next, prev } = splitPayload(change.payload);
  const path = change.path.split("?")[0];
  const readCurrent =
    !prev &&
    change.action === "update" &&
    !lifecycleVerb(change.path) &&
    Boolean(change.entity_id);
  const current = useQuery({
    queryKey: ["pending-change-current", wsId, path],
    queryFn: () => get<Fields>(`/workspaces/${wsId}${path}`),
    enabled: readCurrent && Boolean(wsId),
    retry: false,
  });
  const old = prev ?? current.data;
  const keys = Object.keys(next);

  if (keys.length === 0) {
    return (
      <p className="font-mono text-12 text-fg-muted">
        <Trans>No field changes.</Trans>
      </p>
    );
  }
  return (
    <dl className="grid grid-cols-[max-content_1fr] gap-x-sp-4 gap-y-sp-1 font-mono text-12">
      {keys.map((key) => (
        <div key={key} className="contents">
          <dt className="text-fg-muted">{key}</dt>
          <dd className="min-w-0 break-words">
            {old && key in old && show(old[key]) !== show(next[key]) && (
              <>
                <span className="text-fg-muted line-through">
                  {show(old[key])}
                </span>
                {" → "}
              </>
            )}
            <span className="text-fg-ink">{show(next[key])}</span>
          </dd>
        </div>
      ))}
    </dl>
  );
}
