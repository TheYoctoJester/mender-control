package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/channel"
	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
	"github.com/TheYoctoJester/mender-control/internal/domain/release"
)

// --- Listings ---------------------------------------------------------------
//
// /api/v1/listings is the per-release wrapper surface (was
// /api/v1/listings (was /api/v1/catalog-releases before slice 8.1). Each row
// pairs a Mender release with admin display metadata. Channels (the
// named admin-curated containers that hold listings) live in a
// separate API below.

// GET /api/v1/listings (admin)
func (s *Server) handleListListings(w http.ResponseWriter, r *http.Request) {
	filter, ok := parseListingFilter(w, r)
	if !ok {
		return
	}
	page, err := s.channels.ListListings(r.Context(), filter)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, dto.ListListingsResponse{
		Items:      listingResponseList(page.Items),
		NextCursor: page.NextCursor,
		Total:      page.Total,
	})
}

// GET /api/v1/me/listings (any authenticated user)
//
// Returns listings the caller can deploy: reachable through any
// channel they're subscribed to (and the channel is visible) AND
// compatible with at least one of the caller's actively-owned
// device_types.
func (s *Server) handleListMyListings(w http.ResponseWriter, r *http.Request) {
	actor, ok := userFromContext(r.Context())
	if !ok {
		WriteSimpleError(w, r, http.StatusUnauthorized, CodeUnauthenticated, "")
		return
	}
	filter, ok := parseListingFilter(w, r)
	if !ok {
		return
	}
	page, err := s.channels.ListListingsForEndUser(r.Context(), actor.ID, filter)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, dto.ListListingsResponse{
		Items:      listingResponseList(page.Items),
		NextCursor: page.NextCursor,
		Total:      page.Total,
	})
}

// GET /api/v1/me/channels (any authenticated user)
//
// Returns the visible channels the caller is subscribed to, each
// with the listings reachable through it (already filtered by
// the caller's actively-owned device types). Pairs with
// /api/v1/me/listings — the latter is the flat list, this is the
// channel-grouped view (slice-8.1 grumpy-review finding #7).
func (s *Server) handleListMyChannels(w http.ResponseWriter, r *http.Request) {
	actor, ok := userFromContext(r.Context())
	if !ok {
		WriteSimpleError(w, r, http.StatusUnauthorized, CodeUnauthenticated, "")
		return
	}
	channels, err := s.channels.ListChannelsForEndUser(r.Context(), actor.ID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	items := make([]dto.MyChannelItem, 0, len(channels))
	for _, c := range channels {
		listings, err := s.channels.ListChannelListingsForEndUser(r.Context(), actor.ID, c.ID)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		items = append(items, dto.MyChannelItem{
			Channel:  channelResponse(c),
			Listings: listingResponseList(listings),
		})
	}
	writeJSON(w, http.StatusOK, dto.ListMyChannelsResponse{Items: items})
}

// GET /api/v1/listings/{id} (admin)
func (s *Server) handleGetListing(w http.ResponseWriter, r *http.Request) {
	id, ok := parseChannelID(w, r)
	if !ok {
		return
	}
	l, err := s.channels.GetListing(r.Context(), id)
	if err != nil {
		writeChannelError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listingResponse(l))
}

// POST /api/v1/listings (admin)
func (s *Server) handleCreateListing(w http.ResponseWriter, r *http.Request) {
	var req dto.CreateListingRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if err := s.validator.Struct(req); err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, err.Error())
		return
	}

	// Strict validation against the Mender releases cache (slice
	// 7.5). Refuse names the worker hasn't seen.
	if s.releases != nil {
		if _, err := s.releases.Get(r.Context(), req.MenderReleaseName); err != nil {
			if errors.Is(err, release.ErrNotFound) {
				WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
					"mender_release_name: not found in the synced Mender releases cache; "+
						"verify the spelling or run a sync from the Mender releases page")
				return
			}
			WriteError(w, r, err)
			return
		}
	}

	l := channel.Listing{
		Name:              req.Name,
		MenderReleaseName: req.MenderReleaseName,
		Description:       req.Description,
		Changelog:         req.Changelog,
		DeviceTypes:       req.DeviceTypes,
	}
	created, err := s.channels.CreateListing(r.Context(), l)
	if err != nil {
		if errors.Is(err, channel.ErrAlreadyExists) {
			WriteSimpleError(w, r, http.StatusConflict, CodeConflict,
				"a listing already exists for this mender_release_name")
			return
		}
		WriteError(w, r, err)
		return
	}
	s.recordChannelEvent(r, "listing.create", created.ID, created.MenderReleaseName)
	writeJSON(w, http.StatusCreated, listingResponse(created))
}

