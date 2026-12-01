# Approval pipeline deepening — design state

Status: **implemented on `feat/approval-replay` (2026-12-01).** Current behaviour is
documented in `docs/APPROVAL_PIPELINE.md`; this file keeps the decisions and why.

Deviations from the summary below, found while implementing:
- Q14 needs no separate membership check: the replay passes through the
  sub-router's own `Workspace` and `ViewerReadOnly` middleware, which load the
  requester's current membership and answer 403 (→ stays pending, 422 to admin).
- The replay runs outside the approval transaction (only the row lock and the
  status update are in it). Handler repos mostly write via the pool anyway, and a
  tx-joined handler failure would abort the tx and turn the admin's 4xx into a 500.
- Q8: the frontend throws a typed `PendingApprovalError` rather than returning a
  result, so every existing `onError` rolls back its optimistic row unchanged.
- Reject now takes the same row lock as approve, so a concurrent approval cannot
  be overwritten with "rejected".
- Q11 follow-up: responses expose `method`/`path`, and the UI labels lifecycle
  changes by their verb rather than `update`.
- A member's capture photo is parked client-side until the queued create is
  approved, then uploaded to the new entity (see docs/APPROVAL_PIPELINE.md).

Origin: candidate from the architecture review (improve-codebase-architecture),
after PR #1 (`1ead8d75`) fixed the verified defects.

## Problem

- `ApprovalMiddleware` (`backend/internal/api/middleware/approval_middleware.go`)
  queues member writes by path shape: `POST /{entity}` → create,
  `PATCH|PUT|DELETE /{entity}/{uuid}` → update/delete; photos, attachments,
  repairs, labels, move pass through; any other deeper path → 403.
