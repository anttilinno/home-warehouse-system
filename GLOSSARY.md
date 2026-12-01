# Glossary

**Pending change** — a member's write to an approval-gated entity, stored as the
request they sent (method, workspace-relative path, body, Idempotency-Key)
instead of being applied. It is `pending` until an owner/admin approves or
rejects it. See `docs/APPROVAL_PIPELINE.md`.

**Replay** — applying an approved pending change by re-sending the member's
stored request through the workspace router as the requester, so it runs the
same handler as a direct write.
