-- name: GetChannel :one
SELECT id, name, description, visible, created_at, updated_at, image_id
FROM channels WHERE id = $1;

-- name: ListChannels :many
SELECT id, name, description, visible, created_at, updated_at, image_id
FROM channels
WHERE
    sqlc.narg(search)::TEXT IS NULL
    OR name ILIKE '%' || sqlc.narg(search)::TEXT || '%'
ORDER BY name ASC, id ASC
LIMIT sqlc.arg(page_size)::INTEGER;

-- name: CreateChannel :one
INSERT INTO channels (id, name, description, visible, created_at, updated_at)
VALUES (gen_random_uuid(), $1, $2, $3, now(), now())
RETURNING id, name, description, visible, created_at, updated_at, image_id;

-- name: UpdateChannel :one
UPDATE channels
SET name        = $2,
    description = $3,
    visible     = $4,
    updated_at  = now()
WHERE id = $1
RETURNING id, name, description, visible, created_at, updated_at, image_id;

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
       l.device_types, l.created_at, l.updated_at, l.image_id,
       cl.added_at, cl.added_by
FROM channel_listings cl
JOIN listings l ON l.id = cl.listing_id
WHERE cl.channel_id = $1
ORDER BY l.name ASC, l.id ASC;

-- name: ListChannelsForListing :many
SELECT c.id, c.name, c.description, c.visible, c.created_at, c.updated_at, c.image_id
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
SELECT c.id, c.name, c.description, c.visible, c.created_at, c.updated_at, c.image_id
FROM channel_subscribers cs
JOIN channels c ON c.id = cs.channel_id
WHERE cs.user_id = $1
ORDER BY c.name ASC, c.id ASC;

-- name: ListEndUserChannels :many
-- End-user feed: the visible channels a user can see. The
-- predicate UNIONs direct user subscriptions with indirect org
-- subscriptions (every member of an org-subscribed channel sees
-- it). DISTINCT folds the case where both gates apply.
SELECT DISTINCT c.id, c.name, c.description, c.visible, c.created_at, c.updated_at, c.image_id
FROM channels c
WHERE c.visible = TRUE
  AND (
      EXISTS (
          SELECT 1 FROM channel_subscribers cs
          WHERE cs.channel_id = c.id AND cs.user_id = $1
      )
      OR EXISTS (
          -- Org-subscription visibility, cascading down the DAG: a user
          -- with a role at org A sees channels subscribed by A and every
          -- descendant of A (roles cascade down, matching VisibleOrgIDs).
          SELECT 1
          FROM channel_org_subscribers cos
          JOIN org_closure oc
              ON oc.descendant_id = cos.organization_id
          JOIN role_assignments ra
              ON ra.org_id = oc.ancestor_id
          WHERE cos.channel_id = c.id AND ra.user_id = $1
      )
  )
ORDER BY c.name ASC, c.id ASC;

-- name: ListEndUserChannelListings :many
-- Listings attached to a specific channel that an end-user can
-- actually deploy: the listing must be device-type-compatible
-- with at least one of the user's actively-owned devices. The
-- caller is responsible for verifying the channel is visible and
-- the user is subscribed (use ListEndUserChannels for that).
WITH owned_device_types AS (
    SELECT array_agg(DISTINCT d.device_type)::TEXT[] AS types
    FROM ownerships o
    JOIN devices d ON o.device_id = d.id
    WHERE o.owner_id = sqlc.arg(owner_id)::UUID
      AND o.unassigned_at IS NULL
      AND d.device_type IS NOT NULL
      AND d.device_type <> ''
)
SELECT l.id, l.name, l.mender_release_name, l.description,
       l.changelog, l.device_types, l.created_at, l.updated_at, l.image_id
FROM listings AS l
JOIN channel_listings cl ON cl.listing_id = l.id
WHERE cl.channel_id = sqlc.arg(channel_id)::UUID
  AND (SELECT types FROM owned_device_types) IS NOT NULL
  AND l.device_types ?| (SELECT types FROM owned_device_types)
ORDER BY l.created_at DESC, l.id DESC;

-- name: AddChannelOrgSubscriber :exec
INSERT INTO channel_org_subscribers (channel_id, organization_id, subscribed_by)
VALUES ($1, $2, $3)
ON CONFLICT (channel_id, organization_id) DO NOTHING;

-- name: RemoveChannelOrgSubscriber :execrows
DELETE FROM channel_org_subscribers
WHERE channel_id = $1 AND organization_id = $2;

-- name: ListChannelOrgSubscribers :many
-- Channel-detail "Organizations" section. Joins organizations
-- so the SPA gets the name + description without a second call.
SELECT o.id, o.name, o.description, cos.subscribed_at
FROM channel_org_subscribers cos
JOIN organizations o ON o.id = cos.organization_id
WHERE cos.channel_id = $1
ORDER BY o.name ASC, o.id ASC;