- `pendingchange.Service.ApproveChange` applies changes through per-entity
  `apply*Change` copies of handler logic (~740 lines, `service.go` 578–1317)
  plus a hand-kept entity list. Every handler fix has to be repeated there
  (the item partial-update bug fixed in PR #1 was exactly that).

## Current state facts (verified)

- Router order: `JWTAuth` → `CurrentSession` → `/workspaces/{workspace_id}`
  (`Workspace` → `ViewerReadOnly` → `ApprovalMiddleware` → SSE → humachi `wsAPI`).
  No handle to the workspace sub-router is kept in `router.go` today.
- Context keys: `UserContextKey`, `WorkspaceContextKey`, `RoleContextKey`,
  `CurrentSessionIDKey`.
- Activity actor comes from the event's `UserID` (`sse_tap.go`); today the
  actor of an approved change is the reviewer. wishlist and maintenance are not
  in the activity tap map.
- `pending_changes.action` enum = create/update/delete.
- `Idempotency-Key` is a huma header on item, location, container, inventory
  creates only. Store `warehouse.idempotency_keys` keyed `(workspace_id, key)`
  → entity; **no TTL** (rows permanent). Migrations 008/009.
- `ApprovalMiddleware` ignores `Idempotency-Key`; `pending_changes.client_change_id`
  is never written. A member's offline queue re-sending a create today makes two
  pending rows.
- Frontend DTOs don't include `payload`; no 202 handling exists.
- `docs/APPROVAL_PIPELINE.md` is referenced in comments but doesn't exist.

## Settled decisions

| # | Decision |
|---|----------|
| Q1 | One write path. Done = the `apply*Change` copies and the hand-kept entity list are deleted. |
| Q2 | Conflicts: last write wins. |
| Q3 | Requester is credited as activity actor; approver is stored on the pending change. |
| Q4 | Test: testdb integration table asserting "member write + approve ≡ admin direct write". |
| Q5 | Seam (a): **replay** the stored request through the workspace sub-router. Context = requester user, workspace, member role, plus an "approved" flag that only `ApprovalMiddleware` reads (so it passes through). Needs a kept handle to the sub-router in `router.go`. |
| Q8 | Frontend handles 202 `pending_approval` as a typed `PendingApproval` result: "Sent for approval" toast, roll back the optimistic row, no navigation. |
| Q9 | Leave `client_change_id` and `base_updated_at` alone. |
| Q10 | Lifecycle actions (archive, restore, return, extend, complete, status, quantity, mark-used) are queued for approval instead of 403. |
| Q11 | Add columns `method`, `path` (workspace-relative, e.g. `/items/{id}/archive`), `idempotency_key`. Keep `payload`, `entity_type`, `entity_id`, `action` for display; lifecycle routes labelled `update` (no enum change). |
| Q12 | Replay returning 4xx: change stays **pending**, handler error returned to the approving admin, who can reject with a reason. No `failed` status. |
| Q13 | Approve = tx; `SELECT … FOR UPDATE` the pending row; no-op if not pending; replay; on 2xx mark approved; commit. Idempotency key defaults to the pending change id. Repeat DELETE returning 404 counts as success. Accepted: crash window can duplicate creates on routes without idempotency support (category, borrower, label, maintenance, wishlist, loan). |
| Q14 | Before replay, load requester's **current** membership; refuse (stay pending) if they left or are now a viewer. |
| Q15 | Drop candidate #4 (moving events out of handlers); replay emits the handlers' own events. |

| Q16 | Migration adds `method`, `path`, `idempotency_key`; backfills existing pending rows (create → `POST /{plural}`, update → `PATCH /{plural}/{id}` — all 10 entities update via PATCH, verified; delete → `DELETE /{plural}/{id}`), then `method`/`path` NOT NULL. |
| Q17 | Idempotency key = member's `Idempotency-Key` header if sent, else the pending change id. Same key on two pending rows → one entity; second approval gets the original as 2xx. |
| Q18 | Approve keeps returning the pending change; `entity_id` filled for creates from the replayed response's `id`; handler error body only on 4xx. |
| Q19 | `pendingchange.Service` takes a plain `http.Handler` (workspace sub-router, from `router.go`). Replay request = stored method/path/payload, `Content-Type: application/json`, idempotency key, requester context; no cookies/auth headers. Tests pass the real router. |
| Q20 | Create `GLOSSARY.md` (none exists) with **Replay** and **Pending change**. |

## Design summary

**Goal.** One write path. A member's write is stored as the HTTP request it was;
approving it replays that request through the same handlers an admin hits. The
`apply*Change` copies (~740 lines) and the hand-kept entity list are deleted.

**Queueing (`ApprovalMiddleware`).**
- Member POST/PATCH/PUT/DELETE on the 10 entity routes (items, categories,
  locations, containers, inventory, borrowers, loans, labels, maintenance,
  wishlist) is stored as a pending change → 202 `pending_approval`.
- Lifecycle sub-routes (archive, restore, return, extend, complete, status,
  quantity, mark-used) are queued too instead of 403 (Q10). Photos,
  attachments, repairs, labels, move still pass through.
- Stored: `method`, workspace-relative `path`, `payload` (body),
  `idempotency_key` (header or null), plus display fields `entity_type`,
  `entity_id`, `action` (lifecycle → `update`).
- Request carrying the internal "approved" context flag passes straight through.

**Approve (`pendingchange.Service.ApproveChange`).**
1. Tx; `SELECT … FOR UPDATE` the pending row; not pending → no-op.
2. Load requester's current membership; gone or viewer → refuse, stays pending (Q14).
3. Build replay request (Q19): stored method/path/payload, JSON content type,
   `Idempotency-Key` = stored key or pending change id (Q17); context =
   requester user, workspace, member role, approved flag (Q5).
4. `ServeHTTP` on the workspace sub-router into a recorder.
5. 2xx (or 404 on DELETE) → mark approved with approver id, fill `entity_id`
   for creates, commit, return pending change (Q13, Q18).
6. 4xx → stays pending, handler error body returned to the admin (Q12), who may
   reject with a reason.
- Handlers emit their own events; activity actor = requester (Q3, Q15).
- Known gap accepted: crash between replay and commit can duplicate creates on
  routes without idempotency support (category, borrower, label, maintenance,
  wishlist, loan).
- Conflicts: last write wins (Q2).

**Wiring.** `router.go` keeps a handle to the workspace sub-router and hands it to
`pendingchange.Service` as `http.Handler` (set after router build — the
service is constructed before the router exists).

**Migration (011).** Add columns; backfill per Q16; NOT NULL on `method`/`path`.

**Frontend (Q8).** 202 `pending_approval` → typed `PendingApproval` result:
"Sent for approval" toast, roll back optimistic row, no navigation.

**Deleted.** `apply*Change` funcs, `isValidEntityType` list in service,
`client_change_id`/`base_updated_at` untouched (Q9).

**Tests (Q4).** testdb integration table per entity + lifecycle route:
"member write + approve ≡ admin direct write" (same row state, same activity
actor = requester). Plus: idempotent double-approve, same-key two rows → one
entity, replay 4xx stays pending, demoted requester refused, backfilled row
replays.

**Docs.** `GLOSSARY.md` (Q20); write `docs/APPROVAL_PIPELINE.md` (referenced
in comments, missing) or drop those references.
