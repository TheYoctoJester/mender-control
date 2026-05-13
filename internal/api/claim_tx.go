package api

import (
	"context"

	"github.com/TheYoctoJester/mender-control/internal/domain/claim"
	"github.com/TheYoctoJester/mender-control/internal/domain/device"
	"github.com/TheYoctoJester/mender-control/internal/domain/ownership"
)

// ClaimAcceptTxRunner runs the cross-repo accept-claim work as a
// single transaction. The Postgres implementation begins a tx on
// the connection pool and hands tx-bound repo clones to fn; the
// in-memory test implementation runs fn directly against the
// shared Fakes (single-process, mutex-scoped per repo, which is
// good enough for tests).
//
// The device repo arg supports the auto-place path: when the
// accepted claim targets an uncategorized device, the handler
// calls devices.SetOrganization inside the same fn so the three
// state changes (claim resolved, ownership row, device placed)
// commit together.
//
// Lives in internal/api so the Server can wire it without
// importing internal/store/postgres at startup-time. Concrete
// implementations live in internal/store/postgres/claim_tx.go and
// internal/api/test_tx.go (the Fake direct-runner).
type ClaimAcceptTxRunner interface {
	InAcceptTx(
		ctx context.Context,
		fn func(claims claim.Repository, ownerships ownership.Repository, devices device.Repository) error,
	) error
}

// directClaimAcceptTxRunner is the no-tx implementation used by
// the in-memory testServer. It runs fn directly against the
// shared Fake repositories. Because the Fakes are mutex-guarded,
// the worst case is a partially-applied state on early-error,
// which the same handler-level guards prevent.
type directClaimAcceptTxRunner struct {
	claims     claim.Repository
	ownerships ownership.Repository
	devices    device.Repository
}

func (r *directClaimAcceptTxRunner) InAcceptTx(
	ctx context.Context,
	fn func(claims claim.Repository, ownerships ownership.Repository, devices device.Repository) error,
) error {
	return fn(r.claims, r.ownerships, r.devices)
}

// NewDirectClaimAcceptTxRunner returns the test-side runner. The
// production runner lives in internal/store/postgres.
func NewDirectClaimAcceptTxRunner(claims claim.Repository, ownerships ownership.Repository, devices device.Repository) ClaimAcceptTxRunner {
	return &directClaimAcceptTxRunner{claims: claims, ownerships: ownerships, devices: devices}
}
