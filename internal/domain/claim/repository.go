package claim

import (
	"context"

	"github.com/google/uuid"
)

// Repository persists Claim rows. The accept transition (pending
// → accepted, plus the side-effect of writing an ownership row
// and auto-rejecting siblings) is *not* implemented here — it
// lives in the API layer (Server.acceptClaim) because it crosses
// the claim and ownership repositories. This keeps the claim
// repo focused on its own table.
//
// The Postgres implementation uses a single connection (or a tx)
// per call; cross-repo transactions are stitched together at the
// service layer via repo factories that take a pgx.Tx.
type Repository interface {
	Create(ctx context.Context, c Claim) (Claim, error)
	Get(ctx context.Context, id uuid.UUID) (Claim, error)

	// Cancel transitions a pending claim to "cancelled" if and
	// only if the supplied claimantID matches the row's
	// claimant_id. Any other caller gets ErrNotFound (we don't
	// disclose existence to non-claimants).
	Cancel(ctx context.Context, id, claimantID uuid.UUID) (Claim, error)

	// Resolve flips a pending claim to a terminal state. Used by
	// the API layer for accept/reject/auto-reject paths. Returns
	// ErrNotPending if the row was already resolved.
	Resolve(ctx context.Context, id uuid.UUID, status Status, by *uuid.UUID, note string) (Claim, error)

	// ListPendingForDevice returns the queue of pending claimants
	// for a single device, joined with claimant + device fields
	// for the admin UI.
	ListPendingForDevice(ctx context.Context, deviceID uuid.UUID) ([]Detail, error)

	// ListPendingForOrgs is the inbox query: every pending claim
	// in any of the supplied orgs, claimant-joined.
	ListPendingForOrgs(ctx context.Context, orgIDs []uuid.UUID) ([]Detail, error)

	// CountPendingForOrgs is the badge counter; same predicate as
	// ListPendingForOrgs but cheaper.
	CountPendingForOrgs(ctx context.Context, orgIDs []uuid.UUID) (int, error)

	// ListForUser returns the claimant-side feed. includeResolved
	// false → just pending; true → full history.
	ListForUser(ctx context.Context, userID uuid.UUID, includeResolved bool) ([]Detail, error)

	// PendingForUserAndDevice returns the caller's pending claim
	// on a specific device, or ErrNotFound if none. Used by the
	// claim-create handler to short-circuit duplicates and by the
	// SPA to render the "your claim is pending" banner.
	PendingForUserAndDevice(ctx context.Context, userID, deviceID uuid.UUID) (Claim, error)

	// AutoRejectAllForDevice flips every pending claim for the
	// device to status="auto_rejected", stamping the supplied
	// reason in resolution_note. The actor (typically the admin
	// whose action triggered the cascade) is recorded in
	// resolved_by. Returns the slice of resolved rows so callers
	// can emit per-row audit events.
	AutoRejectAllForDevice(ctx context.Context, deviceID uuid.UUID, by *uuid.UUID, reason AutoRejectReason) ([]Claim, error)

	// AutoRejectForUserInOrg is the cascade variant for "member
	// removed from org X": flip every pending claim where
	// claimant=user AND organization=org. Same return shape.
	AutoRejectForUserInOrg(ctx context.Context, userID, orgID uuid.UUID, by *uuid.UUID, reason AutoRejectReason) ([]Claim, error)

	// AutoRejectAllForUser is the cascade variant for "claimant
	// disabled": every pending claim by the user is flipped, across
	// every org. The handler runs this when an admin disables a
	// user, so that the inbox stops surfacing claims an admin can
	// no longer meaningfully accept.
	AutoRejectAllForUser(ctx context.Context, userID uuid.UUID, by *uuid.UUID, reason AutoRejectReason) ([]Claim, error)
}
