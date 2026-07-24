-- Organization invitations.

-- name: CreateInvitation :one
INSERT INTO organization_invitations (
    organization_id, email, role_id, invited_by, token_hash, status, expires_at
) VALUES (
    sqlc.arg(organization_id)::uuid,
    sqlc.arg(email)::text,
    sqlc.arg(role_id)::uuid,
    sqlc.narg(invited_by)::uuid,
    sqlc.arg(token_hash)::text,
    'pending',
    sqlc.arg(expires_at)::timestamptz
)
RETURNING id, organization_id, email, role_id, invited_by, status, expires_at, created_at, accepted_at;

-- name: ListInvitationsForOrg :many
SELECT id, organization_id, email, role_id, invited_by, status, expires_at, created_at, accepted_at
FROM organization_invitations
WHERE organization_id = sqlc.arg(organization_id)::uuid
ORDER BY created_at DESC, id DESC;

-- name: ListPendingInvitationsForEmail :many
SELECT id, organization_id, email, role_id, invited_by, status, expires_at, created_at, accepted_at
FROM organization_invitations
WHERE email = sqlc.arg(email)::text AND status = 'pending'
ORDER BY created_at DESC, id DESC;

-- name: GetInvitationByTokenHash :one
SELECT id, organization_id, email, role_id, invited_by, status, expires_at, created_at, accepted_at
FROM organization_invitations
WHERE token_hash = sqlc.arg(token_hash)::text;

-- name: RevokeInvitation :execrows
UPDATE organization_invitations
SET status = 'revoked'
WHERE id = sqlc.arg(id)::uuid
  AND organization_id = sqlc.arg(organization_id)::uuid
  AND status = 'pending';

-- name: MarkInvitationAccepted :execrows
UPDATE organization_invitations
SET status = 'accepted', accepted_at = now()
WHERE id = sqlc.arg(id)::uuid AND status = 'pending';
