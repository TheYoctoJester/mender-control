-- Slice 7: deployments + mender_deployments. Per
-- docs/planning/06-database-schema.md §4.7 / §4.8 and
-- 04-domain-model.md §6.
--
-- The parent `deployments` row is Mender Control's own deployment
-- record (one per "the user clicked Deploy"). `mender_deployments`
-- holds the per-chunk Mender Server deployments — at most
-- chunk_size devices per chunk per `03-mender-server-integration.md`
-- §5. device_deployments (06 §4.9) is deferred to a follow-up
-- slice; aggregated statistics on the chunk row are sufficient
-- for the v1 progress UI.

CREATE TABLE deployments (
    id                    UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    name                  VARCHAR(256) NOT NULL,
    initiated_by_user_id  UUID         NOT NULL,
    catalog_entry_id      UUID         NOT NULL,
    target_device_ids     JSONB        NOT NULL,
    status                VARCHAR(32)  NOT NULL DEFAULT 'pending',
    chunk_size            INTEGER      NOT NULL,
    statistics            JSONB        NOT NULL DEFAULT '{}'::jsonb,
    started_at            TIMESTAMPTZ,
    finished_at           TIMESTAMPTZ,
    aborted_at            TIMESTAMPTZ,
    aborted_by            UUID,
    created_at            TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at            TIMESTAMPTZ  NOT NULL DEFAULT now(),

    CONSTRAINT fk_deployments_initiated_by
        FOREIGN KEY (initiated_by_user_id) REFERENCES users (id)
        ON DELETE RESTRICT ON UPDATE NO ACTION,
    CONSTRAINT fk_deployments_catalog_entry_id
        FOREIGN KEY (catalog_entry_id) REFERENCES catalog_entries (id)
        ON DELETE RESTRICT ON UPDATE NO ACTION,
    CONSTRAINT fk_deployments_aborted_by
        FOREIGN KEY (aborted_by) REFERENCES users (id)
        ON DELETE RESTRICT ON UPDATE NO ACTION,

    CONSTRAINT ck_deployments_status CHECK (status IN
        ('pending', 'in_progress', 'finished', 'aborted', 'failed', 'partial_failure')),
    CONSTRAINT ck_deployments_chunk_size_positive CHECK (chunk_size > 0),
    CONSTRAINT ck_deployments_aborted_consistent
        CHECK ((aborted_at IS NULL) = (aborted_by IS NULL))
);

CREATE INDEX ix_deployments_initiated_by_created
    ON deployments (initiated_by_user_id, created_at DESC);
CREATE INDEX ix_deployments_status
    ON deployments (status);
CREATE INDEX ix_deployments_created_at_id
    ON deployments (created_at DESC, id DESC);
CREATE INDEX ix_deployments_catalog_entry
    ON deployments (catalog_entry_id);

CREATE TABLE mender_deployments (
    id                          UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    deployment_id               UUID         NOT NULL,
    chunk_index                 INTEGER      NOT NULL,
    chunk_total                 INTEGER      NOT NULL,
    mender_deployment_id        VARCHAR(64),
    device_ids                  JSONB        NOT NULL,
    status                      VARCHAR(32)  NOT NULL DEFAULT 'pending',
    creation_status             VARCHAR(32)  NOT NULL DEFAULT 'pending_create',
    creation_error              TEXT         NOT NULL DEFAULT '',
    creation_attempts           INTEGER      NOT NULL DEFAULT 0,
    last_polled_at              TIMESTAMPTZ,
    next_poll_at                TIMESTAMPTZ,
    consecutive_unchanged_polls INTEGER      NOT NULL DEFAULT 0,
    statistics                  JSONB        NOT NULL DEFAULT '{}'::jsonb,
    created_at                  TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at                  TIMESTAMPTZ  NOT NULL DEFAULT now(),

    CONSTRAINT fk_mender_deployments_deployment_id
        FOREIGN KEY (deployment_id) REFERENCES deployments (id)
        ON DELETE CASCADE ON UPDATE NO ACTION,
    CONSTRAINT uq_mender_deployments_chunk
        UNIQUE (deployment_id, chunk_index),
    CONSTRAINT ck_mender_deployments_creation_status CHECK (creation_status IN
        ('pending_create', 'created', 'create_failed')),
    CONSTRAINT ck_mender_deployments_chunk_indices
        CHECK (chunk_index >= 0 AND chunk_index < chunk_total)
);

CREATE INDEX ix_mender_deployments_deployment_id
    ON mender_deployments (deployment_id);
CREATE INDEX ix_mender_deployments_next_poll
    ON mender_deployments (next_poll_at)
    WHERE creation_status = 'created' AND status NOT IN ('finished', 'aborted');
CREATE INDEX ix_mender_deployments_creation_status
    ON mender_deployments (creation_status, created_at)
    WHERE creation_status = 'pending_create';
