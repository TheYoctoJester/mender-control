-- Adds devices.claim_key: a short token an end user enters to
-- claim ownership of a device they physically possess. The key
-- replaces the slice-12 "pick a pending device from a list and
-- click Claim" affordance, which leaked all org peers' devices
-- to every member.
--
-- Initial values derive from the first 8 hex characters of the
-- device UUID (zero-friction for the demo population — every
-- existing row gets a usable key without operator action). New
-- inserts must supply a claim_key; the application's device
-- fake / worker upsert path is responsible. Postgres rejects
-- column references inside column DEFAULTs, so we backfill via
-- UPDATE rather than via DEFAULT.
--
-- An admin can rotate the key to a random 8-char value at any
-- time via POST /api/v1/devices/{id}/claim-key/regenerate.
--
-- The unique constraint catches the (very rare) birthday
-- collision; the application catches the resulting 23505 and
-- regenerates the key for the affected device.

-- 1. Add the column NULL so existing rows survive the ALTER.
ALTER TABLE devices ADD COLUMN claim_key VARCHAR(32);

-- 2. Backfill every existing row with its UUID-derived default.
UPDATE devices
SET claim_key = substr(replace(id::text, '-', ''), 1, 8)
WHERE claim_key IS NULL;

-- 3. Lock NOT NULL once every row is populated.
ALTER TABLE devices ALTER COLUMN claim_key SET NOT NULL;

-- 4. Enforce uniqueness. If this fails on backfill, the device-
--    upsert path has a fallback regenerate-on-collision pass.
CREATE UNIQUE INDEX uq_devices_claim_key ON devices (claim_key);