// PATCH /api/v1/listings/{id} (admin)
func (s *Server) handleUpdateListing(w http.ResponseWriter, r *http.Request) {
	id, ok := parseChannelID(w, r)
	if !ok {
		return
	}
	var req dto.UpdateListingRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if err := s.validator.Struct(req); err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, err.Error())
		return
	}
	current, err := s.channels.GetListing(r.Context(), id)
	if err != nil {
		writeChannelError(w, r, err)
		return
	}
	if req.Name != nil {
		current.Name = *req.Name
	}
	if req.Description != nil {
		current.Description = *req.Description
	}
	if req.Changelog != nil {
		current.Changelog = *req.Changelog
	}
	if req.DeviceTypes != nil {
		current.DeviceTypes = *req.DeviceTypes
	}
	updated, err := s.channels.UpdateListing(r.Context(), current)
	if err != nil {
		writeChannelError(w, r, err)
		return
	}
	s.recordChannelEvent(r, "listing.update", updated.ID, updated.MenderReleaseName)
	writeJSON(w, http.StatusOK, listingResponse(updated))
}

// DELETE /api/v1/listings/{id} (admin)
func (s *Server) handleDeleteListing(w http.ResponseWriter, r *http.Request) {
	id, ok := parseChannelID(w, r)
	if !ok {
		return
	}
	prev, err := s.channels.GetListing(r.Context(), id)
	if err != nil {
		writeChannelError(w, r, err)
		return
	}
	if err := s.channels.DeleteListing(r.Context(), id); err != nil {
		writeChannelError(w, r, err)
		return
	}
	s.recordChannelEvent(r, "listing.delete", prev.ID, prev.MenderReleaseName)
	w.WriteHeader(http.StatusNoContent)
}

// --- Channels ---------------------------------------------------------------

// GET /api/v1/channels (admin)
func (s *Server) handleListChannels(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := channel.ChannelListFilter{Search: q.Get("q")}
	if v := q.Get("page_size"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed,
				"page_size: must be an integer")
			return
		}
		filter.PageSize = n
	}
	rows, err := s.channels.ListChannels(r.Context(), filter)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	out := make([]dto.ChannelResponse, 0, len(rows))
	for _, c := range rows {
		out = append(out, channelResponse(c))
	}
	writeJSON(w, http.StatusOK, dto.ListChannelsResponse{Items: out})
}

// POST /api/v1/channels (admin)
func (s *Server) handleCreateChannel(w http.ResponseWriter, r *http.Request) {
	var req dto.CreateChannelRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if err := s.validator.Struct(req); err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, err.Error())
		return
	}
	created, err := s.channels.CreateChannel(r.Context(), channel.Channel{
		Name:        req.Name,
		Description: req.Description,
		Visible:     req.Visible,
	})
	if err != nil {
		if errors.Is(err, channel.ErrAlreadyExists) {
			WriteSimpleError(w, r, http.StatusConflict, CodeConflict,
				"a channel already exists with that name")
			return
		}
		WriteError(w, r, err)
		return
	}
	s.recordChannelEvent(r, "channel.create", created.ID, created.Name)
	writeJSON(w, http.StatusCreated, channelResponse(created))
}

