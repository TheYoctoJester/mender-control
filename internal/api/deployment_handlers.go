package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/authz"
	"github.com/TheYoctoJester/mender-control/internal/domain/channel"
	"github.com/TheYoctoJester/mender-control/internal/domain/deployment"
	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
	"github.com/TheYoctoJester/mender-control/internal/worker"
)

// POST /api/v1/deployments (any authenticated user)
//
// Creates a Deployment row plus N pending mender_deployments
// chunks (5000 devices/chunk by default), then enqueues one
// MenderChunkCreate job per chunk. End users may target only
// devices they actively own; admins may target any cached device.
// Both ownership scoping and the chunking decision are visible
// here so the handler can return useful 422s without round-trips
// to the worker.
func (s *Server) handleCreateDeployment(w http.ResponseWriter, r *http.Request) {
	var req dto.CreateDeploymentRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if err := s.validator.Struct(req); err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, err.Error())
		return
	}
	actor, ok := userFromContext(r.Context())
	if !ok {
		WriteSimpleError(w, r, http.StatusUnauthorized, CodeUnauthenticated, "")
		return
	}

	// Release must exist. End-user visibility check goes through
	// the channel subscription graph (slice 8): the user must be
	// subscribed to at least one visible channel that contains the
	// listing. Admins can deploy any listing.
	//
	// For regular users, "doesn't exist" and "exists but not visible"
	// collapse to the same 422 invalid-release_id response so a
	// caller can't enumerate listing existence by status code. UUIDs
	// make this near-academic but the principle is consistent with
	// the device-cross-org existence rule (404 either way).
	_, listingErr := s.channels.GetListing(r.Context(), req.ReleaseID)
	switch {
	case errors.Is(listingErr, channel.ErrNotFound):
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"release_id: not found")
		return
	case listingErr != nil:
		WriteError(w, r, listingErr)
		return
	}
	if actor.Role == user.RoleRegular {
		visible, vErr := s.channels.IsListingVisibleToUser(r.Context(), req.ReleaseID, actor.ID)
		if vErr != nil {
			WriteError(w, r, vErr)
			return
		}
		if !visible {
			// Same envelope as channel.ErrNotFound above:
			// existence is not disclosed to a user who cannot
			// reach the listing through their subscription graph.
			WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
				"release_id: not found")
			return
		}
	}

	// Target scoping. Platform admin: any device in the local cache.
	// A regular user may target a device when they own it (the
	// end-user path) OR when they hold device:deploy in the device's
	// organization (the org-operator path). Both are collected up
	// front so a mixed target list only needs one pass.
	if actor.Role == user.RoleRegular {
		ids, ownerErr := s.ownerships.ActiveDeviceIDsForOwner(r.Context(), actor.ID)
		if ownerErr != nil {
			WriteError(w, r, ownerErr)
			return
		}
		owned := map[uuid.UUID]struct{}{}
		for _, id := range ids {
			owned[id] = struct{}{}
		}
		deployOrgs, capErr := s.authz.VisibleOrgIDsForCapability(r.Context(), actor.ID, authz.CapDeviceDeploy)
		if capErr != nil {
			WriteError(w, r, capErr)
			return
		}
		deploySet := map[uuid.UUID]struct{}{}
		for _, o := range deployOrgs {
			deploySet[o] = struct{}{}
		}
		for _, target := range req.DeviceIDs {
			if _, ok := owned[target]; ok {
				continue
			}
			// Not owned: allow only if the device sits in an org where
			// the caller can deploy. Uncategorized or unknown devices
			// are never reachable via the operator path.
			dev, derr := s.devices.Get(r.Context(), target)
			if derr != nil || dev.OrganizationID == nil {
				WriteSimpleError(w, r, http.StatusForbidden, CodeForbidden,
					"you can only target devices you own or can deploy to in your organization")
				return
			}
			if _, ok := deploySet[*dev.OrganizationID]; !ok {
				WriteSimpleError(w, r, http.StatusForbidden, CodeForbidden,
					"you can only target devices you own or can deploy to in your organization")
				return
			}
		}
	}

	chunkSize := req.ChunkSize
	if chunkSize == 0 {
		chunkSize = deployment.DefaultChunkSize
	}
	if len(req.DeviceIDs) > deployment.DefaultMaxDevices {
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"target exceeds the v1 maximum")
		return
	}

	chunks := splitIntoChunks(req.DeviceIDs, chunkSize)
	parent := deployment.Deployment{
		Name:              req.Name,
		InitiatedByUserID: actor.ID,
		ReleaseID:         req.ReleaseID,
		OrganizationID:    s.commonDeviceOrg(r.Context(), req.DeviceIDs),
		TargetDeviceIDs:   req.DeviceIDs,
		Status:            deployment.StatusPending,
		ChunkSize:         chunkSize,
		Statistics:        deployment.AggregatedStatistics{Total: len(req.DeviceIDs)},
	}
	chunkRows := make([]deployment.MenderDeployment, 0, len(chunks))
	for i, ids := range chunks {
		chunkRows = append(chunkRows, deployment.MenderDeployment{
			DeploymentID:   uuid.Nil, // assigned by Create
			ChunkIndex:     i,
			ChunkTotal:     len(chunks),
			DeviceIDs:      ids,
			Status:         "pending",
			CreationStatus: deployment.CreationPending,
			Statistics:     deployment.AggregatedStatistics{Total: len(ids)},
		})
	}

	created, persistedChunks, err := s.deployments.Create(r.Context(), parent, chunkRows)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	// Enqueue one chunk-create job per persisted chunk. If the
	// inserter is missing (test wiring), skip; the integration
	// tests still see the rows.
	if s.workerInserter != nil {
		for _, c := range persistedChunks {
			if err := s.workerInserter.EnqueueChunkCreate(r.Context(), worker.MenderChunkCreateArgs{ChunkID: c.ID}); err != nil {
				s.logger.ErrorContext(r.Context(), "enqueue chunk-create failed",
					"deployment_id", created.ID, "chunk_id", c.ID, "error", err)
			}
		}
	}

	s.recordDeployment(r, "deployment.create", created)
	writeJSON(w, http.StatusCreated, deploymentDetailResponse(created, persistedChunks))
}

