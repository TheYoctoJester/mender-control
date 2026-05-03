ALTER TABLE system_config DROP CONSTRAINT IF EXISTS ck_system_config_secondary_color;
ALTER TABLE system_config DROP COLUMN IF EXISTS branding_secondary_color;
ALTER TABLE system_config ALTER COLUMN branding_primary_color SET DEFAULT '#000000';
