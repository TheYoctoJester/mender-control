-- Slice-13: organizations as channel subscribers.
--
-- Mirrors channel_subscribers (channel ↔ user) one level up:
-- a row here grants every member of the organization visibility
-- to the channel. The end-user predicate becomes a UNION of the
-- direct (user) and indirect (via org membership) cases.
--
-- See docs/planning/04-domain-model.md §5 for the slice-8.1
-- channel/listing terminology and slice 11 for organizations.

CREATE TABLE channel_org_subscribers (
    channel_id      UUID         NOT NULL,
    organization_id UUID         NOT NULL,
    subscribed_at   TIMESTAMPTZ  NOT NULL DEFAULT now(),
    subscribed_by   UUID,

    PRIMARY KEY (channel_id, organization_id),
    CONSTRAINT fk_channel_org_subscribers_channel
        FOREIGN KEY (channel_id)      REFERENCES channels(id)      ON DELETE CASCADE,
    CONSTRAINT fk_channel_org_subscribers_org
        FOREIGN KEY (organization_id) REFERENCES organizations(id) ON DELETE CASCADE,
    CONSTRAINT fk_channel_org_subscribers_subscribed_by
        FOREIGN KEY (subscribed_by)   REFERENCES users(id)         ON DELETE SET NULL
);

CREATE INDEX ix_channel_org_subscribers_org ON channel_org_subscribers (organization_id);
