//go:build test || integration

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/channel"
	"github.com/TheYoctoJester/mender-control/internal/domain/device"
	domimage "github.com/TheYoctoJester/mender-control/internal/domain/image"
	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
	"github.com/TheYoctoJester/mender-control/internal/domain/ownership"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

func imageFakeFromServer(t *testing.T, srv *Server) *domimage.Fake {
	t.Helper()
	f, ok := srv.images.(*domimage.Fake)
	if !ok {
		t.Fatalf("expected *image.Fake, got %T", srv.images)
	}
	return f
}

// buildImageMultipart wraps the supplied bytes in a multipart body
// under field "file" and returns the body + content-type header.
func buildImageMultipart(t *testing.T, filename string, payload []byte) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, err := w.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	if _, err := part.Write(payload); err != nil {
		t.Fatalf("write part: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close multipart: %v", err)
	}
	return &buf, w.FormDataContentType()
}

func tinyPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 200, G: 50, B: 100, A: 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatalf("png encode: %v", err)
	}
	return b.Bytes()
}

func uploadImage(t *testing.T, httpSrv, method, url, session, csrf string, body io.Reader, contentType string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, httpSrv+url, body)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", contentType)
	req.AddCookie(&http.Cookie{Name: "mc_session", Value: session})
	req.AddCookie(&http.Cookie{Name: "mc_csrf", Value: csrf})
	req.Header.Set("X-CSRF-Token", csrf)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do request: %v", err)
	}
	return resp
}

// --- Branding logo --------------------------------------------------------

func TestPutBrandingLogo_PlatformAdmin(t *testing.T) {
	httpSrv, repo, _, _, _, _ := testServerFull(t, &fakeProber{err: errProberNotConfigured})
	seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	session, csrf, _ := login(t, httpSrv, "admin@example.com", "hunter2!")

	body, ct := buildImageMultipart(t, "logo.png", tinyPNG(t))
	resp := uploadImage(t, httpSrv.URL, http.MethodPut, "/api/v1/system/branding-logo", session, csrf, body, ct)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, want 200; body=%s", resp.StatusCode, raw)
	}

	var out ImageUploadResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.ID == uuid.Nil {
		t.Fatal("response missing id")
	}
	if !strings.HasPrefix(out.URL, "/api/v1/images/") {
		t.Fatalf("url = %q, want prefix /api/v1/images/", out.URL)
	}
	if out.MIME != "image/png" {
		t.Fatalf("mime = %q, want image/png", out.MIME)
	}

	// /api/v1/branding (public) should now report this URL.
	bResp, err := http.Get(httpSrv.URL + "/api/v1/branding")
	if err != nil {
		t.Fatalf("get branding: %v", err)
	}
	defer bResp.Body.Close()
	var branding struct {
		LogoURL string `json:"logo_url"`
	}
	if err := json.NewDecoder(bResp.Body).Decode(&branding); err != nil {
		t.Fatalf("decode branding: %v", err)
	}
	if branding.LogoURL != out.URL {
		t.Fatalf("branding logo_url = %q, want %q", branding.LogoURL, out.URL)
	}
}

func TestPutBrandingLogo_RegularUserForbidden(t *testing.T) {
	httpSrv, repo, _ := testServer(t)
	seedUser(t, repo, "reg@example.com", "hunter2!", user.RoleRegular)
	session, csrf, _ := login(t, httpSrv, "reg@example.com", "hunter2!")

	body, ct := buildImageMultipart(t, "logo.png", tinyPNG(t))
	resp := uploadImage(t, httpSrv.URL, http.MethodPut, "/api/v1/system/branding-logo", session, csrf, body, ct)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", resp.StatusCode)
	}
}

// --- Organization image ---------------------------------------------------

func seedOrg(t *testing.T, srv *Server, name string) organization.Organization {
	t.Helper()
	org, err := srv.organizations.CreateOrganization(t.Context(), organization.Organization{
		ID:        uuid.New(),
		Name:      name,
		CreatedAt: time.Now().UTC(),
		UpdatedAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("create org %q: %v", name, err)
	}
	return org
}

func addOrgMember(t *testing.T, srv *Server, orgID, userID uuid.UUID, role organization.Role) {
	t.Helper()
	if err := srv.organizations.AddMember(t.Context(), userID, orgID, role); err != nil {
		t.Fatalf("add member: %v", err)
	}
}

func TestPutOrganizationImage_OrgAdmin(t *testing.T) {
	httpSrv, repo, _, _, _, _, server := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "hunter2!", user.RoleRegular)
	org := seedOrg(t, server, "Acme")
	addOrgMember(t, server, org.ID, admin.ID, organization.RoleAdmin)

	session, csrf, _ := login(t, httpSrv, "admin@example.com", "hunter2!")
	body, ct := buildImageMultipart(t, "avatar.png", tinyPNG(t))
	resp := uploadImage(t, httpSrv.URL, http.MethodPut, "/api/v1/organizations/"+org.ID.String()+"/image", session, csrf, body, ct)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, want 200; body=%s", resp.StatusCode, raw)
	}
	if got := imageFakeFromServer(t, server).OrganizationImage(org.ID); got == nil {
		t.Fatal("image fake did not record the org assignment")
	}
}

