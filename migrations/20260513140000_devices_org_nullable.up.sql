-- Makes devices.organization_id optional ("uncategorized"
-- devices), removing the slice-11 invariant that every device
-- belongs to exactly one organization. The Default Organization
-- row stays as a normal org — admins can rename it, use it as a
-- bucket, or ignore it.
--
-- Background: the org_id column was added in the baseline with
-- NOT NULL + DEFAULT pointing at the seeded Default Organization,
-- so worker syncs landed every device there by default. That
-- made unassigned devices invisible as a state — they were all
-- "in Default Org" instead. Combined with the new by-key claim
-- flow, the cleaner model is:
--
--   - Worker syncs new devices as organization_id = NULL.
--   - Admins place devices into orgs via PATCH; org admins can
--     also receive a placement implicitly by accepting a claim
--     against an uncategorized device (auto-place into the
--     claim's target org).
--
-- Existing devices keep their current organization_id — the
-- migration only relaxes the constraint, it doesn't relocate
-- data.

ALTER TABLE devices ALTER COLUMN organization_id DROP DEFAULT;
ALTER TABLE devices ALTER COLUMN organization_id DROP NOT NULL;
