-- name: GetActiveOwnership :one
SELECT id, device_id, owner_id, assigned_at, assigned_by,
       unassigned_at, unassigned_by, notes
FROM ownerships
WHERE device_id = $1 AND unassigned_at IS NULL;

-- name: GetOwnership :one
SELECT id, device_id, owner_id, assigned_at, assigned_by,
       unassigned_at, unassigned_by, notes
FROM ownerships
WHERE id = $1;

-- name: AssignOwnership :one
INSERT INTO ownerships (
    id, device_id, owner_id, assigned_at, assigned_by, notes
) VALUES (
    gen_random_uuid(), $1, $2, $3, $4, $5
)
RETURNING id, device_id, owner_id, assigned_at, assigned_by,
    unassigned_at, unassigned_by, notes;

-- name: UnassignActiveByDevice :execrows
UPDATE ownerships
SET unassigned_at = $2,
    unassigned_by = $3
WHERE device_id = $1 AND unassigned_at IS NULL;

-- name: ListOwnershipHistoryByDevice :many
SELECT id, device_id, owner_id, assigned_at, assigned_by,
       unassigned_at, unassigned_by, notes
FROM ownerships
WHERE device_id = $1
ORDER BY assigned_at DESC, id DESC;

-- name: ListActiveOwnedDeviceIDs :many
SELECT device_id
FROM ownerships
WHERE owner_id = $1 AND unassigned_at IS NULL;