// GET /api/v1/channels/{id} (admin)
//
// Returns the channel with its listings and subscribers — the
// detail-page hot path.
func (s *Server) handleGetChannel(w http.ResponseWriter, r *http.Request) {
	id, ok := parseChannelID(w, r)
	if !ok {
		return
	}
	c, err := s.channels.GetChannel(r.Context(), id)
	if err != nil {
		writeChannelError(w, r, err)
		return
	}
	listings, err := s.channels.ListChannelListings(r.Context(), id)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	subscribers, err := s.channels.ListSubscribers(r.Context(), id)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	subs := make([]dto.ChannelSubscriberItem, 0, len(subscribers))
	for _, sub := range subscribers {
		subs = append(subs, dto.ChannelSubscriberItem{
			UserID:       sub.UserID,
			Email:        sub.Email,
			DisplayName:  sub.DisplayName,
			Role:         sub.Role,
			SubscribedAt: sub.SubscribedAt,
		})
	}
	orgSubs, err := s.channels.ListOrgSubscribers(r.Context(), id)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	orgItems := make([]dto.ChannelOrgSubscriberItem, 0, len(orgSubs))
	for _, sub := range orgSubs {
		orgItems = append(orgItems, dto.ChannelOrgSubscriberItem{
			OrganizationID: sub.OrganizationID,
			Name:           sub.Name,
			Description:    sub.Description,
			SubscribedAt:   sub.SubscribedAt,
		})
	}
	writeJSON(w, http.StatusOK, dto.ChannelDetailResponse{
		Channel:        channelResponse(c),
		Listings:       listingResponseList(listings),
		Subscribers:    subs,
		OrgSubscribers: orgItems,
	})
}

// PATCH /api/v1/channels/{id} (admin)
func (s *Server) handleUpdateChannel(w http.ResponseWriter, r *http.Request) {
	id, ok := parseChannelID(w, r)
	if !ok {
		return
	}
	var req dto.UpdateChannelRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if err := s.validator.Struct(req); err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, err.Error())
		return
	}
	current, err := s.channels.GetChannel(r.Context(), id)
	if err != nil {
		writeChannelError(w, r, err)
		return
	}
	if req.Name != nil {
		current.Name = *req.Name
	}
	if req.Description != nil {
		current.Description = *req.Description
	}
	if req.Visible != nil {
		current.Visible = *req.Visible
	}
	updated, err := s.channels.UpdateChannel(r.Context(), current)
	if err != nil {
		writeChannelError(w, r, err)
		return
	}
	s.recordChannelEvent(r, "channel.update", updated.ID, updated.Name)
	writeJSON(w, http.StatusOK, channelResponse(updated))
}

// DELETE /api/v1/channels/{id} (admin)
func (s *Server) handleDeleteChannel(w http.ResponseWriter, r *http.Request) {
	id, ok := parseChannelID(w, r)
	if !ok {
		return
	}
	prev, err := s.channels.GetChannel(r.Context(), id)
	if err != nil {
		writeChannelError(w, r, err)
		return
	}
	if err := s.channels.DeleteChannel(r.Context(), id); err != nil {
		writeChannelError(w, r, err)
		return
	}
	s.recordChannelEvent(r, "channel.delete", prev.ID, prev.Name)
	w.WriteHeader(http.StatusNoContent)
}

// --- Channel ↔ Listing -----------------------------------------------------

// POST /api/v1/channels/{id}/listings/{listing_id} (admin)
func (s *Server) handleAttachListing(w http.ResponseWriter, r *http.Request) {
	chID, ok := parseChannelID(w, r)
	if !ok {
		return
	}
	listingID, err := uuid.Parse(chi.URLParam(r, "listing_id"))
	if err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeInvalidID, "listing_id: must be a UUID")
		return
	}
	if _, err := s.channels.GetChannel(r.Context(), chID); err != nil {
		writeChannelError(w, r, err)
		return
	}
	if _, err := s.channels.GetListing(r.Context(), listingID); err != nil {
		writeChannelError(w, r, err)
		return
	}
	actor, _ := userFromContext(r.Context())
	addedBy := actor.ID
	if err := s.channels.AttachListing(r.Context(), chID, listingID, &addedBy); err != nil {
		WriteError(w, r, err)
		return
	}
	s.recordChannelEvent(r, "channel.listing.attach", chID, listingID.String())
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/v1/channels/{id}/listings/{listing_id} (admin)
func (s *Server) handleDetachListing(w http.ResponseWriter, r *http.Request) {
	chID, ok := parseChannelID(w, r)
	if !ok {
		return
	}
	listingID, err := uuid.Parse(chi.URLParam(r, "listing_id"))
	if err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeInvalidID, "listing_id: must be a UUID")
		return
	}
	if err := s.channels.DetachListing(r.Context(), chID, listingID); err != nil {
		if errors.Is(err, channel.ErrNotAttached) {
			WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound,
				"listing is not attached to this channel")
			return
		}
		WriteError(w, r, err)
		return
	}
	s.recordChannelEvent(r, "channel.listing.detach", chID, listingID.String())
	w.WriteHeader(http.StatusNoContent)
}