// GET /api/v1/deployments (admin)
func (s *Server) handleListDeployments(w http.ResponseWriter, r *http.Request) {
	actor, ok := userFromContext(r.Context())
	if !ok {
		s.write401(w, r)
		return
	}
	filter, ok := parseDeploymentFilter(w, r)
	if !ok {
		return
	}

	// Non-platform callers see only deployments stamped with an org
	// where they hold deployment:read (NULL-org deployments never
	// match). Platform admins see everything, including NULL-org
	// (multi-org) rollouts. Both honour an optional organization_id
	// from the header switcher, mirroring the dashboard.
	selectedOrg, ok := parseOptionalOrgID(w, r)
	if !ok {
		return
	}
	if actor.Role != user.RolePlatformAdmin {
		orgs, err := s.capScopeOrgIDs(r, actor, authz.CapDeploymentRead)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		if len(orgs) == 0 {
			writeJSON(w, http.StatusOK, dto.ListDeploymentsResponse{Items: []dto.DeploymentItem{}})
			return
		}
		if selectedOrg != nil {
			if !containsUUID(orgs, *selectedOrg) {
				s.write403(w, r)
				return
			}
			orgs = []uuid.UUID{*selectedOrg}
		}
		filter.OrganizationIDs = orgs
	} else if selectedOrg != nil {
		filter.OrganizationIDs = []uuid.UUID{*selectedOrg}
	}

	page, err := s.deployments.List(r.Context(), filter)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, dto.ListDeploymentsResponse{
		Items:      deploymentsToItems(page.Items),
		NextCursor: page.NextCursor,
		Total:      page.Total,
	})
}

