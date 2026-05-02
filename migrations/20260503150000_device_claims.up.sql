-- Slice 12: device claim workflow.
--
-- A regular org member expresses interest in an unassigned device
-- with a "claim". An org admin (NOT the claimant) accepts or
-- rejects. Accept atomically writes the ownership row and
-- auto-rejects sibling pending claims for the same device.
--
-- See docs/planning/04-domain-model.md §16 (Claim) for the full
-- lifecycle and the cascade rules; the slice 12 polish-log entry
-- in docs/PROGRESS.md walks through the implementation.

CREATE TABLE device_claims (
    id              UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    device_id       UUID         NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    organization_id UUID         NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    claimant_id     UUID         NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    status          VARCHAR(16)  NOT NULL,
    note            TEXT         NOT NULL DEFAULT '',
    resolved_at     TIMESTAMPTZ,
    resolved_by     UUID         REFERENCES users(id) ON DELETE SET NULL,
    resolution_note TEXT         NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ  NOT NULL DEFAULT now(),

    CONSTRAINT ck_device_claims_status CHECK (status IN
        ('pending', 'accepted', 'rejected', 'cancelled', 'auto_rejected')),
    -- Pending rows have no resolved_at; non-pending rows do.
    CONSTRAINT ck_device_claims_resolved
        CHECK ((status = 'pending') = (resolved_at IS NULL))
);

-- A given user can have at most one pending claim on a given
-- device. After the claim is resolved (accepted/rejected/cancelled
-- /auto_rejected) the row stays around for audit, and the user
-- can re-claim by inserting a new pending row.
CREATE UNIQUE INDEX uq_device_claims_pending
    ON device_claims (claimant_id, device_id)
    WHERE status = 'pending';

CREATE INDEX ix_device_claims_pending_org
    ON device_claims (organization_id) WHERE status = 'pending';
CREATE INDEX ix_device_claims_pending_device
    ON device_claims (device_id) WHERE status = 'pending';
CREATE INDEX ix_device_claims_claimant
    ON device_claims (claimant_id, created_at DESC);
