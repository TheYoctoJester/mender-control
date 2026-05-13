package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TheYoctoJester/mender-control/internal/domain/claim"
	"github.com/TheYoctoJester/mender-control/internal/domain/device"
	"github.com/TheYoctoJester/mender-control/internal/domain/ownership"
)

// ClaimAcceptTxRunner is the Postgres implementation of the
// api.ClaimAcceptTxRunner interface. It begins a single
// pgx transaction on the supplied pool, hands tx-bound clones of
// the claim, ownership, and device repositories to fn, and
// commits iff fn returns nil. The fn body therefore sees a
// consistent view of all three tables and writes atomically —
// load-bearing for the auto-place path where claim resolve +
// ownership write + device placement must commit together.
type ClaimAcceptTxRunner struct {
	pool *pgxpool.Pool
}

// NewClaimAcceptTxRunner constructs the Postgres tx runner. Wired
// into Server in cmd/api/main.go.
func NewClaimAcceptTxRunner(pool *pgxpool.Pool) *ClaimAcceptTxRunner {
	return &ClaimAcceptTxRunner{pool: pool}
}

func (r *ClaimAcceptTxRunner) InAcceptTx(
	ctx context.Context,
	fn func(claims claim.Repository, ownerships ownership.Repository, devices device.Repository) error,
) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin claim-accept tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := fn(
		NewClaimRepositoryOn(tx),
		NewOwnershipRepositoryOn(tx),
		NewDeviceRepositoryOn(tx),
	); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
