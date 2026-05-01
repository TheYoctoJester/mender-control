//go:build test || integration

package main

import (
	"testing"
)

// TestRunRejectsMissingDatabaseURL ensures the smoke path through run()
// fails with a clear error when MENDER_CONTROL_DATABASE_URL is not set.
// The point is just to exercise the entrypoint enough to catch import or
// compile errors that would otherwise only surface during deployment.
func TestRunRejectsMissingDatabaseURL(t *testing.T) {
	t.Setenv("MENDER_CONTROL_ENV", "test")
	t.Setenv("MENDER_CONTROL_DATABASE_URL", "")

	if err := run(""); err == nil {
		t.Fatal("expected run() to fail without a database URL")
	}
}
