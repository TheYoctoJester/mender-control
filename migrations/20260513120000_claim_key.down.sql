DROP INDEX IF EXISTS uq_devices_claim_key;
ALTER TABLE devices DROP COLUMN IF EXISTS claim_key;
