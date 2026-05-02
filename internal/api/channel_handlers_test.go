//go:build test || integration

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/channel"
	"github.com/TheYoctoJester/mender-control/internal/domain/release"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

func channelFakeFromServer(t *testing.T, srv *Server) *channel.Fake {
	t.Helper()
	f, ok := srv.channels.(*channel.Fake)
	if !ok {
		t.Fatalf("expected *channel.Fake, got %T", srv.channels)
	}
	return f
}

// seedReleaseInCache primes the Mender-releases cache (slice 7.5)
// so the slice-8 release Create handler's strict validation accepts
// the supplied name.
func seedReleaseInCache(t *testing.T, srv *Server, name string) {
	t.Helper()
	repo, ok := srv.releases.(*release.Fake)
	if !ok {
		t.Fatalf("expected *release.Fake, got %T", srv.releases)
	}
	if _, err := repo.Upsert(t.Context(), release.Release{
		Name:         name,
		LastSyncedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("seed release %q: %v", name, err)
	}
}

func TestCreateListing_HappyPath(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	seedReleaseInCache(t, srv, "widgetos-3.2.1")
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	body, _ := json.Marshal(dto.CreateListingRequest{
		Name:              "WidgetOS 3.2.1",
		MenderReleaseName: "widgetos-3.2.1",
		Description:       "stable build",
		DeviceTypes:       []string{"raspberrypi4"},
	})
	r, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, httpSrv.URL+"/api/v1/listings", bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	r.Header.Set("X-CSRF-Token", csrf)

	resp, err := httpSrv.Client().Do(r)
	if err != nil {
		t.Fatalf("POST /listings: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want 201", resp.StatusCode)
	}
	var out dto.ListingResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.MenderReleaseName != "widgetos-3.2.1" {
		t.Errorf("response shape wrong: %+v", out)
	}

	if _, err := channelFakeFromServer(t, srv).GetListingByMenderReleaseName(context.Background(), "widgetos-3.2.1"); err != nil {
		t.Errorf("expected fake to have the new release: %v", err)
	}
}

func TestCreateListing_RejectsUnknownReleaseName(t *testing.T) {
	httpSrv, repo, _, _, _, _, _ := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	body, _ := json.Marshal(dto.CreateListingRequest{
		Name:              "Mystery",
		MenderReleaseName: "this-release-does-not-exist",
	})
	r, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, httpSrv.URL+"/api/v1/listings", bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	r.Header.Set("X-CSRF-Token", csrf)

	resp, err := httpSrv.Client().Do(r)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want 422", resp.StatusCode)
	}
}

func TestCreateChannel_HappyPath(t *testing.T) {
	httpSrv, repo, _, _, _, _, _ := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	body, _ := json.Marshal(dto.CreateChannelRequest{
		Name:        "Industrial",
		Description: "Releases for industrial sensors.",
		Visible:     true,
	})
	r, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, httpSrv.URL+"/api/v1/channels", bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	r.Header.Set("X-CSRF-Token", csrf)

	resp, err := httpSrv.Client().Do(r)
	if err != nil {
		t.Fatalf("POST /channels: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want 201", resp.StatusCode)
	}
}

