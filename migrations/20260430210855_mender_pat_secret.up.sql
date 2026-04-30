-- Singleton table holding the encrypted Mender Server PAT per
-- docs/planning/06-database-schema.md §4.12 (final form). The rotation
-- companion tables (mender_pat_pending, mender_pat_revoking) arrive in a
-- later slice when the rotation flow is implemented; the doc's note about
-- atomically replacing the active PAT applies once they exist.

CREATE TABLE mender_pat_secret (
    id              INTEGER      PRIMARY KEY DEFAULT 1,
    encrypted_token BYTEA        NOT NULL,
    pat_id          VARCHAR(64)  NOT NULL,
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT now(),

    CONSTRAINT ck_mender_pat_secret_singleton CHECK (id = 1)
);
