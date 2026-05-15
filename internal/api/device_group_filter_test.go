//go:build test || integration

package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/device"
	"github.com/TheYoctoJester/mender-control/internal/domain/group"
	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

// TestListDevices_GroupIDFilter_Admin pins the admin-side
// /devices?group_id=… filter: only devices that are members of
// the named group come back.
func TestListDevices_GroupIDFilter_Admin(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")
	org, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Acme"})

	g, _ := groupFakeFromServer(t, srv).CreateGroup(t.Context(), group.Group{
		OrganizationID: org.ID, Name: "QA",
	})
	inGroup := seedDeviceInOrg(t, srv, org.ID, "rpi4")
	outOfGroup := seedDeviceInOrg(t, srv, org.ID, "rpi4")
	if _, err := groupFakeFromServer(t, srv).AddMember(t.Context(), g.ID, inGroup.ID, &admin.ID); err != nil {
		t.Fatalf("add in: %v", err)
	}

	req := authedRequest(t, http.MethodGet,
		httpSrv.URL+"/api/v1/devices?group_id="+g.ID.String(), sess, csrf, nil)
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var got dto.ListDevicesResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got.Items) != 1 || got.Items[0].ID != inGroup.ID {
		t.Errorf("filtered list = %+v, want only %v", deviceIDs(got.Items), inGroup.ID)
	}
	for _, item := range got.Items {
		if item.ID == outOfGroup.ID {
			t.Errorf("leaked non-member device %v", item.ID)
		}
	}
}

// TestListMyDevices_GroupIDFilter pins the end-user
// /me/devices?group_id=… combination: result is the intersection
// of "devices I actively own" and "devices in this group".
func TestListMyDevices_GroupIDFilter(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")
	org, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Acme"})
	if err := orgFakeFromServer(t, srv).AddMember(t.Context(), alice.ID, org.ID, organization.RoleMember); err != nil {
		t.Fatalf("seed: %v", err)
	}

	g, _ := groupFakeFromServer(t, srv).CreateGroup(t.Context(), group.Group{
		OrganizationID: org.ID, Name: "QA",
	})
	mine := seedDeviceInOrg(t, srv, org.ID, "rpi4")
	notMine := seedDeviceInOrg(t, srv, org.ID, "rpi4")
	if _, err := groupFakeFromServer(t, srv).AddMember(t.Context(), g.ID, mine.ID, &alice.ID); err != nil {
		t.Fatalf("add mine: %v", err)
	}
	if _, err := groupFakeFromServer(t, srv).AddMember(t.Context(), g.ID, notMine.ID, &alice.ID); err != nil {
		t.Fatalf("add other: %v", err)
	}
	// Active ownership only on `mine`.
	if _, err := srv.ownerships.Assign(t.Context(), mine.ID, alice.ID, alice.ID, ""); err != nil {
		t.Fatalf("assign: %v", err)
	}
	// Mirror the production LEFT JOIN: the device fake learns the
	// active owner via its inline owner map.
	srv.devices.(*device.Fake).SetActiveOwner(mine.ID, alice.ID)

	req := authedRequest(t, http.MethodGet,
		httpSrv.URL+"/api/v1/me/devices?group_id="+g.ID.String(), sess, csrf, nil)
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var got dto.ListDevicesResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got.Items) != 1 || got.Items[0].ID != mine.ID {
		t.Errorf("filtered /me/devices = %+v, want only %v", deviceIDs(got.Items), mine.ID)
	}
}

// TestListDevices_GroupIDFilter_RejectsBadUUID checks that a
// non-UUID query value returns 400 rather than silently being
// ignored — the filter is a security-relevant scope, so a typo
// must not collapse to "no filter".
func TestListDevices_GroupIDFilter_RejectsBadUUID(t *testing.T) {
	httpSrv, repo, _, _, _, _, _ := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	req := authedRequest(t, http.MethodGet,
		httpSrv.URL+"/api/v1/devices?group_id=not-a-uuid", sess, csrf, nil)
	resp, _ := httpSrv.Client().Do(req)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", resp.StatusCode)
	}
}

func deviceIDs(items []dto.DeviceItem) []uuid.UUID {
	out := make([]uuid.UUID, len(items))
	for i, it := range items {
		out[i] = it.ID
	}
	return out
}
