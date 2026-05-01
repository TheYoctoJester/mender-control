-- Slice 6.5: session impersonation. The session row's user_id is
-- still the session owner (the admin who logged in); when
-- impersonated_user_id is non-null, the auth layer treats the
-- request as if it came from that user. The admin's original
-- identity is recoverable from the same row, so "stop
-- impersonation" is a single UPDATE that clears the column.
ALTER TABLE sessions
    ADD COLUMN impersonated_user_id UUID;

ALTER TABLE sessions
    ADD CONSTRAINT fk_sessions_impersonated_user_id
        FOREIGN KEY (impersonated_user_id) REFERENCES users (id)
        ON DELETE CASCADE ON UPDATE NO ACTION;

CREATE INDEX ix_sessions_impersonated_user_id
    ON sessions (impersonated_user_id) WHERE impersonated_user_id IS NOT NULL;
