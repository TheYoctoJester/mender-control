-- Organization invitations: the minimal onboarding path for the DAG +
-- RBAC world. An org admin invites an email address to a role; the
-- invitee accepts via a single-use token link (surfaced in-app, no
-- SMTP dependency), which creates their membership. New invitees can
-- set a password at accept time; existing users are just added.
--
-- The raw token is never stored -- only its SHA-256 hex digest. role_id
-- references the RBAC roles table so an invitation can carry any grant;
-- the accept path maps it onto the current membership model.

CREATE TABLE organization_invitations (
    id              UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID         NOT NULL,
    email           VARCHAR(320) NOT NULL,
    role_id         UUID         NOT NULL,
    invited_by      UUID,
    token_hash      VARCHAR(64)  NOT NULL,
    status          VARCHAR(16)  NOT NULL DEFAULT 'pending',
    expires_at      TIMESTAMPTZ  NOT NULL,
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT now(),
    accepted_at     TIMESTAMPTZ,

    CONSTRAINT fk_org_invites_organization
        FOREIGN KEY (organization_id) REFERENCES organizations(id) ON DELETE CASCADE,
    CONSTRAINT fk_org_invites_role
        FOREIGN KEY (role_id) REFERENCES roles(id) ON DELETE RESTRICT,
    CONSTRAINT fk_org_invites_invited_by
        FOREIGN KEY (invited_by) REFERENCES users(id) ON DELETE SET NULL,
    CONSTRAINT uq_org_invites_token UNIQUE (token_hash),
    CONSTRAINT ck_org_invites_status CHECK (status IN ('pending', 'accepted', 'revoked', 'expired')),
    CONSTRAINT ck_org_invites_email_lc CHECK (email = lower(email)),
    CONSTRAINT ck_org_invites_email_len CHECK (char_length(email) BETWEEN 3 AND 320)
);

CREATE INDEX ix_org_invites_org_created_at_id
    ON organization_invitations (organization_id, created_at DESC, id DESC);
-- Pending invites are looked up by invitee email for GET /me/invitations.
CREATE INDEX ix_org_invites_email_pending
    ON organization_invitations (email) WHERE status = 'pending';
