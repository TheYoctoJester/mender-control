-- Device groups. A group is an admin-curated, named bucket inside
-- exactly one organization, holding any number of that org's
-- devices. Membership is many-to-many: a device can sit in zero or
-- many groups. Org admins manage groups; org members see groups
-- read-only and use them to filter device lists.
--
-- Group names are unique within their organization, not globally —
-- two orgs can both own a "QA" group. Image upload reuses the
-- slice-14.5 uploaded_image table via a nullable FK; cleared on
-- image row deletion (ON DELETE SET NULL), matching every other
-- entity that carries an avatar.
--
-- Device ↔ group org-consistency is checked at the API layer, not
-- as a DB CHECK: a CHECK across two tables would require a trigger,
-- and the admin paths that move devices between orgs already run in
-- a pgx tx that wipes stale memberships and audits the change.
--
-- All FKs cascade in the direction that makes sense:
--   • org deleted  → groups gone   → memberships gone
--   • group deleted               → memberships gone
--   • device deleted              → memberships gone
--   • user deleted (added_by/created_by) → row stays, FK nulled

CREATE TABLE device_groups (
    id              UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID         NOT NULL,
    name            VARCHAR(256) NOT NULL,
    description     TEXT         NOT NULL DEFAULT '',
    image_id        UUID                  REFERENCES uploaded_image(id) ON DELETE SET NULL,
    created_by      UUID                  REFERENCES users(id)          ON DELETE SET NULL,
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ  NOT NULL DEFAULT now(),

    CONSTRAINT fk_device_groups_organization
        FOREIGN KEY (organization_id) REFERENCES organizations(id) ON DELETE CASCADE,
    CONSTRAINT uq_device_groups_org_name           UNIQUE (organization_id, name),
    CONSTRAINT ck_device_groups_name_len           CHECK (char_length(name) BETWEEN 1 AND 256),
    CONSTRAINT ck_device_groups_description_len    CHECK (char_length(description) <= 8192)
);

CREATE INDEX ix_device_groups_org_created_at_id
    ON device_groups (organization_id, created_at DESC, id DESC);

CREATE TABLE device_group_members (
    group_id   UUID        NOT NULL,
    device_id  UUID        NOT NULL,
    added_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    added_by   UUID                 REFERENCES users(id) ON DELETE SET NULL,

    PRIMARY KEY (group_id, device_id),
    CONSTRAINT fk_device_group_members_group
        FOREIGN KEY (group_id)  REFERENCES device_groups(id) ON DELETE CASCADE,
    CONSTRAINT fk_device_group_members_device
        FOREIGN KEY (device_id) REFERENCES devices(id)       ON DELETE CASCADE
);

CREATE INDEX ix_device_group_members_device ON device_group_members (device_id);