func TestPutOrganizationImage_OtherOrgAdminForbidden(t *testing.T) {
	httpSrv, repo, _, _, _, _, server := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "hunter2!", user.RoleRegular)
	other := seedOrg(t, server, "Other Org")
	myOrg := seedOrg(t, server, "My Org")
	addOrgMember(t, server, myOrg.ID, admin.ID, organization.RoleAdmin)

	session, csrf, _ := login(t, httpSrv, "admin@example.com", "hunter2!")
	body, ct := buildImageMultipart(t, "avatar.png", tinyPNG(t))
	resp := uploadImage(t, httpSrv.URL, http.MethodPut, "/api/v1/organizations/"+other.ID.String()+"/image", session, csrf, body, ct)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", resp.StatusCode)
	}
}

func TestPutOrganizationImage_MemberForbidden(t *testing.T) {
	httpSrv, repo, _, _, _, _, server := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	mem := seedUser(t, repo, "mem@example.com", "hunter2!", user.RoleRegular)
	org := seedOrg(t, server, "Acme")
	addOrgMember(t, server, org.ID, mem.ID, organization.RoleMember)

	session, csrf, _ := login(t, httpSrv, "mem@example.com", "hunter2!")
	body, ct := buildImageMultipart(t, "avatar.png", tinyPNG(t))
	resp := uploadImage(t, httpSrv.URL, http.MethodPut, "/api/v1/organizations/"+org.ID.String()+"/image", session, csrf, body, ct)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", resp.StatusCode)
	}
}

// --- Device image ---------------------------------------------------------

func seedDevice(t *testing.T, srv *Server, orgID *uuid.UUID) device.Device {
	t.Helper()
	deviceFake, ok := srv.devices.(*device.Fake)
	if !ok {
		t.Fatalf("expected *device.Fake, got %T", srv.devices)
	}
	dev := device.Device{
		ID:             uuid.New(),
		Name:           "dev-" + uuid.NewString()[:8],
		Status:         device.StatusAccepted,
		DeviceType:     "raspberrypi4",
		ClaimKey:       uuid.NewString()[:8],
		OrganizationID: orgID,
		CreatedAt:      time.Now().UTC(),
		UpdatedAt:      time.Now().UTC(),
	}
	if err := deviceFake.Upsert(context.Background(), dev); err != nil {
		t.Fatalf("upsert device: %v", err)
	}
	return dev
}

func TestPutDeviceImage_PlatformAdmin(t *testing.T) {
	httpSrv, repo, _, _, _, _, server := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	dev := seedDevice(t, server, nil)

	session, csrf, _ := login(t, httpSrv, "admin@example.com", "hunter2!")
	body, ct := buildImageMultipart(t, "avatar.png", tinyPNG(t))
	resp := uploadImage(t, httpSrv.URL, http.MethodPut, "/api/v1/devices/"+dev.ID.String()+"/image", session, csrf, body, ct)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, want 200; body=%s", resp.StatusCode, raw)
	}
}

func TestPutDeviceImage_OrgAdminOfDevicesOrg(t *testing.T) {
	httpSrv, repo, _, _, _, _, server := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "hunter2!", user.RoleRegular)
	org := seedOrg(t, server, "Acme")
	addOrgMember(t, server, org.ID, admin.ID, organization.RoleAdmin)
	dev := seedDevice(t, server, &org.ID)

	session, csrf, _ := login(t, httpSrv, "admin@example.com", "hunter2!")
	body, ct := buildImageMultipart(t, "avatar.png", tinyPNG(t))
	resp := uploadImage(t, httpSrv.URL, http.MethodPut, "/api/v1/devices/"+dev.ID.String()+"/image", session, csrf, body, ct)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, want 200; body=%s", resp.StatusCode, raw)
	}
}

func TestPutDeviceImage_ActiveOwner(t *testing.T) {
	httpSrv, repo, _, _, _, _, server := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	owner := seedUser(t, repo, "owner@example.com", "hunter2!", user.RoleRegular)
	dev := seedDevice(t, server, nil)
	ownFake, ok := server.ownerships.(*ownership.Fake)
	if !ok {
		t.Fatalf("expected *ownership.Fake, got %T", server.ownerships)
	}
	if _, err := ownFake.Assign(t.Context(), dev.ID, owner.ID, owner.ID, ""); err != nil {
		t.Fatalf("assign ownership: %v", err)
	}

	session, csrf, _ := login(t, httpSrv, "owner@example.com", "hunter2!")
	body, ct := buildImageMultipart(t, "avatar.png", tinyPNG(t))
	resp := uploadImage(t, httpSrv.URL, http.MethodPut, "/api/v1/devices/"+dev.ID.String()+"/image", session, csrf, body, ct)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, want 200; body=%s", resp.StatusCode, raw)
	}
}

