# Approval pipeline

Workspace **members** can propose writes; **owners/admins** approve or reject
them. Viewers cannot write at all (`ViewerReadOnly`). Owners and admins write
directly.

## Flow

1. A member sends a write (POST/PATCH/PUT/DELETE) to a gated entity route.
2. `ApprovalMiddleware` (`backend/internal/api/middleware/approval_middleware.go`)
   stores it as a **pending change** — the request itself (method,
   workspace-relative path, JSON body, `Idempotency-Key`) plus display fields
   (`entity_type`, `entity_id`, `action`) — and answers
   `202 {"status":"pending_approval","pending_change_id":…}`. Nothing is applied.
3. An owner/admin calls `POST /workspaces/{ws}/pending-changes/{id}/approve`.
   `pendingchange.Service.ApproveChange` **replays** the stored request through
   the `/workspaces/{workspace_id}` sub-router, as the requester.
4. The replayed request runs the same middleware and handler an admin's direct
   write would, so validation, events and the activity log are identical. The
   activity row credits the **requester**; the approver is stored on the pending
   change (`reviewed_by`).

There is one write path. No per-entity "apply" code exists to drift from the
handlers.

## What is gated

Entities: items, categories, locations, containers, inventory, borrowers,
loans, labels, maintenance, wishlist.

| Member request | Result |
|---|---|
| `POST /{entity}` | queued as `create` |
| `PATCH\|PUT /{entity}/{id}` | queued as `update` |
| `DELETE /{entity}/{id}` | queued as `delete` (inventory/loans: passed to the router, which has no such route) |
| `* /{entity}/{id}/{action}` — archive, restore, return, extend, complete, status, quantity, mark-used | queued as `update` |
| `/{entity}/{id}/{photos\|attachments\|repairs\|labels\|move}/…` | passed through un-gated |
| anything else under a gated entity | 403 |

The pass-through sub-resources (photos, attachments, repair logs, movements,
item label links) are deliberately excluded: they hang off a parent entity that
is itself gated. Favorites and activity are not gated paths.

## Approve semantics

- In one transaction: `SELECT … FOR UPDATE` the pending row. A change that is no
  longer pending is a no-op (double-click or retry returns 200, replays nothing).
  Reject takes the same lock.
- Replay outcome:
  - **2xx** → approved; for a create, `entity_id` is filled from the response `id`.
  - **404 on a DELETE** → approved (already gone).
  - **4xx** → stays pending; approve returns 422 with the handler's message so the
    admin can reject with a reason. This includes a requester who has since left
    the workspace or become a viewer: the replay passes through `Workspace` and
    `ViewerReadOnly` with their *current* membership.
  - **5xx** → stays pending; approve returns 500.
- Replays send `Idempotency-Key` = the member's own key if they sent one, else the
  pending change id. Item, location, container and inventory creates dedupe on it,
  so two pending creates with the same key produce one entity.

### Known gap

Handler writes are not inside the approval transaction. If the server dies after
the replay succeeded but before the change is marked approved, the change stays
pending and approving it again replays again. Every create route dedupes on the
replay's stable Idempotency-Key (migration 012), so the second replay returns
the first entity. What remains: the key check is not atomic with the create, so
a crash between the entity insert and the key insert still duplicates. See
`.planning/APPROVAL-REPLAY-DESIGN.md` (Q13).

## Frontend

`lib/api.ts` turns the 202 into a thrown `PendingApprovalError`. Every write path
therefore rolls back its optimistic row and stays on the page;
`toastWriteError` (`lib/formError.ts`) shows "Sent for approval" instead of the
error toast.

Pending-change responses carry `method` and `path`. The Approvals and My Changes
tables show a lifecycle action by its verb (`archive`, `return`, …) instead of
a bare `update` (`lifecycleVerb`, `lib/api/pendingChanges.ts`).

A member's `/capture` with a photo: the create is queued, so the photo has no
entity yet. `captureMutationFn` parks it in the idb photo store under the
pending change id; `useDeferredCapturePhotos` (mounted in the shell) watches the
member's own changes and uploads it to the created entity once approved, or
drops it if rejected.

## Tests

`backend/tests/integration/approval_replay_test.go` runs every gated write
twice — directly as the owner and queued by a member then approved — and
asserts both leave the same entity state and activity attribution.
