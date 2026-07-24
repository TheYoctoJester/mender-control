//go:build integration

package postgres

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
)

var (
	dbOnce sync.Once
	dbURL  string
	dbErr  error
)

// startContainer launches a single Postgres container per test package, runs
// migrations against it, and returns a pool. Subsequent calls within the
// package share the container.
func startContainer(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dbOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()

		c, err := tcpostgres.Run(ctx, "postgres:16-alpine",
			tcpostgres.WithDatabase("mender_control_test"),
			tcpostgres.WithUsername("test"),
			tcpostgres.WithPassword("test"),
			testcontainers.WithWaitStrategy(
				wait.ForLog("database system is ready to accept connections").
					WithOccurrence(2).
					WithStartupTimeout(45*time.Second),
			),
		)
		if err != nil {
			dbErr = err
			return
		}
		// Container lives for the rest of the test process; testcontainers'
		// reaper terminates it when the process exits.

		conn, err := c.ConnectionString(ctx, "sslmode=disable")
		if err != nil {
			dbErr = err
			return
		}
		dbURL = conn

		if err := MigrateUp(dbURL); err != nil {
			dbErr = err
			return
		}
	})
	if dbErr != nil {
		t.Fatalf("starting test container: %v", dbErr)
	}

	pool, err := pgxpool.New(t.Context(), dbURL)
	if err != nil {
		t.Fatalf("opening pool: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// truncateAll wipes every domain-data table and re-seeds the system_config
// singleton (which gets wiped by TRUNCATE CASCADE because of the FK from
// system_config.updated_by to users.id). Called at the start of each test
// that wants a clean slate. Does NOT drop schema_migrations.
func truncateAll(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	if _, err := pool.Exec(t.Context(),
		`TRUNCATE TABLE audit_events, device_claims, mender_deployments, deployments, mender_releases, channel_subscribers, channel_listings, channels, sessions, ownerships, listings, device_group_members, device_groups, devices, role_assignments, role_capabilities, roles, org_closure, org_edges, organization_members, organizations, users RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	// Recreate the bootstrap Default Organization the slice-11
	// migration installed; the FK on devices.organization_id needs
	// it back after a TRUNCATE CASCADE wipe.
	if _, err := pool.Exec(t.Context(),
		`INSERT INTO organizations (id, name, description) VALUES (
		    '00000000-0000-0000-0000-000000000001',
		    'Default Organization',
		    ''
		) ON CONFLICT DO NOTHING`); err != nil {
		t.Fatalf("re-seed default organization: %v", err)
	}
	if _, err := pool.Exec(t.Context(),
		`INSERT INTO system_config (id) VALUES (1) ON CONFLICT DO NOTHING`); err != nil {
		t.Fatalf("re-seed system_config: %v", err)
	}
	// Restore the org_dag_rbac bootstrap wiped by TRUNCATE CASCADE: the
	// Default Org's reflexive closure row and the four platform default
	// roles with their capabilities. The capabilities catalog itself
	// has no FK into the truncated tables, so it survives and is
	// reused here by key. Kept in sync with the org_dag_rbac migration.
	seedRBACDefaults(t, pool)
}

// seedRBACDefaults re-installs the platform default roles, their
// capabilities, and the Default Org's reflexive closure row. Mirrors
// the bootstrap section of the org_dag_rbac migration; the capability
// catalog rows survive TRUNCATE and are linked here by key.
func seedRBACDefaults(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx := t.Context()
	stmts := []string{
		`INSERT INTO org_closure (ancestor_id, descendant_id)
		 VALUES ('00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000001')
		 ON CONFLICT DO NOTHING`,
		`INSERT INTO roles (id, org_id, key, name, description, is_default, is_admin_grant) VALUES
		   ('00000000-0000-0000-0000-000000000010', NULL, 'owner',    'Owner',    '', TRUE, TRUE),
		   ('00000000-0000-0000-0000-000000000011', NULL, 'admin',    'Admin',    '', TRUE, TRUE),
		   ('00000000-0000-0000-0000-000000000012', NULL, 'operator', 'Operator', '', TRUE, FALSE),
		   ('00000000-0000-0000-0000-000000000013', NULL, 'viewer',   'Viewer',   '', TRUE, FALSE)
		 ON CONFLICT (id) DO NOTHING`,
		`INSERT INTO role_capabilities (role_id, capability_id)
		 SELECT '00000000-0000-0000-0000-000000000010', id FROM capabilities ON CONFLICT DO NOTHING`,
		`INSERT INTO role_capabilities (role_id, capability_id)
		 SELECT '00000000-0000-0000-0000-000000000011', id FROM capabilities
		 WHERE key NOT IN ('org:reparent','org:delete') ON CONFLICT DO NOTHING`,
		`INSERT INTO role_capabilities (role_id, capability_id)
		 SELECT '00000000-0000-0000-0000-000000000012', id FROM capabilities
		 WHERE key IN ('org:read','org:view-hierarchy','member:read','role:read',
		               'device:read','device:edit','device:deploy','device:reassign-org','device:manage-claim-key',
		               'group:read','group:create','group:edit','group:delete','group:assign-device',
		               'claim:review','deployment:read','deployment:abort') ON CONFLICT DO NOTHING`,
		`INSERT INTO role_capabilities (role_id, capability_id)
		 SELECT '00000000-0000-0000-0000-000000000013', id FROM capabilities
		 WHERE key IN ('org:read','org:view-hierarchy','member:read','role:read',
		               'device:read','group:read','deployment:read') ON CONFLICT DO NOTHING`,
	}
	for _, s := range stmts {
		if _, err := pool.Exec(ctx, s); err != nil {
			t.Fatalf("seed rbac defaults: %v", err)
		}
	}
}

// truncateAuditEvents wipes only the audit_events table. Used by the audit
// integration tests, which seed events in tighter loops than the user tests.
func truncateAuditEvents(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), `TRUNCATE TABLE audit_events`); err != nil {
		t.Fatalf("truncate audit_events: %v", err)
	}
}
