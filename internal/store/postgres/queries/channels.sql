-- name: GetChannel :one
SELECT id, name, description, visible, created_at, updated_at
FROM channels WHERE id = $1;

-- name: ListChannels :many
SELECT id, name, description, visible, created_at, updated_at
FROM channels
WHERE
    sqlc.narg(search)::TEXT IS NULL
    OR name ILIKE '%' || sqlc.narg(search)::TEXT || '%'
ORDER BY name ASC, id ASC
LIMIT sqlc.arg(page_size)::INTEGER;

-- name: CreateChannel :one
INSERT INTO channels (id, name, description, visible, created_at, updated_at)
VALUES (gen_random_uuid(), $1, $2, $3, now(), now())
RETURNING id, name, description, visible, created_at, updated_at;

-- name: UpdateChannel :one
UPDATE channels
SET name        = $2,
    description = $3,
    visible     = $4,
    updated_at  = now()
WHERE id = $1
RETURNING id, name, description, visible, created_at, updated_at;

-- name: DeleteChannel :execrows
DELETE FROM channels WHERE id = $1;

-- name: AttachListingToChannel :exec
-- Idempotent: ON CONFLICT keeps re-attaches a no-op.
INSERT INTO channel_listings (channel_id, listing_id, added_by)
VALUES ($1, $2, $3)
ON CONFLICT (channel_id, listing_id) DO NOTHING;

-- name: DetachListingFromChannel :execrows
DELETE FROM channel_listings
WHERE channel_id = $1 AND listing_id = $2;

-- name: ListChannelListings :many
SELECT l.id, l.name, l.mender_release_name, l.description, l.changelog,
       l.device_types, l.created_at, l.updated_at,
       cl.added_at, cl.added_by
FROM channel_listings cl
JOIN listings l ON l.id = cl.listing_id
WHERE cl.channel_id = $1
ORDER BY l.name ASC, l.id ASC;

-- name: ListChannelsForListing :many
SELECT c.id, c.name, c.description, c.visible, c.created_at, c.updated_at
FROM channel_listings cl
JOIN channels c ON c.id = cl.channel_id
WHERE cl.listing_id = $1
ORDER BY c.name ASC, c.id ASC;

-- name: AddChannelSubscriber :exec
INSERT INTO channel_subscribers (channel_id, user_id, subscribed_by)
VALUES ($1, $2, $3)
ON CONFLICT (channel_id, user_id) DO NOTHING;

-- name: RemoveChannelSubscriber :execrows
DELETE FROM channel_subscribers
WHERE channel_id = $1 AND user_id = $2;

-- name: ListChannelSubscribers :many
SELECT u.id, u.email, u.display_name, u.role, cs.subscribed_at, cs.subscribed_by
FROM channel_subscribers cs
JOIN users u ON u.id = cs.user_id
WHERE cs.channel_id = $1
ORDER BY u.email ASC, u.id ASC;

-- name: ListChannelsForUser :many
SELECT c.id, c.name, c.description, c.visible, c.created_at, c.updated_at
FROM channel_subscribers cs
JOIN channels c ON c.id = cs.channel_id
WHERE cs.user_id = $1
ORDER BY c.name ASC, c.id ASC;
