-- Devices cache table per docs/planning/06-database-schema.md §4.4. Mender
-- Server is authoritative; this is a synced cache populated by the
-- device-sync worker (slice 4.2). The id column is not generated
-- locally — it is the Mender Server UUID, copied verbatim, and is the
-- only externally-supplied primary key in the schema.

CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE TABLE devices (
    id                    UUID         PRIMARY KEY,
    name                  VARCHAR(256) NOT NULL DEFAULT '',
    status                VARCHAR(32)  NOT NULL,
    device_type           VARCHAR(256) NOT NULL,
    installed_artifact    VARCHAR(256) NOT NULL DEFAULT '',
    last_seen_at          TIMESTAMPTZ,
    last_inventory_sync   TIMESTAMPTZ  NOT NULL DEFAULT now(),
    inventory_attrs       JSONB        NOT NULL DEFAULT '{}'::jsonb,
    tags                  JSONB        NOT NULL DEFAULT '{}'::jsonb,
    search_text           TEXT         GENERATED ALWAYS AS (
                              coalesce(name, '') || ' ' ||
                              coalesce(device_type, '') || ' ' ||
                              coalesce(installed_artifact, '') || ' ' ||
                              coalesce(inventory_attrs::text, '')
                          ) STORED,
    created_at            TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at            TIMESTAMPTZ  NOT NULL DEFAULT now(),

    CONSTRAINT ck_devices_status CHECK (status IN
        ('accepted', 'pending', 'rejected', 'preauthorized', 'noauth', 'decommissioned'))
);

CREATE INDEX ix_devices_status            ON devices (status);
CREATE INDEX ix_devices_device_type       ON devices (device_type);
CREATE INDEX ix_devices_last_seen_at      ON devices (last_seen_at DESC NULLS LAST);
CREATE INDEX ix_devices_created_at_id     ON devices (created_at DESC, id DESC);
CREATE INDEX gix_devices_inventory_attrs  ON devices USING GIN (inventory_attrs);
CREATE INDEX gix_devices_tags             ON devices USING GIN (tags);
CREATE INDEX gix_devices_search_text_trgm ON devices USING GIN (search_text gin_trgm_ops);
