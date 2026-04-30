-- Initial schema for slice 1 per docs/planning/09-conventions.md §15.
-- Covers the pgcrypto extension and the users + sessions tables defined in
-- docs/planning/06-database-schema.md §1.4, §4.1, §4.2.

CREATE EXTENSION IF NOT EXISTS "pgcrypto";

CREATE TABLE users (
    id              UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    email           VARCHAR(320) NOT NULL,
    display_name    VARCHAR(256) NOT NULL,
    role            VARCHAR(32)  NOT NULL,
    status          VARCHAR(32)  NOT NULL DEFAULT 'active',
    password_hash   VARCHAR(255) NOT NULL,
    last_login_at   TIMESTAMPTZ,
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ  NOT NULL DEFAULT now(),

    CONSTRAINT uq_users_email     UNIQUE (email),
    CONSTRAINT ck_users_role      CHECK (role IN ('end_user', 'customer_admin')),
    CONSTRAINT ck_users_status    CHECK (status IN ('active', 'disabled')),
    CONSTRAINT ck_users_email_lc  CHECK (email = lower(email))
);

CREATE INDEX ix_users_role_status   ON users (role, status);
CREATE INDEX ix_users_created_at_id ON users (created_at DESC, id DESC);

CREATE TABLE sessions (
    id           VARCHAR(64)  PRIMARY KEY,
    user_id      UUID         NOT NULL,
    created_at   TIMESTAMPTZ  NOT NULL DEFAULT now(),
    expires_at   TIMESTAMPTZ  NOT NULL,
    ip_addr      INET,
    user_agent   VARCHAR(256),

    CONSTRAINT fk_sessions_user_id
        FOREIGN KEY (user_id) REFERENCES users(id)
        ON DELETE CASCADE ON UPDATE NO ACTION
);

CREATE INDEX ix_sessions_user_id    ON sessions (user_id);
CREATE INDEX ix_sessions_expires_at ON sessions (expires_at);