// --- Subscriptions ----------------------------------------------------------

// POST /api/v1/channels/{id}/subscribers/{user_id} (admin)
func (s *Server) handleAddChannelSubscriber(w http.ResponseWriter, r *http.Request) {
	chID, ok := parseChannelID(w, r)
	if !ok {
		return
	}
	userID, err := uuid.Parse(chi.URLParam(r, "user_id"))
	if err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeInvalidID, "user_id: must be a UUID")
		return
	}
	if _, err := s.channels.GetChannel(r.Context(), chID); err != nil {
		writeChannelError(w, r, err)
		return
	}
	if _, err := s.users.Get(r.Context(), userID); err != nil {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "user not found")
		return
	}
	actor, _ := userFromContext(r.Context())
	by := actor.ID
	if err := s.channels.AddSubscriber(r.Context(), chID, userID, &by); err != nil {
		WriteError(w, r, err)
		return
	}
	s.recordChannelEvent(r, "channel.subscriber.add", chID, userID.String())
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/v1/channels/{id}/subscribers/{user_id} (admin)
func (s *Server) handleRemoveChannelSubscriber(w http.ResponseWriter, r *http.Request) {
	chID, ok := parseChannelID(w, r)
	if !ok {
		return
	}
	userID, err := uuid.Parse(chi.URLParam(r, "user_id"))
	if err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeInvalidID, "user_id: must be a UUID")
		return
	}
	if err := s.channels.RemoveSubscriber(r.Context(), chID, userID); err != nil {
		if errors.Is(err, channel.ErrNotSubscribed) {
			WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound,
				"user is not a subscriber to this channel")
			return
		}
		WriteError(w, r, err)
		return
	}
	s.recordChannelEvent(r, "channel.subscriber.remove", chID, userID.String())
	w.WriteHeader(http.StatusNoContent)
}

// --- Organization subscriptions ---------------------------------------------

// POST /api/v1/channels/{id}/org-subscribers/{org_id} (admin)
//
// Subscribes the named organization to the channel: every member
// of the org gains visibility (UNIONed with direct user
// subscriptions). Used for "give the whole Acme team access to
// the Beta channel" without subscribing each user individually.
func (s *Server) handleAddChannelOrgSubscriber(w http.ResponseWriter, r *http.Request) {
	chID, ok := parseChannelID(w, r)
	if !ok {
		return
	}
	orgID, err := uuid.Parse(chi.URLParam(r, "org_id"))
	if err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeInvalidID, "org_id: must be a UUID")
		return
	}
	if _, err := s.channels.GetChannel(r.Context(), chID); err != nil {
		writeChannelError(w, r, err)
		return
	}
	if _, err := s.organizations.GetOrganization(r.Context(), orgID); err != nil {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "organization not found")
		return
	}
	actor, _ := userFromContext(r.Context())
	by := actor.ID
	if err := s.channels.AddOrgSubscriber(r.Context(), chID, orgID, &by); err != nil {
		WriteError(w, r, err)
		return
	}
	s.recordChannelEvent(r, "channel.org_subscriber.add", chID, orgID.String())
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/v1/channels/{id}/org-subscribers/{org_id} (admin)
func (s *Server) handleRemoveChannelOrgSubscriber(w http.ResponseWriter, r *http.Request) {
	chID, ok := parseChannelID(w, r)
	if !ok {
		return
	}
	orgID, err := uuid.Parse(chi.URLParam(r, "org_id"))
	if err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeInvalidID, "org_id: must be a UUID")
		return
	}
	if err := s.channels.RemoveOrgSubscriber(r.Context(), chID, orgID); err != nil {
		if errors.Is(err, channel.ErrOrgNotSubscribed) {
			WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound,
				"organization is not a subscriber to this channel")
			return
		}
		WriteError(w, r, err)
		return
	}
	s.recordChannelEvent(r, "channel.org_subscriber.remove", chID, orgID.String())
	w.WriteHeader(http.StatusNoContent)
}