// parseOptionalOrgID reads an optional ?organization_id=<uuid> query
// param. Returns (nil, true) when absent, (id, true) when a valid UUID,
// and (nil, false) after writing a 400 for a malformed value.
func parseOptionalOrgID(w http.ResponseWriter, r *http.Request) (*uuid.UUID, bool) {
	v := r.URL.Query().Get("organization_id")
	if v == "" {
		return nil, true
	}
	id, err := uuid.Parse(v)
	if err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, "organization_id: must be a UUID")
		return nil, false
	}
	return &id, true
}

// commonDeviceOrg returns the single organization shared by every
// target device, or nil when the targets span multiple orgs, include an
// uncategorized/unknown device, or the list is empty. Used to stamp a
// deployment's organization_id for org-scoped listing and abort gating.
func (s *Server) commonDeviceOrg(ctx context.Context, deviceIDs []uuid.UUID) *uuid.UUID {
	var common *uuid.UUID
	for _, id := range deviceIDs {
		d, err := s.devices.Get(ctx, id)
		if err != nil || d.OrganizationID == nil {
			return nil
		}
		if common == nil {
			common = d.OrganizationID
		} else if *common != *d.OrganizationID {
			return nil
		}
	}
	return common
}

// GET /api/v1/me/devices/{id}/deployments (any auth)
//
// Returns deployments that have targeted the specified device.
// End users may only ask about devices they actively own;
// unowned ids 404 to avoid leaking existence.
func (s *Server) handleListMyDeviceDeployments(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	deviceID, err := uuid.Parse(idStr)
	if err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeInvalidID, "id: must be a UUID")
		return
	}
	actor, ok := userFromContext(r.Context())
	if !ok {
		WriteSimpleError(w, r, http.StatusUnauthorized, CodeUnauthenticated, "")
		return
	}
	owned, err := s.ownerships.ActiveDeviceIDsForOwner(r.Context(), actor.ID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	hasIt := false
	for _, id := range owned {
		if id == deviceID {
			hasIt = true
			break
		}
	}
	if !hasIt {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "device not found")
		return
	}
	rows, err := s.deployments.ListForDevice(r.Context(), deviceID, 100)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, dto.ListDeploymentsResponse{
		Items: deploymentsToItems(rows),
	})
}

// GET /api/v1/me/deployments (any auth)
func (s *Server) handleListMyDeployments(w http.ResponseWriter, r *http.Request) {
	actor, ok := userFromContext(r.Context())
	if !ok {
		WriteSimpleError(w, r, http.StatusUnauthorized, CodeUnauthenticated, "")
		return
	}
	filter, ok := parseDeploymentFilter(w, r)
	if !ok {
		return
	}
	page, err := s.deployments.ListForUser(r.Context(), actor.ID, filter)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, dto.ListDeploymentsResponse{
		Items:      deploymentsToItems(page.Items),
		NextCursor: page.NextCursor,
		Total:      page.Total,
	})
}

// GET /api/v1/deployments/{id}
//
// Auth-aware: end users can fetch only their own deployments;
// admins can fetch any. We mount this in the AuthRequired group
// (not PlatformAdminOnly) because end users need read access to their own.
func (s *Server) handleGetDeployment(w http.ResponseWriter, r *http.Request) {
	id, ok := parseDeploymentID(w, r)
	if !ok {
		return
	}
	actor, ok := userFromContext(r.Context())
	if !ok {
		WriteSimpleError(w, r, http.StatusUnauthorized, CodeUnauthenticated, "")
		return
	}
	dep, err := s.deployments.Get(r.Context(), id)
	if err != nil {
		if errors.Is(err, deployment.ErrNotFound) {
			WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "deployment not found")
			return
		}
		WriteError(w, r, err)
		return
	}
	if actor.Role == user.RoleRegular && dep.InitiatedByUserID != actor.ID {
		// Not the initiator: visible only if the caller can read
		// deployments in the deployment's org. Otherwise 404 (don't
		// leak existence).
		allowed, capErr := s.actorHasCapAt(r.Context(), actor, dep.OrganizationID, authz.CapDeploymentRead)
		if capErr != nil {
			WriteError(w, r, capErr)
			return
		}
		if !allowed {
			WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "deployment not found")
			return
		}
	}
	chunks, err := s.deployments.ListChunks(r.Context(), dep.ID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, deploymentDetailResponse(dep, chunks))
}

