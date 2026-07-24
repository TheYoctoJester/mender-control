-- Organization DAG: edges + reflexive-transitive closure maintenance.
--
-- All mutating operations here run inside a transaction that first
-- takes LockOrgGraph (a session-agnostic advisory lock on a constant
-- key) so concurrent edge writes can neither jointly form a cycle nor
-- race the closure maintenance. Reads do not take the lock.

-- name: LockOrgGraph :exec
-- Serialises all org-graph mutations against each other. The constant
-- is an arbitrary but fixed key shared by every edge mutation. Uses
-- the _xact_ variant so the lock releases automatically at
-- commit/rollback.
SELECT pg_advisory_xact_lock(4919);

-- name: SeedOrgClosureSelf :exec
-- Inserts the reflexive (self, self) closure row for a newly created
-- org. Idempotent.
INSERT INTO org_closure (ancestor_id, descendant_id)
VALUES (sqlc.arg(org_id)::uuid, sqlc.arg(org_id)::uuid)
ON CONFLICT DO NOTHING;

-- name: EdgeWouldCreateCycle :one
-- Adding (parent, child) creates a cycle iff child already reaches
-- parent, i.e. (child, parent) is present in the closure.
SELECT EXISTS (
    SELECT 1 FROM org_closure
    WHERE ancestor_id   = sqlc.arg(child_id)::uuid
      AND descendant_id = sqlc.arg(parent_id)::uuid
) AS would_cycle;

-- name: InsertOrgEdge :exec
INSERT INTO org_edges (parent_org_id, child_org_id, created_by)
VALUES (sqlc.arg(parent_id)::uuid, sqlc.arg(child_id)::uuid, sqlc.narg(created_by)::uuid)
ON CONFLICT DO NOTHING;

-- name: InsertEdgeClosure :exec
-- New reachable pairs = every ancestor-or-self of parent paired with
-- every descendant-or-self of child. ON CONFLICT keeps reachability
-- idempotent across diamond paths.
INSERT INTO org_closure (ancestor_id, descendant_id)
SELECT a.ancestor_id, d.descendant_id
FROM org_closure a
CROSS JOIN org_closure d
WHERE a.descendant_id = sqlc.arg(parent_id)::uuid
  AND d.ancestor_id   = sqlc.arg(child_id)::uuid
ON CONFLICT DO NOTHING;

-- name: DeleteOrgEdge :execrows
DELETE FROM org_edges
WHERE parent_org_id = sqlc.arg(parent_id)::uuid
  AND child_org_id  = sqlc.arg(child_id)::uuid;

-- name: DeleteAllOrgClosure :exec
-- Wipes the closure ahead of a full rebuild (used on edge removal,
-- where incremental subtraction is error-prone under a DAG). Cheap at
-- the org counts this product sees.
DELETE FROM org_closure;

-- name: RebuildOrgClosure :exec
-- Rebuilds the entire reflexive-transitive closure from org_edges.
-- UNION (not UNION ALL) dedups, which both terminates the recursion
-- on diamonds and yields one row per reachable pair.
WITH RECURSIVE reach (ancestor_id, descendant_id) AS (
    SELECT id, id FROM organizations
    UNION
    SELECT r.ancestor_id, e.child_org_id
    FROM reach r
    JOIN org_edges e ON e.parent_org_id = r.descendant_id
)
INSERT INTO org_closure (ancestor_id, descendant_id)
SELECT ancestor_id, descendant_id FROM reach
ON CONFLICT DO NOTHING;

-- name: ListOrgAncestors :many
-- Ancestors of the org, excluding itself.
SELECT ancestor_id
FROM org_closure
WHERE descendant_id = sqlc.arg(org_id)::uuid
  AND ancestor_id <> sqlc.arg(org_id)::uuid;

-- name: ListOrgDescendants :many
-- Descendants of the org, excluding itself.
SELECT descendant_id
FROM org_closure
WHERE ancestor_id = sqlc.arg(org_id)::uuid
  AND descendant_id <> sqlc.arg(org_id)::uuid;

-- name: IsOrgAncestor :one
SELECT EXISTS (
    SELECT 1 FROM org_closure
    WHERE ancestor_id   = sqlc.arg(ancestor_id)::uuid
      AND descendant_id = sqlc.arg(descendant_id)::uuid
) AS is_ancestor;

-- name: ListChildEdges :many
SELECT child_org_id
FROM org_edges
WHERE parent_org_id = sqlc.arg(parent_id)::uuid;

-- name: ListParentEdges :many
SELECT parent_org_id
FROM org_edges
WHERE child_org_id = sqlc.arg(child_id)::uuid;

-- name: CountChildEdges :one
SELECT count(*)::bigint AS n
FROM org_edges
WHERE parent_org_id = sqlc.arg(parent_id)::uuid;