// --- helpers ----------------------------------------------------------------

func parseChannelID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	idStr := chi.URLParam(r, "id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeInvalidID, "id: must be a UUID")
		return uuid.Nil, false
	}
	return id, true
}

func parseListingFilter(w http.ResponseWriter, r *http.Request) (channel.ListingListFilter, bool) {
	q := r.URL.Query()
	filter := channel.ListingListFilter{
		Search: q.Get("q"),
		PageRequest: pagination.PageRequest{
			Cursor:  q.Get("cursor"),
			SortBy:  q.Get("sort_by"),
			SortDir: pagination.Direction(q.Get("sort_dir")),
		},
	}
	if v := q.Get("page_size"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed,
				"page_size: must be an integer")
			return channel.ListingListFilter{}, false
		}
		filter.PageSize = n
	}
	return filter, true
}

func writeChannelError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, channel.ErrNotFound):
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "channel/listing not found")
	case errors.Is(err, channel.ErrAlreadyExists):
		WriteSimpleError(w, r, http.StatusConflict, CodeConflict, "duplicate name or release")
	default:
		WriteError(w, r, err)
	}
}

func listingResponse(l channel.Listing) dto.ListingResponse {
	dt := l.DeviceTypes
	if dt == nil {
		dt = []string{}
	}
	return dto.ListingResponse{
		ID:                l.ID,
		Name:              l.Name,
		MenderReleaseName: l.MenderReleaseName,
		Description:       l.Description,
		Changelog:         l.Changelog,
		DeviceTypes:       dt,
		CreatedAt:         l.CreatedAt,
		UpdatedAt:         l.UpdatedAt,
		ImageURL:          ImageURLFor(l.ImageID),
	}
}

func listingResponseList(rows []channel.Listing) []dto.ListingResponse {
	out := make([]dto.ListingResponse, 0, len(rows))
	for _, l := range rows {
		out = append(out, listingResponse(l))
	}
	return out
}

func channelResponse(c channel.Channel) dto.ChannelResponse {
	return dto.ChannelResponse{
		ID:          c.ID,
		Name:        c.Name,
		Description: c.Description,
		Visible:     c.Visible,
		CreatedAt:   c.CreatedAt,
		UpdatedAt:   c.UpdatedAt,
		ImageURL:    ImageURLFor(c.ImageID),
	}
}

func (s *Server) recordChannelEvent(r *http.Request, action string, subjectID uuid.UUID, label string) {
	if s.auditSvc == nil {
		return
	}
	actorID, actorEmail, impMD := auditActor(r.Context())
	// Action namespace decides subject type. listing.* operates on
	// a Listing; channel.* (including channel.listing.*,
	// channel.subscriber.*, and channel.org_subscriber.*) operates
	// on a Channel — the related listing/user/org id rides in
	// metadata.label.
	subjectType := audit.SubjectChannel
	if strings.HasPrefix(action, "listing.") {
		subjectType = audit.SubjectListing
	}
	md := map[string]any{"label": label}
	s.auditSvc.Record(r.Context(), audit.Input{
		ActorID:    actorID,
		ActorEmail: actorEmail,
		Action:     action,
		Subject:    audit.Subject{Type: subjectType, ID: subjectID.String()},
		Severity:   audit.SeverityInfo,
		Metadata:   mergeImpersonationMD(md, impMD),
	})
}