// POST /api/v1/deployments/{id}/abort
//
// Admins can abort any deployment; end users can abort only ones
// they initiated. Marks the parent row aborted, then enqueues a
// deployment_abort worker job that fans out abort calls to each
// chunk's Mender deployment.
func (s *Server) handleAbortDeployment(w http.ResponseWriter, r *http.Request) {
	id, ok := parseDeploymentID(w, r)
	if !ok {
		return
	}
	actor, ok := userFromContext(r.Context())
	if !ok {
		WriteSimpleError(w, r, http.StatusUnauthorized, CodeUnauthenticated, "")
		return
	}
	dep, err := s.deployments.Get(r.Context(), id)
	if err != nil {
		if errors.Is(err, deployment.ErrNotFound) {
			WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "deployment not found")
			return
		}
		WriteError(w, r, err)
		return
	}
	// Platform admins abort anything. A regular user may abort a
	// deployment they initiated, OR one stamped with an org where they
	// hold deployment:abort. Anything else is a 404 (don't disclose
	// deployments the caller can't act on).
	if actor.Role == user.RoleRegular && dep.InitiatedByUserID != actor.ID {
		allowed, capErr := s.actorHasCapAt(r.Context(), actor, dep.OrganizationID, authz.CapDeploymentAbort)
		if capErr != nil {
			WriteError(w, r, capErr)
			return
		}
		if !allowed {
			WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "deployment not found")
			return
		}
	}
	if dep.Status.Terminal() {
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"deployment is already terminal")
		return
	}

	if err := s.deployments.Abort(r.Context(), dep.ID, actor.ID); err != nil {
		WriteError(w, r, err)
		return
	}

	if s.workerInserter != nil {
		if err := s.workerInserter.EnqueueDeploymentAbort(r.Context(), worker.DeploymentAbortArgs{DeploymentID: dep.ID}); err != nil {
			s.logger.ErrorContext(r.Context(), "enqueue deployment_abort failed",
				"deployment_id", dep.ID, "error", err)
		}
	}

	// Reload to get the post-Abort row state for the audit metadata.
	if updated, err := s.deployments.Get(r.Context(), dep.ID); err == nil {
		dep = updated
	}
	s.recordDeployment(r, "deployment.abort", dep)

	w.WriteHeader(http.StatusNoContent)
}

// --- helpers ---------------------------------------------------------------

func parseDeploymentID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	idStr := chi.URLParam(r, "id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeInvalidID, "id: must be a UUID")
		return uuid.Nil, false
	}
	return id, true
}

func parseDeploymentFilter(w http.ResponseWriter, r *http.Request) (deployment.ListFilter, bool) {
	q := r.URL.Query()
	filter := deployment.ListFilter{
		PageRequest: pagination.PageRequest{
			Cursor:  q.Get("cursor"),
			SortBy:  q.Get("sort_by"),
			SortDir: pagination.Direction(q.Get("sort_dir")),
		},
	}
	if v := q.Get("status"); v != "" {
		st := deployment.Status(v)
		if !st.Valid() {
			WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed,
				"status: must be a valid deployment status")
			return deployment.ListFilter{}, false
		}
		filter.Status = &st
	}
	if v := q.Get("page_size"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed,
				"page_size: must be an integer")
			return deployment.ListFilter{}, false
		}
		filter.PageSize = n
	}
	return filter, true
}