func TestChannelListings_AddRemove(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)

	cat, err := srv.channels.CreateChannel(t.Context(), channel.Channel{Name: "Industrial", Visible: true})
	if err != nil {
		t.Fatalf("seed channel: %v", err)
	}
	rel, err := srv.channels.CreateListing(t.Context(), channel.Listing{
		Name: "WidgetOS", MenderReleaseName: "widgetos-1",
	})
	if err != nil {
		t.Fatalf("seed release: %v", err)
	}

	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	addURL := httpSrv.URL + "/api/v1/channels/" + cat.ID.String() + "/listings/" + rel.ID.String()
	addReq := authedRequest(t, http.MethodPost, addURL, sess, csrf, nil)
	resp, err := httpSrv.Client().Do(addReq)
	if err != nil {
		t.Fatalf("POST member: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("add status = %d, want 204", resp.StatusCode)
	}

	members, err := srv.channels.ListChannelListings(t.Context(), cat.ID)
	if err != nil {
		t.Fatalf("ListMembers: %v", err)
	}
	if len(members) != 1 || members[0].ID != rel.ID {
		t.Errorf("expected the release to be a member, got %+v", members)
	}

	delReq := authedRequest(t, http.MethodDelete, addURL, sess, csrf, nil)
	resp2, err := httpSrv.Client().Do(delReq)
	if err != nil {
		t.Fatalf("DELETE member: %v", err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusNoContent {
		t.Fatalf("remove status = %d, want 204", resp2.StatusCode)
	}
}

func TestChannelSubscriber_AddRemove(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)

	cat, err := srv.channels.CreateChannel(t.Context(), channel.Channel{Name: "Industrial", Visible: true})
	if err != nil {
		t.Fatalf("seed channel: %v", err)
	}

	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")
	url := httpSrv.URL + "/api/v1/channels/" + cat.ID.String() + "/subscribers/" + alice.ID.String()

	addReq := authedRequest(t, http.MethodPost, url, sess, csrf, nil)
	resp, err := httpSrv.Client().Do(addReq)
	if err != nil {
		t.Fatalf("POST subscriber: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", resp.StatusCode)
	}

	cats, err := srv.channels.ListChannelsForUser(t.Context(), alice.ID)
	if err != nil {
		t.Fatalf("ListChannelsForUser: %v", err)
	}
	if len(cats) != 1 || cats[0].ID != cat.ID {
		t.Errorf("expected alice subscribed to the channel, got %+v", cats)
	}

	delReq := authedRequest(t, http.MethodDelete, url, sess, csrf, nil)
	resp2, err := httpSrv.Client().Do(delReq)
	if err != nil {
		t.Fatalf("DELETE subscriber: %v", err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", resp2.StatusCode)
	}
}

// In v1 the Mender release name is immutable; PATCH on a release
// changes display metadata only.
func TestUpdateListing_PatchAndImmutableReleaseName(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)

	created, err := srv.channels.CreateListing(t.Context(), channel.Listing{
		Name: "v1", MenderReleaseName: "rel-x", DeviceTypes: []string{"a"},
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")
	rename := "v1.1"
	body, _ := json.Marshal(dto.UpdateListingRequest{
		Name: &rename,
	})
	r, _ := http.NewRequestWithContext(t.Context(), http.MethodPatch, httpSrv.URL+"/api/v1/listings/"+created.ID.String(), bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	r.Header.Set("X-CSRF-Token", csrf)

	resp, err := httpSrv.Client().Do(r)
	if err != nil {
		t.Fatalf("PATCH: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var got dto.ListingResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Name != "v1.1" {
		t.Errorf("name = %q, want v1.1", got.Name)
	}
	if got.MenderReleaseName != "rel-x" {
		t.Errorf("release name should be immutable, got %q", got.MenderReleaseName)
	}
}

// Sanity-check uuid stays referenced (avoids unused-import) when we
// remove tests later.
var _ = uuid.UUID{}

// TestChannelAuditSubjectTypes pins down which audit subject_type
// each action emits. The slice-8.1 split introduced a Channel and a
// Listing as distinct entities; channel.* events stamp
// subject_type="channel" with the channel UUID in subject.id (any
// related listing/user id rides in metadata.label), and listing.*
// events stamp subject_type="catalog_entry" — the historical wire
// value for SubjectListing — with the listing UUID in subject.id.
// Before 2026-05-02 every channel.* event was misemitted under
// SubjectListing because no SubjectChannel constant existed; this
// test guards the fix.
func TestChannelAuditSubjectTypes(t *testing.T) {
	httpSrv, repo, auditFake, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	seedReleaseInCache(t, srv, "widgetos-3.2.1")
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	// listing.create
	createBody, _ := json.Marshal(dto.CreateListingRequest{
		Name:              "WidgetOS 3.2.1",
		MenderReleaseName: "widgetos-3.2.1",
		DeviceTypes:       []string{"raspberrypi4"},
	})
	listingResp := doAuthed(t, httpSrv, http.MethodPost, "/api/v1/listings", sess, csrf, createBody)
	if listingResp.StatusCode != http.StatusCreated {
		t.Fatalf("create listing: status=%d", listingResp.StatusCode)
	}
	var listing dto.ListingResponse
	if err := json.NewDecoder(listingResp.Body).Decode(&listing); err != nil {
		t.Fatalf("decode listing: %v", err)
	}
	listingResp.Body.Close()

	// channel.create
	chanBody, _ := json.Marshal(dto.CreateChannelRequest{Name: "Industrial", Visible: true})
	chanResp := doAuthed(t, httpSrv, http.MethodPost, "/api/v1/channels", sess, csrf, chanBody)
	if chanResp.StatusCode != http.StatusCreated {
		t.Fatalf("create channel: status=%d", chanResp.StatusCode)
	}
	var ch dto.ChannelResponse
	if err := json.NewDecoder(chanResp.Body).Decode(&ch); err != nil {
		t.Fatalf("decode channel: %v", err)
	}
	chanResp.Body.Close()

	// channel.listing.attach
	attachURL := "/api/v1/channels/" + ch.ID.String() + "/listings/" + listing.ID.String()
	if r := doAuthed(t, httpSrv, http.MethodPost, attachURL, sess, csrf, nil); r.StatusCode != http.StatusNoContent {
		t.Fatalf("attach: status=%d", r.StatusCode)
	}
	// channel.subscriber.add
	subURL := "/api/v1/channels/" + ch.ID.String() + "/subscribers/" + alice.ID.String()
	if r := doAuthed(t, httpSrv, http.MethodPost, subURL, sess, csrf, nil); r.StatusCode != http.StatusNoContent {
		t.Fatalf("subscribe: status=%d", r.StatusCode)
	}
	// channel.subscriber.remove
	if r := doAuthed(t, httpSrv, http.MethodDelete, subURL, sess, csrf, nil); r.StatusCode != http.StatusNoContent {
		t.Fatalf("unsubscribe: status=%d", r.StatusCode)
	}
	// channel.listing.detach
	if r := doAuthed(t, httpSrv, http.MethodDelete, attachURL, sess, csrf, nil); r.StatusCode != http.StatusNoContent {
		t.Fatalf("detach: status=%d", r.StatusCode)
	}
	// listing.delete (must come before channel.delete since channel
	// delete cascades attachments).
	if r := doAuthed(t, httpSrv, http.MethodDelete, "/api/v1/listings/"+listing.ID.String(), sess, csrf, nil); r.StatusCode != http.StatusNoContent {
		t.Fatalf("delete listing: status=%d", r.StatusCode)
	}
	// channel.delete
	if r := doAuthed(t, httpSrv, http.MethodDelete, "/api/v1/channels/"+ch.ID.String(), sess, csrf, nil); r.StatusCode != http.StatusNoContent {
		t.Fatalf("delete channel: status=%d", r.StatusCode)
	}

	cases := []struct {
		action   string
		wantType audit.SubjectType
		wantID   string
	}{
		{"listing.create", audit.SubjectListing, listing.ID.String()},
		{"listing.delete", audit.SubjectListing, listing.ID.String()},
		{"channel.create", audit.SubjectChannel, ch.ID.String()},
		{"channel.listing.attach", audit.SubjectChannel, ch.ID.String()},
		{"channel.listing.detach", audit.SubjectChannel, ch.ID.String()},
		{"channel.subscriber.add", audit.SubjectChannel, ch.ID.String()},
		{"channel.subscriber.remove", audit.SubjectChannel, ch.ID.String()},
		{"channel.delete", audit.SubjectChannel, ch.ID.String()},
	}
	for _, c := range cases {
		t.Run(c.action, func(t *testing.T) {
			e, ok := auditFake.Find(func(e audit.Event) bool { return e.Action == c.action })
			if !ok {
				t.Fatalf("no audit event with action=%q recorded", c.action)
			}
			if e.Subject.Type != c.wantType {
				t.Errorf("subject.type = %q, want %q", e.Subject.Type, c.wantType)
			}
			if e.Subject.ID != c.wantID {
				t.Errorf("subject.id = %q, want %q", e.Subject.ID, c.wantID)
			}
		})
	}
}

// doAuthed is a small DRY helper for the handler tests above; the
// original tests inlined the request construction.
func doAuthed(t *testing.T, srv *httptest.Server, method, path, sess, csrf string, body []byte) *http.Response {
	t.Helper()
	var rdr *bytes.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	var req *http.Request
	var err error
	if rdr != nil {
		req, err = http.NewRequestWithContext(t.Context(), method, srv.URL+path, rdr)
	} else {
		req, err = http.NewRequestWithContext(t.Context(), method, srv.URL+path, nil)
	}
	if err != nil {
		t.Fatalf("new request %s %s: %v", method, path, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	req.Header.Set("X-CSRF-Token", csrf)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("do %s %s: %v", method, path, err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}
