-- Slice 5: ownership relation between devices and end users.
-- See docs/planning/04-domain-model.md §4 and 06-database-schema.md §4.5.
CREATE TABLE ownerships (
    id              UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    device_id       UUID         NOT NULL,
    owner_id        UUID         NOT NULL,
    assigned_at     TIMESTAMPTZ  NOT NULL DEFAULT now(),
    assigned_by     UUID         NOT NULL,
    unassigned_at   TIMESTAMPTZ,
    unassigned_by   UUID,
    notes           VARCHAR(1000) NOT NULL DEFAULT '',

    CONSTRAINT fk_ownerships_device_id
        FOREIGN KEY (device_id) REFERENCES devices (id)
        ON DELETE CASCADE ON UPDATE NO ACTION,
    CONSTRAINT fk_ownerships_owner_id
        FOREIGN KEY (owner_id) REFERENCES users (id)
        ON DELETE RESTRICT ON UPDATE NO ACTION,
    CONSTRAINT fk_ownerships_assigned_by
        FOREIGN KEY (assigned_by) REFERENCES users (id)
        ON DELETE RESTRICT ON UPDATE NO ACTION,
    CONSTRAINT fk_ownerships_unassigned_by
        FOREIGN KEY (unassigned_by) REFERENCES users (id)
        ON DELETE RESTRICT ON UPDATE NO ACTION,

    CONSTRAINT ck_ownerships_unassign_consistent
        CHECK ((unassigned_at IS NULL) = (unassigned_by IS NULL))
);

-- Partial unique index: only one active ownership per device.
-- Reassign is a transaction (UPDATE old to set unassigned_at, INSERT
-- new) — the unique constraint applies at commit time.
CREATE UNIQUE INDEX uq_ownerships_active_per_device
    ON ownerships (device_id) WHERE unassigned_at IS NULL;

CREATE INDEX ix_ownerships_owner_id_active
    ON ownerships (owner_id) WHERE unassigned_at IS NULL;

CREATE INDEX ix_ownerships_device_id_history
    ON ownerships (device_id, assigned_at DESC);
