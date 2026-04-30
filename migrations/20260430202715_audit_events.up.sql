-- Audit log table per docs/planning/06-database-schema.md §4.10. Append-only at
-- the application layer; only the maintenance compaction job ever issues
-- DELETE against this table.

CREATE TABLE audit_events (
    id              UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    occurred_at     TIMESTAMPTZ  NOT NULL DEFAULT now(),
    actor_id        UUID,
    actor_email     VARCHAR(320) NOT NULL DEFAULT '',
    action          VARCHAR(128) NOT NULL,
    subject_type    VARCHAR(32)  NOT NULL,
    subject_id      VARCHAR(128) NOT NULL,
    severity        VARCHAR(32)  NOT NULL DEFAULT 'info',
    metadata        JSONB        NOT NULL DEFAULT '{}'::jsonb,

    CONSTRAINT ck_audit_severity CHECK (severity IN ('info', 'warning', 'error'))
    -- No FK on actor_id; the audit log must survive user lifecycle.
);

CREATE INDEX ix_audit_occurred_at_id
    ON audit_events (occurred_at DESC, id DESC);
CREATE INDEX ix_audit_actor_occurred
    ON audit_events (actor_id, occurred_at DESC) WHERE actor_id IS NOT NULL;
CREATE INDEX ix_audit_subject
    ON audit_events (subject_type, subject_id);
CREATE INDEX ix_audit_action_occurred
    ON audit_events (action, occurred_at DESC);
CREATE INDEX gix_audit_metadata
    ON audit_events USING GIN (metadata);
