-- Slice rebrand: ship the mender.io identity as defaults, and add a
-- second admin-configurable color so the SPA can use distinct
-- primary (CTA) and secondary (link / outline) accents.

ALTER TABLE system_config
    ADD COLUMN branding_secondary_color VARCHAR(7) NOT NULL DEFAULT '#01869E';

ALTER TABLE system_config
    ADD CONSTRAINT ck_system_config_secondary_color
    CHECK (branding_secondary_color ~ '^#[0-9a-fA-F]{6}$');

-- New default for the existing primary column. Future installs ship
-- with the mender.io magenta out of the box.
ALTER TABLE system_config
    ALTER COLUMN branding_primary_color SET DEFAULT '#921267';

-- Backfill the bootstrapped row so existing dev/test installs pick
-- up the rebrand on next migrate. Restricted to rows that still
-- carry the placeholder black so a previously-customised primary
-- color is preserved.
UPDATE system_config
   SET branding_primary_color = '#921267'
 WHERE branding_primary_color = '#000000';
