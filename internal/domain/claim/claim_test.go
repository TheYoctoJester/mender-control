//go:build test || integration

package claim

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

// TestFake_PendingUniqueness pins the "at most one pending claim
// per (claimant, device)" invariant the Postgres partial-unique
// index also enforces.
func TestFake_PendingUniqueness(t *testing.T) {
	ctx := context.Background()
	f := NewFake()
	alice := uuid.New()
	dev := uuid.New()
	org := uuid.New()

	if _, err := f.Create(ctx, Claim{ClaimantID: alice, DeviceID: dev, OrganizationID: org}); err != nil {
		t.Fatalf("first claim: %v", err)
	}
	_, err := f.Create(ctx, Claim{ClaimantID: alice, DeviceID: dev, OrganizationID: org})
	if !errors.Is(err, ErrAlreadyPending) {
		t.Errorf("dup pending: got %v, want ErrAlreadyPending", err)
	}
}

// TestFake_ReclaimAfterResolution: once a claim is resolved, the
// claimant can create a new pending claim on the same device. The
// partial unique index only covers status='pending'.
func TestFake_ReclaimAfterResolution(t *testing.T) {
	ctx := context.Background()
	f := NewFake()
	alice := uuid.New()
	dev := uuid.New()

	first, err := f.Create(ctx, Claim{ClaimantID: alice, DeviceID: dev})
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	if _, err := f.Cancel(ctx, first.ID, alice); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if _, err := f.Create(ctx, Claim{ClaimantID: alice, DeviceID: dev}); err != nil {
		t.Errorf("re-claim after cancel: %v", err)
	}
}

// TestFake_CancelByNonClaimant: only the claimant can cancel; any
// other caller gets ErrNotFound (we don't disclose existence).
func TestFake_CancelByNonClaimant(t *testing.T) {
	ctx := context.Background()
	f := NewFake()
	alice := uuid.New()
	bob := uuid.New()
	dev := uuid.New()

	c, _ := f.Create(ctx, Claim{ClaimantID: alice, DeviceID: dev})
	if _, err := f.Cancel(ctx, c.ID, bob); !errors.Is(err, ErrNotFound) {
		t.Errorf("non-claimant cancel: got %v, want ErrNotFound", err)
	}
	// Alice cancels successfully.
	if _, err := f.Cancel(ctx, c.ID, alice); err != nil {
		t.Errorf("claimant cancel: %v", err)
	}
}

// TestFake_AutoRejectAllForDevice flips every pending row for the
// device in one call, returning the touched rows for downstream
// audit emission.
func TestFake_AutoRejectAllForDevice(t *testing.T) {
	ctx := context.Background()
	f := NewFake()
	dev := uuid.New()
	other := uuid.New()
	admin := uuid.New()

	a, _ := f.Create(ctx, Claim{ClaimantID: uuid.New(), DeviceID: dev})
	b, _ := f.Create(ctx, Claim{ClaimantID: uuid.New(), DeviceID: dev})
	c, _ := f.Create(ctx, Claim{ClaimantID: uuid.New(), DeviceID: other})

	rejected, err := f.AutoRejectAllForDevice(ctx, dev, &admin, ReasonDeviceMoved)
	if err != nil {
		t.Fatalf("auto-reject: %v", err)
	}
	if len(rejected) != 2 {
		t.Fatalf("rejected count = %d, want 2", len(rejected))
	}
	for _, r := range rejected {
		if r.Status != StatusAutoRejected {
			t.Errorf("status = %q", r.Status)
		}
		if r.ResolutionNote != string(ReasonDeviceMoved) {
			t.Errorf("note = %q", r.ResolutionNote)
		}
	}

	// The unrelated device's claim must stay pending.
	if got, _ := f.Get(ctx, c.ID); got.Status != StatusPending {
		t.Errorf("unrelated claim got %q, want pending", got.Status)
	}
	// And the dev claims must show as resolved.
	if got, _ := f.Get(ctx, a.ID); got.Status != StatusAutoRejected {
		t.Errorf("a status = %q", got.Status)
	}
	if got, _ := f.Get(ctx, b.ID); got.Status != StatusAutoRejected {
		t.Errorf("b status = %q", got.Status)
	}
}

// TestFake_ResolveOnlyFromPending: a terminal-state claim can't
// be re-resolved.
func TestFake_ResolveOnlyFromPending(t *testing.T) {
	ctx := context.Background()
	f := NewFake()
	c, _ := f.Create(ctx, Claim{ClaimantID: uuid.New(), DeviceID: uuid.New()})
	admin := uuid.New()
	if _, err := f.Resolve(ctx, c.ID, StatusAccepted, &admin, ""); err != nil {
		t.Fatalf("first resolve: %v", err)
	}
	if _, err := f.Resolve(ctx, c.ID, StatusRejected, &admin, ""); !errors.Is(err, ErrNotPending) {
		t.Errorf("re-resolve: got %v, want ErrNotPending", err)
	}
}

// TestFake_CountPending mirrors the inbox badge query.
func TestFake_CountPending(t *testing.T) {
	ctx := context.Background()
	f := NewFake()
	orgA := uuid.New()
	orgB := uuid.New()

	_, _ = f.Create(ctx, Claim{ClaimantID: uuid.New(), DeviceID: uuid.New(), OrganizationID: orgA})
	_, _ = f.Create(ctx, Claim{ClaimantID: uuid.New(), DeviceID: uuid.New(), OrganizationID: orgA})
	_, _ = f.Create(ctx, Claim{ClaimantID: uuid.New(), DeviceID: uuid.New(), OrganizationID: orgB})

	n, _ := f.CountPendingForOrgs(ctx, []uuid.UUID{orgA})
	if n != 2 {
		t.Errorf("orgA count = %d, want 2", n)
	}
	n, _ = f.CountPendingForOrgs(ctx, []uuid.UUID{orgA, orgB})
	if n != 3 {
		t.Errorf("both orgs count = %d, want 3", n)
	}
	n, _ = f.CountPendingForOrgs(ctx, nil)
	if n != 0 {
		t.Errorf("empty orgs count = %d, want 0", n)
	}
}
