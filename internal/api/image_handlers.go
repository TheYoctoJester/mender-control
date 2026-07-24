package api

import (
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/authz"
	"github.com/TheYoctoJester/mender-control/internal/domain/channel"
	domimage "github.com/TheYoctoJester/mender-control/internal/domain/image"
	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
	"github.com/TheYoctoJester/mender-control/internal/imageio"
)

// imagePathPrefix is the canonical SPA-facing URL prefix for a stored
// image. The branding logo path writes this into
// system_config.branding_logo_url; the entity DTOs build their
// image_url field with the same prefix.
const imagePathPrefix = "/api/v1/images/"

// ImageURLFor returns the canonical self-URL for an image id, or nil
// when the id is nil. Exposed so other api/* files can build entity
// response DTOs without duplicating the prefix string.
func ImageURLFor(id *uuid.UUID) *string {
	if id == nil {
		return nil
	}
	u := imagePathPrefix + id.String()
	return &u
}

// --- GET /api/v1/images/{id} (public) -------------------------------------

func (s *Server) handleGetImage(w http.ResponseWriter, r *http.Request) {
	id, ok := imageIDFromURL(r)
	if !ok {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeInvalidID, "invalid image id")
		return
	}

	// Honour If-None-Match against the id itself: every uploaded
	// image is content-addressed via sha256, so the id is a stable
	// ETag for the lifetime of the row.
	etag := `"` + id.String() + `"`
	if matchesIfNoneMatch(r.Header.Get("If-None-Match"), etag) {
		w.Header().Set("ETag", etag)
		w.WriteHeader(http.StatusNotModified)
		return
	}

	img, err := s.images.Get(r.Context(), id)
	if err != nil {
		if errors.Is(err, domimage.ErrNotFound) {
			WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "image not found")
			return
		}
		WriteError(w, r, err)
		return
	}

	w.Header().Set("Content-Type", img.MIME)
	w.Header().Set("Content-Length", strconv.Itoa(img.SizeBytes))
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(img.Bytes)
}

// --- PUT/DELETE /api/v1/system/branding-logo ------------------------------

func (s *Server) handlePutBrandingLogo(w http.ResponseWriter, r *http.Request) {
	img, ok := s.acceptImageUpload(w, r, imageio.LogoMaxEdge)
	if !ok {
		return
	}
	cfg, err := s.sysconfigRepo.Get(r.Context())
	if err != nil {
		WriteError(w, r, err)
		return
	}
	cfg.BrandingLogoURL = imagePathPrefix + img.ID.String()
	cfg.UpdatedAt = time.Now().UTC()
	if u, ok := userFromContext(r.Context()); ok {
		id := u.ID
		cfg.UpdatedBy = &id
	}
	if err := s.sysconfigRepo.Update(r.Context(), cfg); err != nil {
		WriteError(w, r, err)
		return
	}
	s.recordImageEvent(r, audit.ActionBrandingLogoSet, audit.SubjectSystem, "system",
		img, nil)
	writeJSON(w, http.StatusOK, imageResponseDTO(img))
}

func (s *Server) handleDeleteBrandingLogo(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.sysconfigRepo.Get(r.Context())
	if err != nil {
		WriteError(w, r, err)
		return
	}
	previous := cfg.BrandingLogoURL
	if previous == "" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	cfg.BrandingLogoURL = ""
	cfg.UpdatedAt = time.Now().UTC()
	if u, ok := userFromContext(r.Context()); ok {
		id := u.ID
		cfg.UpdatedBy = &id
	}
	if err := s.sysconfigRepo.Update(r.Context(), cfg); err != nil {
		WriteError(w, r, err)
		return
	}
	s.recordBrandingLogoClear(r, previous)
	w.WriteHeader(http.StatusNoContent)
}

// --- PUT/DELETE /api/v1/organizations/{id}/image --------------------------

func (s *Server) handlePutOrganizationImage(w http.ResponseWriter, r *http.Request) {
	orgID, ok := orgIDFromURL(r)
	if !ok {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeInvalidID, "invalid organization id")
		return
	}
	if _, err := s.organizations.GetOrganization(r.Context(), orgID); err != nil {
		if errors.Is(err, organization.ErrNotFound) {
			WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "organization not found")
			return
		}
		WriteError(w, r, err)
		return
	}
	img, ok := s.acceptImageUpload(w, r, imageio.AvatarMaxEdge)
	if !ok {
		return
	}
	if err := s.images.SetOrganizationImage(r.Context(), orgID, &img.ID); err != nil {
		WriteError(w, r, err)
		return
	}
	s.recordImageEvent(r, audit.ActionOrgImageSet, audit.SubjectOrganization, orgID.String(), img, nil)
	writeJSON(w, http.StatusOK, imageResponseDTO(img))
}

