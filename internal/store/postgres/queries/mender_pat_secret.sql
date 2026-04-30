-- name: GetMenderPATSecret :one
SELECT encrypted_token, pat_id, created_at
FROM mender_pat_secret
WHERE id = 1;

-- name: UpsertMenderPATSecret :exec
INSERT INTO mender_pat_secret (id, encrypted_token, pat_id, created_at)
VALUES (1, $1, $2, $3)
ON CONFLICT (id) DO UPDATE SET
    encrypted_token = EXCLUDED.encrypted_token,
    pat_id          = EXCLUDED.pat_id,
    created_at      = EXCLUDED.created_at;

-- name: DeleteMenderPATSecret :exec
DELETE FROM mender_pat_secret WHERE id = 1;
