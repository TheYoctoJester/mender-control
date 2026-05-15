//go:build test || integration

package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/group"
	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

// TestMoveDevice_CascadesGroupMembershipsOutOfOldOrg pins the
// device-org-change cascade: moving a device from org A to org B
// must wipe every group membership tied to org A and emit one
// group.member.auto_remove event per row.
func TestMoveDevice_CascadesGroupMembershipsOutOfOldOrg(t *testing.T) {
	httpSrv, repo, auditFake, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	orgA, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "A"})
	orgB, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "B"})

	g1, _ := groupFakeFromServer(t, srv).CreateGroup(t.Context(), group.Group{OrganizationID: orgA.ID, Name: "G1"})
	g2, _ := groupFakeFromServer(t, srv).CreateGroup(t.Context(), group.Group{OrganizationID: orgA.ID, Name: "G2"})

	dev := seedDeviceInOrg(t, srv, orgA.ID, "rpi4")
	for _, gid := range []string{g1.ID.String(), g2.ID.String()} {
		_ = gid // both g1 and g2 must end up empty after the move
	}
	if _, err := groupFakeFromServer(t, srv).AddMember(t.Context(), g1.ID, dev.ID, &admin.ID); err != nil {
		t.Fatalf("add to g1: %v", err)
	}
	if _, err := groupFakeFromServer(t, srv).AddMember(t.Context(), g2.ID, dev.ID, &admin.ID); err != nil {
		t.Fatalf("add to g2: %v", err)
	}

	// PATCH /devices/{id}/organization → move to orgB.
	body, _ := json.Marshal(dto.MoveDeviceRequest{OrganizationID: &orgB.ID})
	req := authedRequest(t, http.MethodPatch,
		httpSrv.URL+"/api/v1/devices/"+dev.ID.String()+"/organization",
		sess, csrf, json.RawMessage(body))
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("PATCH: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}

	gs, err := groupFakeFromServer(t, srv).ListGroupsForDevice(t.Context(), dev.ID)
	if err != nil {
		t.Fatalf("list groups: %v", err)
	}
	if len(gs) != 0 {
		t.Errorf("after move, device still in %d groups, want 0", len(gs))
	}

	// One auto-remove event per affected group.
	count := 0
	for _, e := range auditFake.Snapshot() {
		if e.Action == audit.ActionGroupMemberAutoRemove {
			count++
		}
	}
	if count != 2 {
		t.Errorf("auto_remove events = %d, want 2", count)
	}
}

// TestMoveDevice_Uncategorize_WipesAllMemberships pins the
// nil-target branch: uncategorizing a device clears every group
// membership it had, regardless of org.
func TestMoveDevice_Uncategorize_WipesAllMemberships(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	orgA, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "A"})
	g, _ := groupFakeFromServer(t, srv).CreateGroup(t.Context(), group.Group{OrganizationID: orgA.ID, Name: "G"})
	dev := seedDeviceInOrg(t, srv, orgA.ID, "rpi4")
	if _, err := groupFakeFromServer(t, srv).AddMember(t.Context(), g.ID, dev.ID, &admin.ID); err != nil {
		t.Fatalf("add: %v", err)
	}

	// PATCH organization_id: null → uncategorize.
	body := []byte(`{"organization_id": null}`)
	req := authedRequest(t, http.MethodPatch,
		httpSrv.URL+"/api/v1/devices/"+dev.ID.String()+"/organization",
		sess, csrf, json.RawMessage(body))
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("PATCH: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}

	gs, _ := groupFakeFromServer(t, srv).ListGroupsForDevice(t.Context(), dev.ID)
	if len(gs) != 0 {
		t.Errorf("after uncategorize: %d groups remain, want 0", len(gs))
	}
}

// TestMoveDevice_SameOrgIsNoop pins that PATCHing to the same org
// the device already lives in doesn't fire any cascade events.
func TestMoveDevice_SameOrgIsNoop(t *testing.T) {
	httpSrv, repo, auditFake, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	org, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "A"})
	g, _ := groupFakeFromServer(t, srv).CreateGroup(t.Context(), group.Group{OrganizationID: org.ID, Name: "G"})
	dev := seedDeviceInOrg(t, srv, org.ID, "rpi4")
	if _, err := groupFakeFromServer(t, srv).AddMember(t.Context(), g.ID, dev.ID, &admin.ID); err != nil {
		t.Fatalf("add: %v", err)
	}

	body, _ := json.Marshal(dto.MoveDeviceRequest{OrganizationID: &org.ID})
	req := authedRequest(t, http.MethodPatch,
		httpSrv.URL+"/api/v1/devices/"+dev.ID.String()+"/organization",
		sess, csrf, json.RawMessage(body))
	resp, _ := httpSrv.Client().Do(req)
	_ = resp.Body.Close()

	gs, _ := groupFakeFromServer(t, srv).ListGroupsForDevice(t.Context(), dev.ID)
	if len(gs) != 1 {
		t.Errorf("after no-op move: %d groups remain, want 1", len(gs))
	}
	for _, e := range auditFake.Snapshot() {
		if e.Action == audit.ActionGroupMemberAutoRemove {
			t.Errorf("unexpected auto_remove on same-org move")
		}
	}
}