func (s *Server) handleDeleteOrganizationImage(w http.ResponseWriter, r *http.Request) {
	orgID, ok := orgIDFromURL(r)
	if !ok {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeInvalidID, "invalid organization id")
		return
	}
	org, err := s.organizations.GetOrganization(r.Context(), orgID)
	if err != nil {
		if errors.Is(err, organization.ErrNotFound) {
			WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "organization not found")
			return
		}
		WriteError(w, r, err)
		return
	}
	if org.ImageID == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	previous := *org.ImageID
	if err := s.images.SetOrganizationImage(r.Context(), orgID, nil); err != nil {
		WriteError(w, r, err)
		return
	}
	s.recordImageClear(r, audit.ActionOrgImageClear, audit.SubjectOrganization, orgID.String(), previous)
	w.WriteHeader(http.StatusNoContent)
}

// --- PUT/DELETE /api/v1/devices/{id}/image --------------------------------

func (s *Server) handlePutDeviceImage(w http.ResponseWriter, r *http.Request) {
	deviceID, ok := imageIDFromURL(r)
	if !ok {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeInvalidID, "invalid device id")
		return
	}
	if !s.canEditDeviceImage(w, r, deviceID) {
		return
	}
	img, ok := s.acceptImageUpload(w, r, imageio.AvatarMaxEdge)
	if !ok {
		return
	}
	if err := s.images.SetDeviceImage(r.Context(), deviceID, &img.ID); err != nil {
		WriteError(w, r, err)
		return
	}
	s.recordImageEvent(r, audit.ActionDeviceImageSet, audit.SubjectDevice, deviceID.String(), img, nil)
	writeJSON(w, http.StatusOK, imageResponseDTO(img))
}

func (s *Server) handleDeleteDeviceImage(w http.ResponseWriter, r *http.Request) {
	deviceID, ok := imageIDFromURL(r)
	if !ok {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeInvalidID, "invalid device id")
		return
	}
	if !s.canEditDeviceImage(w, r, deviceID) {
		return
	}
	dev, err := s.devices.Get(r.Context(), deviceID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if dev.ImageID == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	previous := *dev.ImageID
	if err := s.images.SetDeviceImage(r.Context(), deviceID, nil); err != nil {
		WriteError(w, r, err)
		return
	}
	s.recordImageClear(r, audit.ActionDeviceImageClear, audit.SubjectDevice, deviceID.String(), previous)
	w.WriteHeader(http.StatusNoContent)
}

// canEditDeviceImage 404s the caller and returns false if the actor is
// neither platform admin, nor org admin of the device's org, nor the
// device's active owner. Returns true (without writing anything) when
// the caller is allowed to proceed.
//
// Mirrors the inline check at claim_handlers.go (claim_accept) — 404
// rather than 403 so the API doesn't leak device-id existence to
// unauthorised callers.
func (s *Server) canEditDeviceImage(w http.ResponseWriter, r *http.Request, deviceID uuid.UUID) bool {
	actor, ok := userFromContext(r.Context())
	if !ok {
		s.write401(w, r)
		return false
	}
	dev, err := s.devices.Get(r.Context(), deviceID)
	if err != nil {
		// Hide the not-found-vs-forbidden distinction.
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "device not found")
		return false
	}
	if actor.Role == user.RolePlatformAdmin {
		return true
	}
	if dev.OrganizationID != nil {
		if ok, err := s.authz.HasCapabilityAt(r.Context(), actor.ID, *dev.OrganizationID, authz.CapDeviceEdit); err == nil && ok {
			return true
		}
	}
	if own, err := s.ownerships.GetActive(r.Context(), deviceID); err == nil && own.OwnerID == actor.ID {
		return true
	}
	WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "device not found")
	return false
}

// --- PUT/DELETE /api/v1/channels/{id}/image (platform admin) ---------------

func (s *Server) handlePutChannelImage(w http.ResponseWriter, r *http.Request) {
	id, ok := imageIDFromURL(r)
	if !ok {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeInvalidID, "invalid channel id")
		return
	}
	if _, err := s.channels.GetChannel(r.Context(), id); err != nil {
		if errors.Is(err, channel.ErrNotFound) {
			WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "channel not found")
			return
		}
		WriteError(w, r, err)
		return
	}
	img, ok := s.acceptImageUpload(w, r, imageio.AvatarMaxEdge)
	if !ok {
		return
	}
	if err := s.images.SetChannelImage(r.Context(), id, &img.ID); err != nil {
		WriteError(w, r, err)
		return
	}
	s.recordImageEvent(r, audit.ActionChannelImageSet, audit.SubjectChannel, id.String(), img, nil)
	writeJSON(w, http.StatusOK, imageResponseDTO(img))
}

