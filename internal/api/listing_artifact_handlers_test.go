//go:build test || integration

package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/channel"
	"github.com/TheYoctoJester/mender-control/internal/domain/device"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
	"github.com/TheYoctoJester/mender-control/internal/mender"
)

// fakeArtifactClient is the canned MenderArtifactClient used in
// these tests. It maps release names → artifact lists, and an
// optional override on the second method lets a test exercise the
// "PAT not configured" path.
type fakeArtifactClient struct {
	artifacts        map[string][]mender.ReleaseArtifactSummary
	downloadOverride func(artifactID string) (mender.ArtifactDownload, error)
}

func (f *fakeArtifactClient) ListReleaseArtifacts(_ context.Context, releaseName string) ([]mender.ReleaseArtifactSummary, error) {
	return f.artifacts[releaseName], nil
}

func (f *fakeArtifactClient) GetArtifactDownload(_ context.Context, artifactID string) (mender.ArtifactDownload, error) {
	if f.downloadOverride != nil {
		return f.downloadOverride(artifactID)
	}
	return mender.ArtifactDownload{
		ArtifactID: artifactID,
		URL:        "https://signed.example/" + artifactID,
		ExpiresAt:  time.Now().Add(10 * time.Minute).UTC(),
	}, nil
}

// installArtifactClient injects fac into srv. The Server fields
// are unexported, so the test piggybacks on the same-package
// access this _test.go file has.
func installArtifactClient(srv *Server, fac MenderArtifactClient) {
	srv.menderArtifacts = fac
}

func seedListing(t *testing.T, srv *Server, name, releaseName string, deviceTypes []string) channel.Listing {
	t.Helper()
	l, err := srv.channels.CreateListing(t.Context(), channel.Listing{
		Name:              name,
		MenderReleaseName: releaseName,
		DeviceTypes:       deviceTypes,
	})
	if err != nil {
		t.Fatalf("seed listing: %v", err)
	}
	return l
}

func seedDeviceForOwner(t *testing.T, srv *Server, ownerID uuid.UUID, deviceType string) device.Device {
	t.Helper()
	d := device.Device{
		ID:                uuid.New(),
		Name:              "owned-" + deviceType,
		Status:            device.StatusAccepted,
		DeviceType:        deviceType,
		LastInventorySync: time.Now().UTC(),
		CreatedAt:         time.Now().UTC(),
		UpdatedAt:         time.Now().UTC(),
		InventoryAttrs:    map[string]any{},
		Tags:              map[string]string{},
	}
	if err := srv.devices.Upsert(t.Context(), d); err != nil {
		t.Fatalf("seed device: %v", err)
	}
	if _, err := srv.ownerships.Assign(t.Context(), d.ID, ownerID, ownerID, ""); err != nil {
		t.Fatalf("seed ownership: %v", err)
	}
	return d
}

func TestAdminListingArtifact_HappyPath(t *testing.T) {
	httpSrv, repo, auditFake, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	listing := seedListing(t, srv, "edgelock", "edgelock-v2.2", []string{"imx93-x"})
	installArtifactClient(srv, &fakeArtifactClient{
		artifacts: map[string][]mender.ReleaseArtifactSummary{
			"edgelock-v2.2": {
				{ID: "a1", Name: "edgelock-v2.2.mender", DeviceTypesCompatible: []string{"imx93-x"}},
			},
		},
	})

	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")
	url := httpSrv.URL + "/api/v1/listings/" + listing.ID.String() + "/artifact?device_type=imx93-x"
	resp, err := httpSrv.Client().Do(authedRequest(t, http.MethodGet, url, sess, csrf, nil))
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var got dto.ArtifactDownloadResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.ArtifactID != "a1" || got.DeviceType != "imx93-x" || got.Filename != "edgelock-v2.2.mender" {
		t.Errorf("response shape wrong: %+v", got)
	}
	if got.URL == "" {
		t.Errorf("expected non-empty URL")
	}

	// Audit event must be present.
	events, _ := auditFake.List(t.Context(), audit.ListFilter{Action: audit.ActionListingArtifactDownload})
	if len(events.Items) != 1 {
		t.Fatalf("expected one artifact-download audit event, got %d", len(events.Items))
	}
	if events.Items[0].Subject.ID != listing.ID.String() {
		t.Errorf("audit subject id = %q, want listing id", events.Items[0].Subject.ID)
	}
	if events.Items[0].Metadata["device_type"] != "imx93-x" {
		t.Errorf("audit metadata.device_type = %v, want imx93-x", events.Items[0].Metadata["device_type"])
	}
}