func TestPutDeviceImage_NonOwnerNotInOrgGets404(t *testing.T) {
	httpSrv, repo, _, _, _, _, server := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	seedUser(t, repo, "rando@example.com", "hunter2!", user.RoleRegular)
	dev := seedDevice(t, server, nil)

	session, csrf, _ := login(t, httpSrv, "rando@example.com", "hunter2!")
	body, ct := buildImageMultipart(t, "avatar.png", tinyPNG(t))
	resp := uploadImage(t, httpSrv.URL, http.MethodPut, "/api/v1/devices/"+dev.ID.String()+"/image", session, csrf, body, ct)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
}

// --- Channel + Listing images (platform-admin gated) ----------------------

func TestPutChannelImage_PlatformAdmin(t *testing.T) {
	httpSrv, repo, _, _, _, _, server := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	cf := channelFakeFromServer(t, server)
	ch, err := cf.CreateChannel(t.Context(), channel.Channel{ID: uuid.New(), Name: "ch1", Visible: true})
	if err != nil {
		t.Fatalf("create channel: %v", err)
	}

	session, csrf, _ := login(t, httpSrv, "admin@example.com", "hunter2!")
	body, ct := buildImageMultipart(t, "avatar.png", tinyPNG(t))
	resp := uploadImage(t, httpSrv.URL, http.MethodPut, "/api/v1/channels/"+ch.ID.String()+"/image", session, csrf, body, ct)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, want 200; body=%s", resp.StatusCode, raw)
	}
}

func TestPutChannelImage_RegularForbidden(t *testing.T) {
	httpSrv, repo, _, _, _, _, server := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	seedUser(t, repo, "reg@example.com", "hunter2!", user.RoleRegular)
	cf := channelFakeFromServer(t, server)
	ch, err := cf.CreateChannel(t.Context(), channel.Channel{ID: uuid.New(), Name: "ch1", Visible: true})
	if err != nil {
		t.Fatalf("create channel: %v", err)
	}

	session, csrf, _ := login(t, httpSrv, "reg@example.com", "hunter2!")
	body, ct := buildImageMultipart(t, "avatar.png", tinyPNG(t))
	resp := uploadImage(t, httpSrv.URL, http.MethodPut, "/api/v1/channels/"+ch.ID.String()+"/image", session, csrf, body, ct)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", resp.StatusCode)
	}
}

// --- GET /api/v1/images/{id} ----------------------------------------------

func TestGetImage_PublicWithCacheAndETag(t *testing.T) {
	httpSrv, repo, _, _, _, _, server := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	session, csrf, _ := login(t, httpSrv, "admin@example.com", "hunter2!")

	body, ct := buildImageMultipart(t, "logo.png", tinyPNG(t))
	resp := uploadImage(t, httpSrv.URL, http.MethodPut, "/api/v1/system/branding-logo", session, csrf, body, ct)
	defer resp.Body.Close()
	var up ImageUploadResponse
	if err := json.NewDecoder(resp.Body).Decode(&up); err != nil {
		t.Fatalf("decode upload: %v", err)
	}

	// First fetch — unauthenticated.
	getURL := httpSrv.URL + up.URL
	first, err := http.Get(getURL)
	if err != nil {
		t.Fatalf("get image: %v", err)
	}
	defer first.Body.Close()
	if first.StatusCode != http.StatusOK {
		t.Fatalf("get status = %d, want 200", first.StatusCode)
	}
	if got := first.Header.Get("Cache-Control"); !strings.Contains(got, "immutable") {
		t.Fatalf("Cache-Control = %q, want immutable", got)
	}
	etag := first.Header.Get("ETag")
	if etag == "" {
		t.Fatal("missing ETag header")
	}

	// Second fetch with If-None-Match — expect 304.
	req, _ := http.NewRequest(http.MethodGet, getURL, nil)
	req.Header.Set("If-None-Match", etag)
	second, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("get image (conditional): %v", err)
	}
	defer second.Body.Close()
	if second.StatusCode != http.StatusNotModified {
		t.Fatalf("conditional get status = %d, want 304", second.StatusCode)
	}
	_ = server
}

// --- Validation paths -----------------------------------------------------

func TestPutImage_RejectsTextPayload(t *testing.T) {
	httpSrv, repo, _ := testServer(t)
	seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	session, csrf, _ := login(t, httpSrv, "admin@example.com", "hunter2!")

	body, ct := buildImageMultipart(t, "fake.png", []byte("definitely not an image\n"))
	resp := uploadImage(t, httpSrv.URL, http.MethodPut, "/api/v1/system/branding-logo", session, csrf, body, ct)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("status = %d, want 415", resp.StatusCode)
	}
}

func TestPutImage_MissingFilePart(t *testing.T) {
	httpSrv, repo, _ := testServer(t)
	seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	session, csrf, _ := login(t, httpSrv, "admin@example.com", "hunter2!")

	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	// no "file" part — add an unrelated field instead.
	_ = w.WriteField("unrelated", "x")
	w.Close()

	resp := uploadImage(t, httpSrv.URL, http.MethodPut, "/api/v1/system/branding-logo", session, csrf, &buf, w.FormDataContentType())
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
}
