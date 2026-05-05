package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/channel"
	"github.com/TheYoctoJester/mender-control/internal/domain/device"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
	"github.com/TheYoctoJester/mender-control/internal/mender"
)

// GET /api/v1/listings/{id}/artifact?device_type=X (platform admin)
//
// Mints a short-lived signed URL that an admin can hand to a
// browser to download the .mender artifact for the listing's
// release on the requested device_type. The user is expected to
// run `mender install <file>` locally — Mender Client standalone
// mode. The actual managed-deployment flow is unchanged.
//
// Auth: PlatformAdminOnly via the route mount, mirroring the
// rest of the /listings/{id} surface.
func (s *Server) handleAdminListingArtifact(w http.ResponseWriter, r *http.Request) {
	id, ok := parseChannelID(w, r)
	if !ok {
		return
	}
	deviceType := strings.TrimSpace(r.URL.Query().Get("device_type"))
	if deviceType == "" {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed,
			"device_type: query parameter is required")
		return
	}
	listing, err := s.channels.GetListing(r.Context(), id)
	if err != nil {
		writeChannelError(w, r, err)
		return
	}
	if !listingTargetsDeviceType(listing, deviceType) {
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"device_type is not in the listing's device_types")
		return
	}
	s.respondListingArtifact(w, r, listing, deviceType)
}

// GET /api/v1/me/listings/{id}/artifact?device_type=X (any authenticated user)
//
// End-user variant. Same response shape as the admin path; visibility
// gated by IsListingVisibleToUser plus a check that device_type is
// one of the user's actively-owned device types.
func (s *Server) handleMyListingArtifact(w http.ResponseWriter, r *http.Request) {
	id, ok := parseChannelID(w, r)
	if !ok {
		return
	}
	actor, ok := userFromContext(r.Context())
	if !ok {
		s.write401(w, r)
		return
	}
	deviceType := strings.TrimSpace(r.URL.Query().Get("device_type"))
	if deviceType == "" {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed,
			"device_type: query parameter is required")
		return
	}
	listing, err := s.channels.GetListing(r.Context(), id)
	if err != nil {
		writeChannelError(w, r, err)
		return
	}
	if !listingTargetsDeviceType(listing, deviceType) {
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"device_type is not in the listing's device_types")
		return
	}

	// Visibility through the channel/subscription graph.
	if actor.Role == user.RoleRegular {
		visible, vErr := s.channels.IsListingVisibleToUser(r.Context(), id, actor.ID)
		if vErr != nil {
			WriteError(w, r, vErr)
			return
		}
		if !visible {
			WriteSimpleError(w, r, http.StatusForbidden, CodeForbidden,
				"listing is not available through any channel you're subscribed to")
			return
		}
	}

	// device_type must match one of the caller's actively-owned
	// devices' types. Otherwise an end user could download artifacts
	// for hardware they don't own — defensible as "they shouldn't
	// have a use for it" rather than a security threat (artifacts
	// aren't secret), but it keeps the surface honest.
	if actor.Role == user.RoleRegular {
		owned, ownedErr := s.ownedDeviceTypes(r.Context(), actor.ID)
		if ownedErr != nil {
			WriteError(w, r, ownedErr)
			return
		}
		if _, ok := owned[deviceType]; !ok {
			WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
				"device_type does not match any of your owned devices")
			return
		}
	}

	s.respondListingArtifact(w, r, listing, deviceType)
}

func (s *Server) respondListingArtifact(w http.ResponseWriter, r *http.Request, l channel.Listing, deviceType string) {
	if s.menderArtifacts == nil {
		WriteSimpleError(w, r, http.StatusServiceUnavailable, CodeUnprocessableEntity,
			"Mender artifact client not configured")
		return
	}
	artifacts, err := s.menderArtifacts.ListReleaseArtifacts(r.Context(), l.MenderReleaseName)
	if err != nil {
		s.writeMenderArtifactError(w, r, err)
		return
	}
	matching := matchArtifactByDeviceType(artifacts, deviceType)
	switch len(matching) {
	case 0:
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"no artifact in the release matches the requested device_type")
		return
	case 1:
		// expected
	default:
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"release has multiple artifacts for this device_type; this configuration is not supported")
		return
	}
	chosen := matching[0]
	dl, err := s.menderArtifacts.GetArtifactDownload(r.Context(), chosen.ID)
	if err != nil {
		s.writeMenderArtifactError(w, r, err)
		return
	}

	s.recordArtifactDownload(r, l, chosen, deviceType, dl)

	writeJSON(w, http.StatusOK, dto.ArtifactDownloadResponse{
		URL:        dl.URL,
		ExpiresAt:  dl.ExpiresAt,
		Filename:   chosen.Name,
		DeviceType: deviceType,
		ArtifactID: chosen.ID,
	})
}

func (s *Server) writeMenderArtifactError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, errMenderNotConfigured) {
		WriteSimpleError(w, r, http.StatusServiceUnavailable, CodeUnprocessableEntity,
			"Mender Server is not configured; bootstrap the PAT on the System config page first")
		return
	}
	WriteError(w, r, err)
}

func listingTargetsDeviceType(l channel.Listing, deviceType string) bool {
	for _, t := range l.DeviceTypes {
		if t == deviceType {
			return true
		}
	}
	// Listings with an empty device_types list are intentionally
	// "applies to anything" — let them pass. The Mender-side
	// per-device-type filter still narrows down the artifact.
	return len(l.DeviceTypes) == 0
}

func matchArtifactByDeviceType(artifacts []mender.ReleaseArtifactSummary, deviceType string) []mender.ReleaseArtifactSummary {
	out := make([]mender.ReleaseArtifactSummary, 0, 1)
	for _, a := range artifacts {
		for _, t := range a.DeviceTypesCompatible {
			if t == deviceType {
				out = append(out, a)
				break
			}
		}
	}
	return out
}

func (s *Server) ownedDeviceTypes(ctx context.Context, userID uuid.UUID) (map[string]struct{}, error) {
	ids, err := s.ownerships.ActiveDeviceIDsForOwner(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		d, getErr := s.devices.Get(ctx, id)
		if getErr != nil {
			if errors.Is(getErr, device.ErrNotFound) {
				continue
			}
			return nil, getErr
		}
		if d.DeviceType != "" {
			out[d.DeviceType] = struct{}{}
		}
	}
	return out, nil
}

func (s *Server) recordArtifactDownload(r *http.Request, l channel.Listing, art mender.ReleaseArtifactSummary, deviceType string, dl mender.ArtifactDownload) {
	if s.auditSvc == nil {
		return
	}
	actorID, actorEmail, impMD := auditActor(r.Context())
	md := map[string]any{
		"artifact_id":         art.ID,
		"artifact_name":       art.Name,
		"device_type":         deviceType,
		"mender_release_name": l.MenderReleaseName,
		"expires_at":          dl.ExpiresAt,
	}
	s.auditSvc.Record(r.Context(), audit.Input{
		ActorID:    actorID,
		ActorEmail: actorEmail,
		Action:     audit.ActionListingArtifactDownload,
		Subject:    audit.Subject{Type: audit.SubjectListing, ID: l.ID.String()},
		Severity:   audit.SeverityInfo,
		Metadata:   mergeImpersonationMD(md, impMD),
	})
}
