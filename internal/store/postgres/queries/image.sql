-- name: InsertUploadedImage :one
-- Inserts a new image row. Caller is expected to have already
-- consulted GetUploadedImageBySHA256 to dedup; on a race the unique
-- constraint on sha256 fires and the caller retries the Get path.
INSERT INTO uploaded_image (mime, bytes, size_bytes, width, height, sha256, created_by)
VALUES ($1, $2, $3, $4, $5, $6, sqlc.narg(created_by)::UUID)
RETURNING id, mime, bytes, size_bytes, width, height, sha256, created_at, created_by;

-- name: GetUploadedImage :one
SELECT id, mime, bytes, size_bytes, width, height, sha256, created_at, created_by
FROM uploaded_image
WHERE id = $1;

-- name: GetUploadedImageBySHA256 :one
SELECT id, mime, bytes, size_bytes, width, height, sha256, created_at, created_by
FROM uploaded_image
WHERE sha256 = $1;

-- name: GetUploadedImageMeta :one
-- Metadata-only fetch used by the GET endpoint for HEAD-style /
-- ETag checks; avoids pulling the bytes back when the client already
-- has a fresh copy.
SELECT id, mime, size_bytes, width, height, sha256, created_at
FROM uploaded_image
WHERE id = $1;

-- name: SetOrganizationImage :exec
UPDATE organizations
SET image_id   = sqlc.narg(image_id)::UUID,
    updated_at = now()
WHERE id = $1;

-- name: SetDeviceImage :exec
UPDATE devices
SET image_id   = sqlc.narg(image_id)::UUID,
    updated_at = now()
WHERE id = $1;

-- name: SetChannelImage :exec
UPDATE channels
SET image_id   = sqlc.narg(image_id)::UUID,
    updated_at = now()
WHERE id = $1;

-- name: SetListingImage :exec
UPDATE listings
SET image_id   = sqlc.narg(image_id)::UUID,
    updated_at = now()
WHERE id = $1;
