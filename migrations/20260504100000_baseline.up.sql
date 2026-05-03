-- Squashed baseline schema, 2026-05-03.
--
-- Replaces the per-slice migrations 20260430195319_initial_schema
-- through 20260504080000_branding_secondary_color. Those iterative
-- files have been removed; their accumulated effect is captured
-- here, freed of the data-fixup / column-rename kludges they
-- needed during development (the customer_admin → platform_admin
-- enum rename, the two-step nullable-add-then-NOT-NULL on
-- devices.organization_id, the rebrand backfill that flipped
-- branding_primary_color from #000000 to #921267, etc.).
--
-- The schema produced is identical to the post-migration state of
-- the dev database on 2026-05-03; pg_dump --schema-only of that
-- DB is the source. River's tables and the schema_migrations
-- bookkeeping are deliberately out of scope here — River creates
-- its own on worker startup, and golang-migrate manages its own
-- bookkeeping table.
--
-- Bootstrap data appended at the bottom: the system_config
-- singleton (id=1) and the Default Organization
-- (00000000-0000-0000-0000-000000000001).

--
-- Name: pg_trgm; Type: EXTENSION; Schema: -; Owner: -
--

CREATE EXTENSION IF NOT EXISTS pg_trgm WITH SCHEMA public;

--
-- Name: pgcrypto; Type: EXTENSION; Schema: -; Owner: -
--

CREATE EXTENSION IF NOT EXISTS pgcrypto WITH SCHEMA public;

--
-- Name: audit_events; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.audit_events (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    occurred_at timestamp with time zone DEFAULT now() NOT NULL,
    actor_id uuid,
    actor_email character varying(320) DEFAULT ''::character varying NOT NULL,
    action character varying(128) NOT NULL,
    subject_type character varying(32) NOT NULL,
    subject_id character varying(128) NOT NULL,
    severity character varying(32) DEFAULT 'info'::character varying NOT NULL,
    metadata jsonb DEFAULT '{}'::jsonb NOT NULL,
    CONSTRAINT ck_audit_severity CHECK (((severity)::text = ANY ((ARRAY['info'::character varying, 'warning'::character varying, 'error'::character varying])::text[])))
);

--
-- Name: channel_listings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.channel_listings (
    channel_id uuid NOT NULL,
    listing_id uuid NOT NULL,
    added_at timestamp with time zone DEFAULT now() NOT NULL,
    added_by uuid
);

--
-- Name: channel_subscribers; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.channel_subscribers (
    channel_id uuid NOT NULL,
    user_id uuid NOT NULL,
    subscribed_at timestamp with time zone DEFAULT now() NOT NULL,
    subscribed_by uuid
);

--
-- Name: channels; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.channels (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    name character varying(256) NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    visible boolean DEFAULT true NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT ck_channels_description_len CHECK ((length(description) <= 8192)),
    CONSTRAINT ck_channels_name_len CHECK (((length((name)::text) >= 1) AND (length((name)::text) <= 256)))
);

--
-- Name: deployments; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.deployments (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    name character varying(256) NOT NULL,
    initiated_by_user_id uuid NOT NULL,
    release_id uuid NOT NULL,
    target_device_ids jsonb NOT NULL,
    status character varying(32) DEFAULT 'pending'::character varying NOT NULL,
    chunk_size integer NOT NULL,
    statistics jsonb DEFAULT '{}'::jsonb NOT NULL,
    started_at timestamp with time zone,
    finished_at timestamp with time zone,
    aborted_at timestamp with time zone,
    aborted_by uuid,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT ck_deployments_aborted_consistent CHECK (((aborted_at IS NULL) = (aborted_by IS NULL))),
    CONSTRAINT ck_deployments_chunk_size_positive CHECK ((chunk_size > 0)),
    CONSTRAINT ck_deployments_status CHECK (((status)::text = ANY ((ARRAY['pending'::character varying, 'in_progress'::character varying, 'finished'::character varying, 'aborted'::character varying, 'failed'::character varying, 'partial_failure'::character varying])::text[])))
);

--
-- Name: device_claims; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.device_claims (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    device_id uuid NOT NULL,
    organization_id uuid NOT NULL,
    claimant_id uuid NOT NULL,
    status character varying(16) NOT NULL,
    note text DEFAULT ''::text NOT NULL,
    resolved_at timestamp with time zone,
    resolved_by uuid,
    resolution_note text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT ck_device_claims_resolved CHECK ((((status)::text = 'pending'::text) = (resolved_at IS NULL))),
    CONSTRAINT ck_device_claims_status CHECK (((status)::text = ANY ((ARRAY['pending'::character varying, 'accepted'::character varying, 'rejected'::character varying, 'cancelled'::character varying, 'auto_rejected'::character varying])::text[])))
);

--
-- Name: devices; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.devices (
    id uuid NOT NULL,
    name character varying(256) DEFAULT ''::character varying NOT NULL,
    status character varying(32) NOT NULL,
    device_type character varying(256) NOT NULL,
    installed_artifact character varying(256) DEFAULT ''::character varying NOT NULL,
    last_seen_at timestamp with time zone,
    last_inventory_sync timestamp with time zone DEFAULT now() NOT NULL,
    inventory_attrs jsonb DEFAULT '{}'::jsonb NOT NULL,
    tags jsonb DEFAULT '{}'::jsonb NOT NULL,
    search_text text GENERATED ALWAYS AS ((((((((COALESCE(name, ''::character varying))::text || ' '::text) || (COALESCE(device_type, ''::character varying))::text) || ' '::text) || (COALESCE(installed_artifact, ''::character varying))::text) || ' '::text) || COALESCE((inventory_attrs)::text, ''::text))) STORED,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    organization_id uuid DEFAULT '00000000-0000-0000-0000-000000000001'::uuid NOT NULL,
    CONSTRAINT ck_devices_status CHECK (((status)::text = ANY ((ARRAY['accepted'::character varying, 'pending'::character varying, 'rejected'::character varying, 'preauthorized'::character varying, 'noauth'::character varying, 'decommissioned'::character varying])::text[])))
);

--
-- Name: listings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.listings (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    name character varying(256) NOT NULL,
    mender_release_name character varying(256) NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    changelog text DEFAULT ''::text NOT NULL,
    device_types jsonb DEFAULT '[]'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT ck_listings_changelog_len CHECK ((length(changelog) <= 8192)),
    CONSTRAINT ck_listings_description_len CHECK ((length(description) <= 8192))
);

--
-- Name: mender_deployments; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.mender_deployments (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    deployment_id uuid NOT NULL,
    chunk_index integer NOT NULL,
    chunk_total integer NOT NULL,
    mender_deployment_id character varying(64),
    device_ids jsonb NOT NULL,
    status character varying(32) DEFAULT 'pending'::character varying NOT NULL,
    creation_status character varying(32) DEFAULT 'pending_create'::character varying NOT NULL,
    creation_error text DEFAULT ''::text NOT NULL,
    creation_attempts integer DEFAULT 0 NOT NULL,
    last_polled_at timestamp with time zone,
    next_poll_at timestamp with time zone,
    consecutive_unchanged_polls integer DEFAULT 0 NOT NULL,
    statistics jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT ck_mender_deployments_chunk_indices CHECK (((chunk_index >= 0) AND (chunk_index < chunk_total))),
    CONSTRAINT ck_mender_deployments_creation_status CHECK (((creation_status)::text = ANY ((ARRAY['pending_create'::character varying, 'created'::character varying, 'create_failed'::character varying])::text[])))
);

--
-- Name: mender_pat_secret; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.mender_pat_secret (
    id integer DEFAULT 1 NOT NULL,
    encrypted_token bytea NOT NULL,
    pat_id character varying(64) NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT ck_mender_pat_secret_singleton CHECK ((id = 1))
);

--
-- Name: mender_releases; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.mender_releases (
    name character varying(256) NOT NULL,
    device_types jsonb DEFAULT '[]'::jsonb NOT NULL,
    artifact_count integer DEFAULT 0 NOT NULL,
    modified_at timestamp with time zone,
    last_synced_at timestamp with time zone NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT ck_mender_releases_artifact_count_nonneg CHECK ((artifact_count >= 0)),
    CONSTRAINT ck_mender_releases_name_len CHECK (((length((name)::text) >= 1) AND (length((name)::text) <= 256)))
);

--
-- Name: organization_members; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.organization_members (
    user_id uuid NOT NULL,
    organization_id uuid NOT NULL,
    role character varying(16) NOT NULL,
    joined_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT ck_org_members_role CHECK (((role)::text = ANY ((ARRAY['admin'::character varying, 'member'::character varying])::text[])))
);

--
-- Name: organizations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.organizations (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    name character varying(256) NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT ck_organizations_description_len CHECK ((char_length(description) <= 8192)),
    CONSTRAINT ck_organizations_name_len CHECK (((char_length((name)::text) >= 1) AND (char_length((name)::text) <= 256)))
);

--
-- Name: ownerships; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ownerships (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    device_id uuid NOT NULL,
    owner_id uuid NOT NULL,
    assigned_at timestamp with time zone DEFAULT now() NOT NULL,
    assigned_by uuid NOT NULL,
    unassigned_at timestamp with time zone,
    unassigned_by uuid,
    notes character varying(1000) DEFAULT ''::character varying NOT NULL,
    CONSTRAINT ck_ownerships_unassign_consistent CHECK (((unassigned_at IS NULL) = (unassigned_by IS NULL)))
);

--
-- Name: sessions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sessions (
    id character varying(64) NOT NULL,
    user_id uuid NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    ip_addr inet,
    user_agent character varying(256),
    impersonated_user_id uuid
);

--
-- Name: system_config; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.system_config (
    id integer DEFAULT 1 NOT NULL,
    mender_server_url character varying(512) DEFAULT ''::character varying NOT NULL,
    mender_pat_state character varying(32) DEFAULT 'unconfigured'::character varying NOT NULL,
    mender_pat_expires_at timestamp with time zone,
    mender_pat_last_verified_at timestamp with time zone,
    mender_webhook_secret bytea,
    branding_primary_color character varying(7) DEFAULT '#921267'::character varying NOT NULL,
    branding_logo_url character varying(512) DEFAULT ''::character varying NOT NULL,
    branding_product_name character varying(128) DEFAULT 'Mender Control'::character varying NOT NULL,
    poll_base_interval_seconds integer DEFAULT 30 NOT NULL,
    device_sync_interval_seconds integer DEFAULT 900 NOT NULL,
    audit_retention_days integer DEFAULT 365 NOT NULL,
    session_duration_seconds integer DEFAULT 86400 NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_by uuid,
    branding_secondary_color character varying(7) DEFAULT '#01869E'::character varying NOT NULL,
    CONSTRAINT ck_system_config_color CHECK (((branding_primary_color)::text ~ '^#[0-9a-fA-F]{6}$'::text)),
    CONSTRAINT ck_system_config_intervals CHECK (((poll_base_interval_seconds >= 5) AND (device_sync_interval_seconds >= 60) AND (audit_retention_days >= 1) AND (session_duration_seconds >= 300))),
    CONSTRAINT ck_system_config_pat_state CHECK (((mender_pat_state)::text = ANY ((ARRAY['unconfigured'::character varying, 'valid'::character varying, 'expiring_soon'::character varying, 'expiring_imminent'::character varying, 'invalid'::character varying, 'unknown'::character varying])::text[]))),
    CONSTRAINT ck_system_config_secondary_color CHECK (((branding_secondary_color)::text ~ '^#[0-9a-fA-F]{6}$'::text)),
    CONSTRAINT ck_system_config_singleton CHECK ((id = 1))
);

--
-- Name: users; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.users (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    email character varying(320) NOT NULL,
    display_name character varying(256) NOT NULL,
    role character varying(32) NOT NULL,
    status character varying(32) DEFAULT 'active'::character varying NOT NULL,
    password_hash character varying(255) NOT NULL,
    last_login_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT ck_users_email_lc CHECK (((email)::text = lower((email)::text))),
    CONSTRAINT ck_users_role CHECK (((role)::text = ANY ((ARRAY['platform_admin'::character varying, 'regular'::character varying])::text[]))),
    CONSTRAINT ck_users_status CHECK (((status)::text = ANY ((ARRAY['active'::character varying, 'disabled'::character varying])::text[])))
);

--
-- Name: audit_events audit_events_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.audit_events
    ADD CONSTRAINT audit_events_pkey PRIMARY KEY (id);

--
-- Name: listings catalog_entries_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.listings
    ADD CONSTRAINT catalog_entries_pkey PRIMARY KEY (id);

--
-- Name: channel_listings catalog_memberships_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_listings
    ADD CONSTRAINT catalog_memberships_pkey PRIMARY KEY (channel_id, listing_id);

--
-- Name: channel_subscribers catalog_subscribers_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_subscribers
    ADD CONSTRAINT catalog_subscribers_pkey PRIMARY KEY (channel_id, user_id);

--
-- Name: channels catalogs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channels
    ADD CONSTRAINT catalogs_pkey PRIMARY KEY (id);

--
-- Name: deployments deployments_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deployments
    ADD CONSTRAINT deployments_pkey PRIMARY KEY (id);

--
-- Name: device_claims device_claims_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.device_claims
    ADD CONSTRAINT device_claims_pkey PRIMARY KEY (id);

--
-- Name: devices devices_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.devices
    ADD CONSTRAINT devices_pkey PRIMARY KEY (id);

--
-- Name: mender_deployments mender_deployments_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.mender_deployments
    ADD CONSTRAINT mender_deployments_pkey PRIMARY KEY (id);

--
-- Name: mender_pat_secret mender_pat_secret_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.mender_pat_secret
    ADD CONSTRAINT mender_pat_secret_pkey PRIMARY KEY (id);

--
-- Name: mender_releases mender_releases_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.mender_releases
    ADD CONSTRAINT mender_releases_pkey PRIMARY KEY (name);

--
-- Name: organization_members organization_members_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.organization_members
    ADD CONSTRAINT organization_members_pkey PRIMARY KEY (user_id, organization_id);

--
-- Name: organizations organizations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.organizations
    ADD CONSTRAINT organizations_pkey PRIMARY KEY (id);

--
-- Name: ownerships ownerships_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ownerships
    ADD CONSTRAINT ownerships_pkey PRIMARY KEY (id);

--
-- Name: sessions sessions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sessions
    ADD CONSTRAINT sessions_pkey PRIMARY KEY (id);

--
-- Name: system_config system_config_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.system_config
    ADD CONSTRAINT system_config_pkey PRIMARY KEY (id);

--
-- Name: channels uq_channels_name; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channels
    ADD CONSTRAINT uq_channels_name UNIQUE (name);

--
-- Name: listings uq_listings_mender_release_name; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.listings
    ADD CONSTRAINT uq_listings_mender_release_name UNIQUE (mender_release_name);

--
-- Name: mender_deployments uq_mender_deployments_chunk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.mender_deployments
    ADD CONSTRAINT uq_mender_deployments_chunk UNIQUE (deployment_id, chunk_index);

--
-- Name: organizations uq_organizations_name; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.organizations
    ADD CONSTRAINT uq_organizations_name UNIQUE (name);

--
-- Name: users uq_users_email; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.users
    ADD CONSTRAINT uq_users_email UNIQUE (email);

--
-- Name: users users_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.users
    ADD CONSTRAINT users_pkey PRIMARY KEY (id);

--
-- Name: gix_audit_metadata; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX gix_audit_metadata ON public.audit_events USING gin (metadata);

--
-- Name: gix_devices_inventory_attrs; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX gix_devices_inventory_attrs ON public.devices USING gin (inventory_attrs);

--
-- Name: gix_devices_search_text_trgm; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX gix_devices_search_text_trgm ON public.devices USING gin (search_text public.gin_trgm_ops);

--
-- Name: gix_devices_tags; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX gix_devices_tags ON public.devices USING gin (tags);

--
-- Name: gix_listings_device_types; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX gix_listings_device_types ON public.listings USING gin (device_types);

--
-- Name: gix_mender_releases_device_types; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX gix_mender_releases_device_types ON public.mender_releases USING gin (device_types);

--
-- Name: ix_audit_action_occurred; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_audit_action_occurred ON public.audit_events USING btree (action, occurred_at DESC);

--
-- Name: ix_audit_actor_occurred; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_audit_actor_occurred ON public.audit_events USING btree (actor_id, occurred_at DESC) WHERE (actor_id IS NOT NULL);

--
-- Name: ix_audit_occurred_at_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_audit_occurred_at_id ON public.audit_events USING btree (occurred_at DESC, id DESC);

--
-- Name: ix_audit_subject; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_audit_subject ON public.audit_events USING btree (subject_type, subject_id);

--
-- Name: ix_channel_listings_listing; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_channel_listings_listing ON public.channel_listings USING btree (listing_id);

--
-- Name: ix_channel_subscribers_user; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_channel_subscribers_user ON public.channel_subscribers USING btree (user_id);

--
-- Name: ix_channels_created_at_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_channels_created_at_id ON public.channels USING btree (created_at DESC, id DESC);

--
-- Name: ix_channels_visible; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_channels_visible ON public.channels USING btree (visible);

--
-- Name: ix_deployments_created_at_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_deployments_created_at_id ON public.deployments USING btree (created_at DESC, id DESC);

--
-- Name: ix_deployments_initiated_by_created; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_deployments_initiated_by_created ON public.deployments USING btree (initiated_by_user_id, created_at DESC);

--
-- Name: ix_deployments_release; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_deployments_release ON public.deployments USING btree (release_id);

--
-- Name: ix_deployments_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_deployments_status ON public.deployments USING btree (status);

--
-- Name: ix_device_claims_claimant; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_device_claims_claimant ON public.device_claims USING btree (claimant_id, created_at DESC);

--
-- Name: ix_device_claims_pending_device; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_device_claims_pending_device ON public.device_claims USING btree (device_id) WHERE ((status)::text = 'pending'::text);

--
-- Name: ix_device_claims_pending_org; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_device_claims_pending_org ON public.device_claims USING btree (organization_id) WHERE ((status)::text = 'pending'::text);

--
-- Name: ix_devices_created_at_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_devices_created_at_id ON public.devices USING btree (created_at DESC, id DESC);

--
-- Name: ix_devices_device_type; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_devices_device_type ON public.devices USING btree (device_type);

--
-- Name: ix_devices_last_seen_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_devices_last_seen_at ON public.devices USING btree (last_seen_at DESC NULLS LAST);

--
-- Name: ix_devices_organization; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_devices_organization ON public.devices USING btree (organization_id);

--
-- Name: ix_devices_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_devices_status ON public.devices USING btree (status);

--
-- Name: ix_listings_created_at_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_listings_created_at_id ON public.listings USING btree (created_at DESC, id DESC);

--
-- Name: ix_mender_deployments_creation_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_mender_deployments_creation_status ON public.mender_deployments USING btree (creation_status, created_at) WHERE ((creation_status)::text = 'pending_create'::text);

--
-- Name: ix_mender_deployments_deployment_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_mender_deployments_deployment_id ON public.mender_deployments USING btree (deployment_id);

--
-- Name: ix_mender_deployments_next_poll; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_mender_deployments_next_poll ON public.mender_deployments USING btree (next_poll_at) WHERE (((creation_status)::text = 'created'::text) AND ((status)::text <> ALL ((ARRAY['finished'::character varying, 'aborted'::character varying])::text[])));

--
-- Name: ix_mender_releases_modified; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_mender_releases_modified ON public.mender_releases USING btree (modified_at DESC NULLS LAST, name DESC);

--
-- Name: ix_org_members_org_role; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_org_members_org_role ON public.organization_members USING btree (organization_id, role);

--
-- Name: ix_org_members_user; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_org_members_user ON public.organization_members USING btree (user_id);

--
-- Name: ix_organizations_created_at_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_organizations_created_at_id ON public.organizations USING btree (created_at DESC, id DESC);

--
-- Name: ix_ownerships_device_id_history; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_ownerships_device_id_history ON public.ownerships USING btree (device_id, assigned_at DESC);

--
-- Name: ix_ownerships_owner_id_active; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_ownerships_owner_id_active ON public.ownerships USING btree (owner_id) WHERE (unassigned_at IS NULL);

--
-- Name: ix_sessions_expires_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_sessions_expires_at ON public.sessions USING btree (expires_at);

--
-- Name: ix_sessions_impersonated_user_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_sessions_impersonated_user_id ON public.sessions USING btree (impersonated_user_id) WHERE (impersonated_user_id IS NOT NULL);

--
-- Name: ix_sessions_user_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_sessions_user_id ON public.sessions USING btree (user_id);

--
-- Name: ix_users_created_at_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_users_created_at_id ON public.users USING btree (created_at DESC, id DESC);

--
-- Name: ix_users_role_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ix_users_role_status ON public.users USING btree (role, status);

--
-- Name: uq_device_claims_pending; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX uq_device_claims_pending ON public.device_claims USING btree (claimant_id, device_id) WHERE ((status)::text = 'pending'::text);

--
-- Name: uq_ownerships_active_per_device; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX uq_ownerships_active_per_device ON public.ownerships USING btree (device_id) WHERE (unassigned_at IS NULL);

--
-- Name: device_claims device_claims_claimant_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.device_claims
    ADD CONSTRAINT device_claims_claimant_id_fkey FOREIGN KEY (claimant_id) REFERENCES public.users(id) ON DELETE CASCADE;

--
-- Name: device_claims device_claims_device_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.device_claims
    ADD CONSTRAINT device_claims_device_id_fkey FOREIGN KEY (device_id) REFERENCES public.devices(id) ON DELETE CASCADE;

--
-- Name: device_claims device_claims_organization_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.device_claims
    ADD CONSTRAINT device_claims_organization_id_fkey FOREIGN KEY (organization_id) REFERENCES public.organizations(id) ON DELETE CASCADE;

--
-- Name: device_claims device_claims_resolved_by_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.device_claims
    ADD CONSTRAINT device_claims_resolved_by_fkey FOREIGN KEY (resolved_by) REFERENCES public.users(id) ON DELETE SET NULL;

--
-- Name: devices devices_organization_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.devices
    ADD CONSTRAINT devices_organization_id_fkey FOREIGN KEY (organization_id) REFERENCES public.organizations(id) ON DELETE RESTRICT;

--
-- Name: channel_listings fk_channel_listings_added_by; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_listings
    ADD CONSTRAINT fk_channel_listings_added_by FOREIGN KEY (added_by) REFERENCES public.users(id) ON DELETE SET NULL;

--
-- Name: channel_listings fk_channel_listings_channel; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_listings
    ADD CONSTRAINT fk_channel_listings_channel FOREIGN KEY (channel_id) REFERENCES public.channels(id) ON DELETE CASCADE;

--
-- Name: channel_listings fk_channel_listings_listing; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_listings
    ADD CONSTRAINT fk_channel_listings_listing FOREIGN KEY (listing_id) REFERENCES public.listings(id) ON DELETE CASCADE;

--
-- Name: channel_subscribers fk_channel_subscribers_channel; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_subscribers
    ADD CONSTRAINT fk_channel_subscribers_channel FOREIGN KEY (channel_id) REFERENCES public.channels(id) ON DELETE CASCADE;

--
-- Name: channel_subscribers fk_channel_subscribers_subscribed_by; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_subscribers
    ADD CONSTRAINT fk_channel_subscribers_subscribed_by FOREIGN KEY (subscribed_by) REFERENCES public.users(id) ON DELETE SET NULL;

--
-- Name: channel_subscribers fk_channel_subscribers_user; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.channel_subscribers
    ADD CONSTRAINT fk_channel_subscribers_user FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;

--
-- Name: deployments fk_deployments_aborted_by; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deployments
    ADD CONSTRAINT fk_deployments_aborted_by FOREIGN KEY (aborted_by) REFERENCES public.users(id) ON DELETE RESTRICT;

--
-- Name: deployments fk_deployments_initiated_by; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deployments
    ADD CONSTRAINT fk_deployments_initiated_by FOREIGN KEY (initiated_by_user_id) REFERENCES public.users(id) ON DELETE RESTRICT;

--
-- Name: deployments fk_deployments_release; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deployments
    ADD CONSTRAINT fk_deployments_release FOREIGN KEY (release_id) REFERENCES public.listings(id) ON DELETE RESTRICT;

--
-- Name: mender_deployments fk_mender_deployments_deployment_id; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.mender_deployments
    ADD CONSTRAINT fk_mender_deployments_deployment_id FOREIGN KEY (deployment_id) REFERENCES public.deployments(id) ON DELETE CASCADE;

--
-- Name: organization_members fk_org_members_organization; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.organization_members
    ADD CONSTRAINT fk_org_members_organization FOREIGN KEY (organization_id) REFERENCES public.organizations(id) ON DELETE CASCADE;

--
-- Name: organization_members fk_org_members_user; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.organization_members
    ADD CONSTRAINT fk_org_members_user FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;

--
-- Name: ownerships fk_ownerships_assigned_by; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ownerships
    ADD CONSTRAINT fk_ownerships_assigned_by FOREIGN KEY (assigned_by) REFERENCES public.users(id) ON DELETE RESTRICT;

--
-- Name: ownerships fk_ownerships_device_id; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ownerships
    ADD CONSTRAINT fk_ownerships_device_id FOREIGN KEY (device_id) REFERENCES public.devices(id) ON DELETE CASCADE;

--
-- Name: ownerships fk_ownerships_owner_id; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ownerships
    ADD CONSTRAINT fk_ownerships_owner_id FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE RESTRICT;

--
-- Name: ownerships fk_ownerships_unassigned_by; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ownerships
    ADD CONSTRAINT fk_ownerships_unassigned_by FOREIGN KEY (unassigned_by) REFERENCES public.users(id) ON DELETE RESTRICT;

--
-- Name: sessions fk_sessions_impersonated_user_id; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sessions
    ADD CONSTRAINT fk_sessions_impersonated_user_id FOREIGN KEY (impersonated_user_id) REFERENCES public.users(id) ON DELETE CASCADE;

--
-- Name: sessions fk_sessions_user_id; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sessions
    ADD CONSTRAINT fk_sessions_user_id FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;

--
-- Name: system_config fk_system_config_updated_by; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.system_config
    ADD CONSTRAINT fk_system_config_updated_by FOREIGN KEY (updated_by) REFERENCES public.users(id) ON DELETE SET NULL;

--
-- Bootstrap data
--

-- system_config singleton. UPDATE-only after this seed; the API
-- code asserts exactly one row exists at id = 1.
INSERT INTO system_config (id) VALUES (1) ON CONFLICT DO NOTHING;

-- Default Organization. Hard-coded UUID so admin tooling and the
-- devices.organization_id default can refer to it without an
-- extra lookup. Auto-created users land here unless an admin
-- assigns them elsewhere. Renaming or deleting this org is
-- supported once another org exists.
INSERT INTO organizations (id, name, description)
VALUES (
    '00000000-0000-0000-0000-000000000001',
    'Default Organization',
    'Default org for users and devices when no other org has been chosen.'
)
ON CONFLICT (id) DO NOTHING;
