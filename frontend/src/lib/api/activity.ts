import { get } from "@/lib/api";

// GET /workspaces/{ws}/activity/{ENTITY_TYPE}/{id} — the audit rows the backend
// mirrors from entity SSE events (activity/sse_tap.go). entity_type is the
// UPPERCASE enum (ITEM, INVENTORY, …); lowercase is a 400. metadata is the
// event payload, which carries the actor's display name as user_name.
export interface ActivityLogEntry {
  id: string;
  user_id?: string;
  action: string;
  entity_type: string;
  entity_id: string;
  entity_name: string;
  changes?: Record<string, unknown>;
  metadata?: Record<string, unknown>;
  occurred_at: string;
}

export const activityApi = {
  listByEntity(
    wsId: string,
    entityType: string,
    entityId: string,
    limit = 50,
  ): Promise<{ items: ActivityLogEntry[] }> {
    return get<{ items: ActivityLogEntry[] }>(
      `/workspaces/${wsId}/activity/${entityType}/${entityId}?limit=${limit}`,
    );
  },
};
