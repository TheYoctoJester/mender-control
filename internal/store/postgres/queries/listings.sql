-- name: GetListing :one
SELECT id, name, mender_release_name, description, changelog,
       device_types, created_at, updated_at, image_id
FROM listings
WHERE id = $1;

-- name: GetListingByMenderReleaseName :one
SELECT id, name, mender_release_name, description, changelog,
       device_types, created_at, updated_at, image_id
FROM listings
WHERE mender_release_name = $1;

-- name: CreateListing :one
INSERT INTO listings (
    id, name, mender_release_name, description, changelog,
    device_types, created_at, updated_at
) VALUES (
    gen_random_uuid(), $1, $2, $3, $4, $5, $6, $7
)
RETURNING id, name, mender_release_name, description, changelog,
    device_types, created_at, updated_at, image_id;

-- name: UpdateListing :one
UPDATE listings
SET name           = $2,
    description    = $3,
    changelog      = $4,
    device_types   = $5,
    updated_at     = $6
WHERE id = $1
RETURNING id, name, mender_release_name, description, changelog,
    device_types, created_at, updated_at, image_id;

-- name: DeleteListing :execrows
DELETE FROM listings WHERE id = $1;

-- name: ListListings :many
-- Admin list. Filters by case-insensitive substring on name or
-- mender_release_name. Keyset-paginated by created_at + id.
SELECT id, name, mender_release_name, description, changelog,
       device_types, created_at, updated_at, image_id
FROM listings
WHERE
    (
        sqlc.narg(search)::TEXT IS NULL
        OR name ILIKE '%' || sqlc.narg(search)::TEXT || '%'
        OR mender_release_name ILIKE '%' || sqlc.narg(search)::TEXT || '%'
    )
    AND (
        sqlc.narg(cursor_created_at)::TIMESTAMPTZ IS NULL
        OR (created_at, id) < (sqlc.narg(cursor_created_at)::TIMESTAMPTZ, sqlc.narg(cursor_id)::UUID)
    )
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(page_size)::INTEGER;

-- name: ListEndUserListings :many
-- End-user feed. A listing is visible to a user iff it's attached
-- to at least one visible channel the user can see (directly
-- subscribed OR a member of an org-subscribed org) AND the
-- listing's device_types overlap one of the user's actively-owned
-- device types.
WITH owned_device_types AS (
    SELECT array_agg(DISTINCT d.device_type)::TEXT[] AS types
    FROM ownerships o
    JOIN devices d ON o.device_id = d.id
    WHERE o.owner_id = sqlc.arg(owner_id)::UUID
      AND o.unassigned_at IS NULL
      AND d.device_type IS NOT NULL
      AND d.device_type <> ''
)
SELECT DISTINCT l.id, l.name, l.mender_release_name, l.description,
       l.changelog, l.device_types, l.created_at, l.updated_at, l.image_id
FROM listings AS l
JOIN channel_listings cl ON cl.listing_id = l.id
JOIN channels c          ON c.id = cl.channel_id
WHERE c.visible = TRUE
  AND (
      EXISTS (
          SELECT 1 FROM channel_subscribers cs
          WHERE cs.channel_id = c.id
            AND cs.user_id = sqlc.arg(owner_id)::UUID
      )
      OR EXISTS (
          -- Org-subscription visibility, cascading down the DAG.
          SELECT 1
          FROM channel_org_subscribers cos
          JOIN org_closure oc
              ON oc.descendant_id = cos.organization_id
          JOIN role_assignments ra
              ON ra.org_id = oc.ancestor_id
          WHERE cos.channel_id = c.id
            AND ra.user_id = sqlc.arg(owner_id)::UUID
      )
  )
  AND (SELECT types FROM owned_device_types) IS NOT NULL
  AND l.device_types ?| (SELECT types FROM owned_device_types)
  AND (
      sqlc.narg(cursor_created_at)::TIMESTAMPTZ IS NULL
      OR (l.created_at, l.id) < (sqlc.narg(cursor_created_at)::TIMESTAMPTZ, sqlc.narg(cursor_id)::UUID)
  )
ORDER BY l.created_at DESC, l.id DESC
LIMIT sqlc.arg(page_size)::INTEGER;

-- name: IsListingVisibleToUser :one
-- Used by the deployment Create handler to scope end-user
-- deployments: returns TRUE iff the listing is reachable through
-- any visible channel the user can see (directly subscribed OR a
-- member of an org-subscribed org). Device-type overlap is
-- enforced separately on the target device list.
SELECT EXISTS (
    SELECT 1
    FROM channel_listings cl
    JOIN channels c ON c.id = cl.channel_id
    WHERE cl.listing_id = sqlc.arg(listing_id)::UUID
      AND c.visible = TRUE
      AND (
          EXISTS (
              SELECT 1 FROM channel_subscribers cs
              WHERE cs.channel_id = c.id
                AND cs.user_id = sqlc.arg(user_id)::UUID
          )
          OR EXISTS (
              -- Org-subscription visibility, cascading down the DAG.
              SELECT 1
              FROM channel_org_subscribers cos
              JOIN org_closure oc
                  ON oc.descendant_id = cos.organization_id
              JOIN role_assignments ra
                  ON ra.org_id = oc.ancestor_id
              WHERE cos.channel_id = c.id
                AND ra.user_id = sqlc.arg(user_id)::UUID
          )
      )
) AS visible;