func (s *Server) handleDeleteChannelImage(w http.ResponseWriter, r *http.Request) {
	id, ok := imageIDFromURL(r)
	if !ok {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeInvalidID, "invalid channel id")
		return
	}
	ch, err := s.channels.GetChannel(r.Context(), id)
	if err != nil {
		if errors.Is(err, channel.ErrNotFound) {
			WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "channel not found")
			return
		}
		WriteError(w, r, err)
		return
	}
	if ch.ImageID == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	previous := *ch.ImageID
	if err := s.images.SetChannelImage(r.Context(), id, nil); err != nil {
		WriteError(w, r, err)
		return
	}
	s.recordImageClear(r, audit.ActionChannelImageClear, audit.SubjectChannel, id.String(), previous)
	w.WriteHeader(http.StatusNoContent)
}

// --- PUT/DELETE /api/v1/listings/{id}/image (platform admin) ---------------

func (s *Server) handlePutListingImage(w http.ResponseWriter, r *http.Request) {
	id, ok := imageIDFromURL(r)
	if !ok {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeInvalidID, "invalid listing id")
		return
	}
	if _, err := s.channels.GetListing(r.Context(), id); err != nil {
		if errors.Is(err, channel.ErrNotFound) {
			WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "listing not found")
			return
		}
		WriteError(w, r, err)
		return
	}
	img, ok := s.acceptImageUpload(w, r, imageio.AvatarMaxEdge)
	if !ok {
		return
	}
	if err := s.images.SetListingImage(r.Context(), id, &img.ID); err != nil {
		WriteError(w, r, err)
		return
	}
	s.recordImageEvent(r, audit.ActionListingImageSet, audit.SubjectListing, id.String(), img, nil)
	writeJSON(w, http.StatusOK, imageResponseDTO(img))
}

func (s *Server) handleDeleteListingImage(w http.ResponseWriter, r *http.Request) {
	id, ok := imageIDFromURL(r)
	if !ok {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeInvalidID, "invalid listing id")
		return
	}
	l, err := s.channels.GetListing(r.Context(), id)
	if err != nil {
		if errors.Is(err, channel.ErrNotFound) {
			WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "listing not found")
			return
		}
		WriteError(w, r, err)
		return
	}
	if l.ImageID == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	previous := *l.ImageID
	if err := s.images.SetListingImage(r.Context(), id, nil); err != nil {
		WriteError(w, r, err)
		return
	}
	s.recordImageClear(r, audit.ActionListingImageClear, audit.SubjectListing, id.String(), previous)
	w.WriteHeader(http.StatusNoContent)
}

// --- shared helpers --------------------------------------------------------

// imageIDFromURL pulls {id} from the chi URL pattern as a uuid.
func imageIDFromURL(r *http.Request) (uuid.UUID, bool) {
	raw := chi.URLParam(r, "id")
	if raw == "" {
		return uuid.Nil, false
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, false
	}
	return id, true
}

// acceptImageUpload runs the full upload pipeline: enforce body size,
// pull the "file" form field, validate/decode/resize/re-encode via
// imageio.Process, and upsert. On any failure it writes the
// appropriate response and returns ok=false; the caller short-circuits.
//
// Multipart bodies are bounded by http.MaxBytesReader (one byte over
// the imageio cap) so a hostile client can't tie up bin/api by
// streaming an infinitely-long form.
func (s *Server) acceptImageUpload(w http.ResponseWriter, r *http.Request, maxEdge int) (domimage.Image, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, int64(imageio.MaxUploadBytes)+1024)
	if err := r.ParseMultipartForm(int64(imageio.MaxUploadBytes) + 1024); err != nil {
		if isBodyTooLarge(err) {
			WriteSimpleError(w, r, http.StatusRequestEntityTooLarge, CodeUnprocessableEntity,
				fmt.Sprintf("image exceeds %d bytes", imageio.MaxUploadBytes))
			return domimage.Image{}, false
		}
		WriteSimpleError(w, r, http.StatusBadRequest, CodeInvalidRequest, "invalid multipart body")
		return domimage.Image{}, false
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeInvalidRequest, `missing "file" form part`)
		return domimage.Image{}, false
	}
	defer file.Close()

	result, err := imageio.Process(file, maxEdge)
	if err != nil {
		switch {
		case errors.Is(err, imageio.ErrTooLarge):
			WriteSimpleError(w, r, http.StatusRequestEntityTooLarge, CodeUnprocessableEntity,
				fmt.Sprintf("image exceeds %d bytes", imageio.MaxUploadBytes))
		case errors.Is(err, imageio.ErrUnsupportedMIME):
			WriteSimpleError(w, r, http.StatusUnsupportedMediaType, CodeUnprocessableEntity,
				"unsupported image type; use PNG, JPEG, GIF, or WebP")
		case errors.Is(err, imageio.ErrDecode):
			WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
				"could not decode image; file is corrupt or not a real image")
		default:
			WriteError(w, r, err)
		}
		return domimage.Image{}, false
	}

	var createdBy *uuid.UUID
	if u, ok := userFromContext(r.Context()); ok {
		id := u.ID
		createdBy = &id
	}
	img, err := s.images.Upsert(r.Context(), domimage.NewInput{
		MIME:      result.MIME,
		Bytes:     result.Bytes,
		SizeBytes: result.Size(),
		Width:     result.Width,
		Height:    result.Height,
		SHA256:    result.SHA256[:],
		CreatedBy: createdBy,
	})
	if err != nil {
		WriteError(w, r, err)
		return domimage.Image{}, false
	}
	return img, true
}

