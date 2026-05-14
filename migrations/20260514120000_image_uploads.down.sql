ALTER TABLE listings      DROP COLUMN IF EXISTS image_id;
ALTER TABLE channels      DROP COLUMN IF EXISTS image_id;
ALTER TABLE devices       DROP COLUMN IF EXISTS image_id;
ALTER TABLE organizations DROP COLUMN IF EXISTS image_id;
DROP TABLE IF EXISTS uploaded_image;
