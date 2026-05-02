//go:build test || integration

package api

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

func TestHandleListMyAudit_FiltersToActorOrOwnedDevice(t *testing.T) {
	httpSrv, repo, auditFake, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleEndUser)
	bob := seedUser(t, repo, "bob@example.com", "pw-pwwwwwwww", user.RoleEndUser)

	// Alice owns one device. The lookup the Fake uses is wired
	// through SetOwnedDevicesLookup; the production path joins
	// the ownerships table.
	aliceDevice := uuid.New()
	auditFake.SetOwnedDevicesLookup(func(userID uuid.UUID) []string {
		if userID == alice.ID {
			return []string{aliceDevice.String()}
		}
		return nil
	})

	now := time.Now().UTC()
	for _, e := range []audit.Event{
		// Alice as actor — should appear.
		{ID: uuid.New(), OccurredAt: now.Add(-time.Hour), ActorID: &alice.ID, Action: "deployment.create", Subject: audit.Subject{Type: audit.SubjectDeployment, ID: uuid.NewString()}, Severity: audit.SeverityInfo},
		// Bob as actor on Alice's device — should appear (owned subject).
		{ID: uuid.New(), OccurredAt: now.Add(-2 * time.Hour), ActorID: &bob.ID, Action: "ownership.assign", Subject: audit.Subject{Type: audit.SubjectDevice, ID: aliceDevice.String()}, Severity: audit.SeverityInfo},
		// Bob's own activity, unrelated device — should NOT appear.
		{ID: uuid.New(), OccurredAt: now.Add(-3 * time.Hour), ActorID: &bob.ID, Action: "deployment.create", Subject: audit.Subject{Type: audit.SubjectDevice, ID: uuid.NewString()}, Severity: audit.SeverityInfo},
	} {
		if err := auditFake.Append(t.Context(), e); err != nil {
			t.Fatalf("seed audit: %v", err)
		}
	}
	_ = srv

	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")
	r := authedRequest(t, http.MethodGet, httpSrv.URL+"/api/v1/me/audit", sess, csrf, nil)
	resp, err := httpSrv.Client().Do(r)
	if err != nil {
		t.Fatalf("GET /me/audit: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var got dto.ListAuditResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	// Expecting 3: the two seed rows alice should see (her own
	// deployment.create + bob's ownership.assign on alice's device)
	// plus the user.login that the login helper emitted as a side
	// effect (alice is the actor, so it shows up legitimately).
	if len(got.Items) != 3 {
		t.Fatalf("expected 3 events, got %d", len(got.Items))
	}
	for _, e := range got.Items {
		isActor := e.Actor != nil && e.Actor.ID == alice.ID
		isOwnedDevice := e.Subject.Type == "device" && e.Subject.ID == aliceDevice.String()
		if !isActor && !isOwnedDevice {
			t.Errorf("event %s shouldn't be visible to alice: %+v", e.ID, e)
		}
	}
	// The bob-on-unrelated-device seed must NOT have leaked.
	for _, e := range got.Items {
		if e.Actor != nil && e.Actor.ID == bob.ID && e.Subject.Type == "device" && e.Subject.ID != aliceDevice.String() {
			t.Errorf("bob's unrelated-device event leaked: %+v", e)
		}
	}
}
