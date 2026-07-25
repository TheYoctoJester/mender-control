package api

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/authz"
	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

// MaxAuditDateRange caps how wide a from..to window the read endpoint
// accepts. Per docs/planning/05-api-spec.md §8.1, 90 days is the default.
// Wider queries must be paginated across multiple requests.
const MaxAuditDateRange = 90 * 24 * time.Hour

// GET /api/v1/audit (admin)
func (s *Server) handleListAudit(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	filter := audit.ListFilter{
		Action:      q.Get("action"),
		SubjectType: normalizeAuditSubjectType(q.Get("subject_type")),
		SubjectID:   q.Get("subject_id"),
		PageRequest: pagination.PageRequest{
			Cursor:  q.Get("cursor"),
			SortBy:  "occurred_at", // fixed per §8.1
			SortDir: pagination.Direction(q.Get("sort_dir")),
		},
	}

	if v := q.Get("from"); v != "" {
		t, err := time.Parse(time.RFC3339Nano, v)
		if err != nil {
			WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, "from: must be RFC 3339")
			return
		}
		filter.From = &t
	}
	if v := q.Get("to"); v != "" {
		t, err := time.Parse(time.RFC3339Nano, v)
		if err != nil {
			WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, "to: must be RFC 3339")
			return
		}
		filter.To = &t
	}
	if filter.From != nil && filter.To != nil {
		if filter.To.Before(*filter.From) {
			WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, "to: must not be before from")
			return
		}
		if filter.To.Sub(*filter.From) > MaxAuditDateRange {
			WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed,
				"date range exceeds 90 days; paginate across multiple requests")
			return
		}
	}
	if v := q.Get("actor_id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			WriteSimpleError(w, r, http.StatusBadRequest, CodeInvalidID, "actor_id: must be a UUID")
			return
		}
		filter.ActorID = &id
	}
	if v := q.Get("severity"); v != "" {
		sev := audit.Severity(v)
		if !sev.Valid() {
			WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed,
				"severity: must be 'info', 'warning', or 'error'")
			return
		}
		filter.Severity = &sev
	}
	if v := q.Get("page_size"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, "page_size: must be an integer")
			return
		}
		filter.PageSize = n
	}

	// Scope the feed. Platform admins see everything (including
	// NULL-org platform-level events); a non-platform caller sees only
	// events stamped with an org where they hold audit:read, optionally
	// narrowed to the header switcher's org.
	actor, ok := userFromContext(r.Context())
	if !ok {
		s.write401(w, r)
		return
	}
	selectedOrg, ok := parseOptionalOrgID(w, r)
	if !ok {
		return
	}
	if actor.Role != user.RolePlatformAdmin {
		orgs, scopeErr := s.capScopeOrgIDs(r, actor, authz.CapAuditRead)
		if scopeErr != nil {
			WriteError(w, r, scopeErr)
			return
		}
		if len(orgs) == 0 {
			writeJSON(w, http.StatusOK, dto.ListAuditResponse{Items: []dto.AuditEventItem{}})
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

	page, err := s.auditSvc.List(r.Context(), filter)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	actors, err := s.resolveAuditActors(r, page.Items)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	items := make([]dto.AuditEventItem, 0, len(page.Items))
	for _, e := range page.Items {
		items = append(items, dto.AuditEventItemFromDomain(e, actors[actorKey(e)]))
	}
	writeJSON(w, http.StatusOK, dto.ListAuditResponse{
		Items:      items,
		NextCursor: page.NextCursor,
		Total:      page.Total,
	})
}

// GET /api/v1/me/audit (any authenticated user)
//
// Returns audit events the caller is allowed to see: events
// where they are the actor, OR the subject is a device they
// actively own. The user filters from the admin endpoint
// (action, subject_type, etc.) are not exposed here — the
// end-user feed is intentionally narrow.
func (s *Server) handleListMyAudit(w http.ResponseWriter, r *http.Request) {
	actor, ok := userFromContext(r.Context())
	if !ok {
		WriteSimpleError(w, r, http.StatusUnauthorized, CodeUnauthenticated, "")
		return
	}
	q := r.URL.Query()
	filter := audit.ListFilter{
		PageRequest: pagination.PageRequest{
			Cursor:  q.Get("cursor"),
			SortBy:  "occurred_at",
			SortDir: pagination.Direction(q.Get("sort_dir")),
		},
	}
	if v := q.Get("from"); v != "" {
		t, err := time.Parse(time.RFC3339Nano, v)
		if err != nil {
			WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, "from: must be RFC 3339")
			return
		}
		filter.From = &t
	}
	if v := q.Get("to"); v != "" {
		t, err := time.Parse(time.RFC3339Nano, v)
		if err != nil {
			WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, "to: must be RFC 3339")
			return
		}
		filter.To = &t
	}
	if filter.From != nil && filter.To != nil {
		if filter.To.Before(*filter.From) {
			WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, "to: must not be before from")
			return
		}
		if filter.To.Sub(*filter.From) > MaxAuditDateRange {
			WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed,
				"date range exceeds 90 days; paginate across multiple requests")
			return
		}
	}
	if v := q.Get("page_size"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, "page_size: must be an integer")
			return
		}
		filter.PageSize = n
	}

	page, err := s.auditSvc.ListForEndUser(r.Context(), actor.ID, filter)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	actors, err := s.resolveAuditActors(r, page.Items)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	items := make([]dto.AuditEventItem, 0, len(page.Items))
	for _, e := range page.Items {
		items = append(items, dto.AuditEventItemFromDomain(e, actors[actorKey(e)]))
	}
	writeJSON(w, http.StatusOK, dto.ListAuditResponse{
		Items:      items,
		NextCursor: page.NextCursor,
		Total:      page.Total,
	})
}

// resolveAuditActors returns a map keyed by actor UUID -> AuditActor with
// display name filled from the users table. Events with nil ActorID get nil
// in the output map; deleted/missing users get their denormalized email and
// an empty display name.
func (s *Server) resolveAuditActors(r *http.Request, events []audit.Event) (map[string]*dto.AuditActor, error) {
	out := map[string]*dto.AuditActor{}
	seen := map[uuid.UUID]bool{}
	for _, e := range events {
		if e.ActorID == nil {
			continue
		}
		if seen[*e.ActorID] {
			continue
		}
		seen[*e.ActorID] = true
		u, err := s.users.Get(r.Context(), *e.ActorID)
		if err != nil {
			if errors.Is(err, user.ErrNotFound) {
				// Fall back to the denormalized email from the event.
				out[e.ActorID.String()] = &dto.AuditActor{
					ID:    *e.ActorID,
					Email: e.ActorEmail,
				}
				continue
			}
			return nil, err
		}
		out[e.ActorID.String()] = &dto.AuditActor{
			ID:          u.ID,
			Email:       u.Email,
			DisplayName: u.DisplayName,
		}
	}
	return out, nil
}

func actorKey(e audit.Event) string {
	if e.ActorID == nil {
		return ""
	}
	return e.ActorID.String()
}

// normalizeAuditSubjectType maps SPA-friendly aliases to the
// persisted subject_type values. The slice-8.1 rename kept
// audit_events.subject_type='catalog_entry' for backward
// compatibility (so old rows aren't rewritten); the SPA filter
// dropdown shows "listing" as the human label and now sends
// "listing" as the value, which we translate here. Unknown values
// pass through unchanged so a future legitimate type doesn't get
// silently dropped.
func normalizeAuditSubjectType(v string) audit.SubjectType {
	switch v {
	case "listing":
		return audit.SubjectListing // persists as "catalog_entry"
	default:
		return audit.SubjectType(v)
	}
}
