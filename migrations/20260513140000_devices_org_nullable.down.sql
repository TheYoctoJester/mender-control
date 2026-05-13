-- Reverting requires every existing device to have a non-NULL
-- organization_id. Move uncategorized devices into the seeded
-- Default Organization before re-applying NOT NULL.
UPDATE devices SET organization_id = '00000000-0000-0000-0000-000000000001'
    WHERE organization_id IS NULL;

ALTER TABLE devices ALTER COLUMN organization_id SET NOT NULL;
ALTER TABLE devices ALTER COLUMN organization_id
    SET DEFAULT '00000000-0000-0000-0000-000000000001';
