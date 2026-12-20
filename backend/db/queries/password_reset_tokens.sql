-- name: CreatePasswordResetToken :exec
INSERT INTO auth.password_reset_tokens (user_id, token_hash, expires_at)
VALUES ($1, $2, $3);

-- name: ConsumePasswordResetToken :one
-- Atomically burns a live token and returns its user. Single statement so two
-- concurrent resets with the same link can't both succeed.
UPDATE auth.password_reset_tokens
SET used_at = now()
WHERE token_hash = $1 AND used_at IS NULL AND expires_at > now()
RETURNING user_id;