func isBodyTooLarge(err error) bool {
	var maxBytesErr *http.MaxBytesError
	return errors.As(err, &maxBytesErr) || strings.Contains(err.Error(), "http: request body too large")
}

// matchesIfNoneMatch is a lenient implementation of the RFC 7232
// conditional-GET semantics — enough for our content-addressed
// images. We treat both weak and strong forms as equivalent because
// the underlying bytes are identical (the etag is the image id).
func matchesIfNoneMatch(header, want string) bool {
	if header == "" {
		return false
	}
	for _, raw := range strings.Split(header, ",") {
		raw = strings.TrimSpace(raw)
		raw = strings.TrimPrefix(raw, "W/")
		if raw == want || raw == "*" {
			return true
		}
	}
	return false
}

// --- response shape --------------------------------------------------------

// ImageUploadResponse is the JSON returned by a successful upload.
// Lives here (rather than in dto/) because the only producer is this
// file and no other handler reads it back.
type ImageUploadResponse struct {
	ID        uuid.UUID `json:"id"`
	URL       string    `json:"url"`
	MIME      string    `json:"mime"`
	SizeBytes int       `json:"size_bytes"`
	Width     int       `json:"width"`
	Height    int       `json:"height"`
}

func imageResponseDTO(img domimage.Image) ImageUploadResponse {
	return ImageUploadResponse{
		ID:        img.ID,
		URL:       imagePathPrefix + img.ID.String(),
		MIME:      img.MIME,
		SizeBytes: img.SizeBytes,
		Width:     img.Width,
		Height:    img.Height,
	}
}

// --- audit helpers ---------------------------------------------------------

func (s *Server) recordImageEvent(r *http.Request, action string, subjectType audit.SubjectType, subjectID string, img domimage.Image, extra map[string]any) {
	if s.auditSvc == nil {
		return
	}
	actorID, actorEmail, impMD := auditActor(r.Context())
	md := map[string]any{
		"image_id":   img.ID.String(),
		"mime":       img.MIME,
		"size_bytes": img.SizeBytes,
		"width":      img.Width,
		"height":     img.Height,
		"sha256":     hex.EncodeToString(img.SHA256),
	}
	for k, v := range extra {
		md[k] = v
	}
	s.auditSvc.Record(r.Context(), audit.Input{
		ActorID:    actorID,
		ActorEmail: actorEmail,
		Action:     action,
		Subject:    audit.Subject{Type: subjectType, ID: subjectID},
		Severity:   audit.SeverityInfo,
		Metadata:   mergeImpersonationMD(md, impMD),
	})
}

func (s *Server) recordImageClear(r *http.Request, action string, subjectType audit.SubjectType, subjectID string, previousImageID uuid.UUID) {
	if s.auditSvc == nil {
		return
	}
	actorID, actorEmail, impMD := auditActor(r.Context())
	md := map[string]any{
		"previous_image_id": previousImageID.String(),
	}
	s.auditSvc.Record(r.Context(), audit.Input{
		ActorID:    actorID,
		ActorEmail: actorEmail,
		Action:     action,
		Subject:    audit.Subject{Type: subjectType, ID: subjectID},
		Severity:   audit.SeverityInfo,
		Metadata:   mergeImpersonationMD(md, impMD),
	})
}

func (s *Server) recordBrandingLogoClear(r *http.Request, previousURL string) {
	if s.auditSvc == nil {
		return
	}
	actorID, actorEmail, impMD := auditActor(r.Context())
	md := map[string]any{"previous_logo_url": previousURL}
	s.auditSvc.Record(r.Context(), audit.Input{
		ActorID:    actorID,
		ActorEmail: actorEmail,
		Action:     audit.ActionBrandingLogoClear,
		Subject:    audit.Subject{Type: audit.SubjectSystem, ID: "system"},
		Severity:   audit.SeverityInfo,
		Metadata:   mergeImpersonationMD(md, impMD),
	})
}