func splitIntoChunks(ids []uuid.UUID, chunkSize int) [][]uuid.UUID {
	if chunkSize <= 0 {
		chunkSize = deployment.DefaultChunkSize
	}
	out := make([][]uuid.UUID, 0, (len(ids)+chunkSize-1)/chunkSize)
	for i := 0; i < len(ids); i += chunkSize {
		end := i + chunkSize
		if end > len(ids) {
			end = len(ids)
		}
		// Slice the underlying array; the caller's slice isn't
		// modified and we don't outlive it.
		out = append(out, ids[i:end])
	}
	return out
}

func deploymentItem(d deployment.Deployment) dto.DeploymentItem {
	return dto.DeploymentItem{
		ID:                d.ID,
		Name:              d.Name,
		InitiatedByUserID: d.InitiatedByUserID,
		ReleaseID:         d.ReleaseID,
		OrganizationID:    d.OrganizationID,
		Status:            string(d.Status),
		ChunkSize:         d.ChunkSize,
		DeviceCount:       len(d.TargetDeviceIDs),
		Statistics:        statsToDTO(d.Statistics),
		StartedAt:         d.StartedAt,
		FinishedAt:        d.FinishedAt,
		AbortedAt:         d.AbortedAt,
		AbortedBy:         d.AbortedBy,
		CreatedAt:         d.CreatedAt,
		UpdatedAt:         d.UpdatedAt,
	}
}

func deploymentsToItems(rows []deployment.Deployment) []dto.DeploymentItem {
	out := make([]dto.DeploymentItem, 0, len(rows))
	for _, d := range rows {
		out = append(out, deploymentItem(d))
	}
	return out
}

func deploymentDetailResponse(d deployment.Deployment, chunks []deployment.MenderDeployment) dto.DeploymentDetailResponse {
	out := dto.DeploymentDetailResponse{
		Deployment: deploymentItem(d),
		Chunks:     make([]dto.DeploymentChunkItem, 0, len(chunks)),
	}
	for _, c := range chunks {
		out.Chunks = append(out.Chunks, dto.DeploymentChunkItem{
			ID:                 c.ID,
			ChunkIndex:         c.ChunkIndex,
			ChunkTotal:         c.ChunkTotal,
			MenderDeploymentID: c.MenderDeploymentID,
			DeviceIDs:          c.DeviceIDs,
			Status:             c.Status,
			CreationStatus:     string(c.CreationStatus),
			CreationError:      c.CreationError,
			Statistics:         statsToDTO(c.Statistics),
			LastPolledAt:       c.LastPolledAt,
			NextPollAt:         c.NextPollAt,
		})
	}
	return out
}

func statsToDTO(s deployment.AggregatedStatistics) dto.DeploymentStatistics {
	return dto.DeploymentStatistics{
		Total:            s.Total,
		Pending:          s.Pending,
		Downloading:      s.Downloading,
		Installing:       s.Installing,
		Rebooting:        s.Rebooting,
		Success:          s.Success,
		Failed:           s.Failed,
		NoArtifact:       s.NoArtifact,
		AlreadyInstalled: s.AlreadyInstalled,
		Aborted:          s.Aborted,
		Decommissioned:   s.Decommissioned,
	}
}

func (s *Server) recordDeployment(r *http.Request, action string, d deployment.Deployment) {
	if s.auditSvc == nil {
		return
	}
	actorID, actorEmail, impMD := auditActor(r.Context())
	md := map[string]any{
		"deployment_name": d.Name,
		"release_id":      d.ReleaseID,
		"device_count":    len(d.TargetDeviceIDs),
	}
	s.auditSvc.Record(r.Context(), audit.Input{
		ActorID:        actorID,
		ActorEmail:     actorEmail,
		Action:         action,
		Subject:        audit.Subject{Type: audit.SubjectDeployment, ID: d.ID.String()},
		Severity:       audit.SeverityInfo,
		Metadata:       mergeImpersonationMD(md, impMD),
		OrganizationID: d.OrganizationID,
	})
}
