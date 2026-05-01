DROP INDEX IF EXISTS ix_sessions_impersonated_user_id;
ALTER TABLE sessions DROP CONSTRAINT IF EXISTS fk_sessions_impersonated_user_id;
ALTER TABLE sessions DROP COLUMN IF EXISTS impersonated_user_id;