func TestAdminListingArtifact_RejectsBadDeviceType(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	listing := seedListing(t, srv, "edgelock", "edgelock-v2.2", []string{"imx93-x"})
	installArtifactClient(srv, &fakeArtifactClient{})

	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")
	url := httpSrv.URL + "/api/v1/listings/" + listing.ID.String() + "/artifact?device_type=raspberrypi4"
	resp, err := httpSrv.Client().Do(authedRequest(t, http.MethodGet, url, sess, csrf, nil))
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want 422", resp.StatusCode)
	}
}

func TestAdminListingArtifact_PATNotConfigured(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	listing := seedListing(t, srv, "edgelock", "edgelock-v2.2", []string{"imx93-x"})
	installArtifactClient(srv, &fakeArtifactClient{
		artifacts: map[string][]mender.ReleaseArtifactSummary{
			"edgelock-v2.2": {
				{ID: "a1", DeviceTypesCompatible: []string{"imx93-x"}},
			},
		},
		downloadOverride: func(_ string) (mender.ArtifactDownload, error) {
			return mender.ArtifactDownload{}, errMenderNotConfigured
		},
	})

	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")
	url := httpSrv.URL + "/api/v1/listings/" + listing.ID.String() + "/artifact?device_type=imx93-x"
	resp, err := httpSrv.Client().Do(authedRequest(t, http.MethodGet, url, sess, csrf, nil))
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", resp.StatusCode)
	}
}

func TestMyListingArtifact_HappyPath(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)

	listing := seedListing(t, srv, "edgelock", "edgelock-v2.2", []string{"imx93-x"})
	// Subscribe alice + attach listing to a visible channel so she
	// can see it.
	stable, _ := srv.channels.CreateChannel(t.Context(), channel.Channel{Name: "Stable", Visible: true})
	_ = srv.channels.AttachListing(t.Context(), stable.ID, listing.ID, nil)
	_ = srv.channels.AddSubscriber(t.Context(), stable.ID, alice.ID, nil)
	_ = seedDeviceForOwner(t, srv, alice.ID, "imx93-x")

	installArtifactClient(srv, &fakeArtifactClient{
		artifacts: map[string][]mender.ReleaseArtifactSummary{
			"edgelock-v2.2": {
				{ID: "a1", Name: "edgelock-v2.2.mender", DeviceTypesCompatible: []string{"imx93-x"}},
			},
		},
	})

	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")
	url := httpSrv.URL + "/api/v1/me/listings/" + listing.ID.String() + "/artifact?device_type=imx93-x"
	resp, err := httpSrv.Client().Do(authedRequest(t, http.MethodGet, url, sess, csrf, nil))
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var got dto.ArtifactDownloadResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.URL == "" || got.ArtifactID != "a1" {
		t.Errorf("response shape wrong: %+v", got)
	}
}

func TestMyListingArtifact_NotVisibleForbids(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	listing := seedListing(t, srv, "edgelock", "edgelock-v2.2", []string{"imx93-x"})
	// No channel + no subscription => listing is not visible.
	_ = seedDeviceForOwner(t, srv, alice.ID, "imx93-x")
	installArtifactClient(srv, &fakeArtifactClient{})

	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")
	url := httpSrv.URL + "/api/v1/me/listings/" + listing.ID.String() + "/artifact?device_type=imx93-x"
	resp, err := httpSrv.Client().Do(authedRequest(t, http.MethodGet, url, sess, csrf, nil))
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("status = %d, want 403", resp.StatusCode)
	}
}

func TestMyListingArtifact_RejectsUnownedDeviceType(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	listing := seedListing(t, srv, "multi", "multi-v1", []string{"imx93-x", "raspberrypi4"})
	stable, _ := srv.channels.CreateChannel(t.Context(), channel.Channel{Name: "Stable", Visible: true})
	_ = srv.channels.AttachListing(t.Context(), stable.ID, listing.ID, nil)
	_ = srv.channels.AddSubscriber(t.Context(), stable.ID, alice.ID, nil)
	// Alice owns imx93-x but is asking for raspberrypi4.
	_ = seedDeviceForOwner(t, srv, alice.ID, "imx93-x")
	installArtifactClient(srv, &fakeArtifactClient{
		artifacts: map[string][]mender.ReleaseArtifactSummary{
			"multi-v1": {
				{ID: "a1", DeviceTypesCompatible: []string{"raspberrypi4"}},
			},
		},
	})

	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")
	url := httpSrv.URL + "/api/v1/me/listings/" + listing.ID.String() + "/artifact?device_type=raspberrypi4"
	resp, err := httpSrv.Client().Do(authedRequest(t, http.MethodGet, url, sess, csrf, nil))
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want 422", resp.StatusCode)
	}
}

// Sanity: errMenderNotConfigured is exported package-private so
// test fakes can return it and exercise the not-configured branch.
var _ = errors.Is(errMenderNotConfigured, errMenderNotConfigured)
