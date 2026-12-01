-- name: GetMember :one
SELECT * FROM auth.workspace_members
WHERE workspace_id = $1 AND user_id = $2;

-- name: CreateMember :one
-- Upsert: MemberRepository.Save is both create and update (role change).
INSERT INTO auth.workspace_members (id, workspace_id, user_id, role, invited_by)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (id) DO UPDATE SET role = EXCLUDED.role, updated_at = now()
RETURNING *;

-- name: UpdateMemberRole :one
UPDATE auth.workspace_members
SET role = $3, updated_at = now()
WHERE workspace_id = $1 AND user_id = $2
RETURNING *;

-- name: DeleteMember :exec
DELETE FROM auth.workspace_members
WHERE workspace_id = $1 AND user_id = $2;

-- name: ListMembersByWorkspace :many
SELECT wm.*, u.email, u.full_name
FROM auth.workspace_members wm
JOIN auth.users u ON wm.user_id = u.id
WHERE wm.workspace_id = $1
ORDER BY wm.created_at;

-- name: GetUserRole :one
SELECT role FROM auth.workspace_members
WHERE workspace_id = $1 AND user_id = $2;

-- name: CountWorkspaceOwners :one
SELECT COUNT(*) FROM auth.workspace_members
WHERE workspace_id = $1 AND role = 'owner';

-- name: MemberExists :one
SELECT EXISTS(
    SELECT 1 FROM auth.workspace_members
    WHERE workspace_id = $1 AND user_id = $2
);

-- name: ListWorkspaceMembersByRole :many
-- Lists workspace members with specific roles (for push notifications, etc.)
SELECT wm.id, wm.workspace_id, wm.user_id, wm.role, wm.created_at
FROM auth.workspace_members wm
WHERE wm.workspace_id = $1 AND wm.role = ANY($2::auth.workspace_role_enum[])
ORDER BY wm.created_at;

-- name: GetUserSoleOwnerWorkspaces :many
-- Returns workspaces where the user is the ONLY owner (blocking account deletion)
-- Excludes personal workspaces since they should not block deletion
SELECT w.id, w.name, w.slug, w.is_personal
FROM auth.workspaces w
JOIN auth.workspace_members wm ON w.id = wm.workspace_id
WHERE wm.user_id = $1
  AND wm.role = 'owner'
  AND w.is_personal = false
  AND (
    SELECT COUNT(*) FROM auth.workspace_members
    WHERE workspace_id = w.id AND role = 'owner'
  ) = 1;
