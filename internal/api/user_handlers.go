package api

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

// GET /api/v1/users (admin)
func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	filter := user.ListFilter{
		Search: q.Get("q"),
		PageRequest: pagination.PageRequest{
			Cursor:  q.Get("cursor"),
			SortBy:  q.Get("sort_by"),
			SortDir: pagination.Direction(q.Get("sort_dir")),
		},
	}
	if v := q.Get("role"); v != "" {
		role := user.Role(v)
		if !role.Valid() {
			WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, "role: must be 'end_user' or 'customer_admin'")
			return
		}
		filter.Role = &role
	}
	if v := q.Get("status"); v != "" {
		status := user.Status(v)
		if !status.Valid() {
			WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, "status: must be 'active' or 'disabled'")
			return
		}
		filter.Status = &status
	}
	if v := q.Get("page_size"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, "page_size: must be an integer")
			return
		}
		filter.PageSize = n
	}

	page, err := s.users.List(r.Context(), filter)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	items := make([]dto.ListUserItem, 0, len(page.Items))
	for _, u := range page.Items {
		items = append(items, dto.ListUserItemFromDomain(u))
	}
	writeJSON(w, http.StatusOK, dto.ListUsersResponse{
		Items:      items,
		NextCursor: page.NextCursor,
		Total:      page.Total,
	})
}

// POST /api/v1/users (admin)
func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var req dto.CreateUserRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if err := s.validator.Struct(req); err != nil {
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity, err.Error())
		return
	}

	password := req.InitialPassword
	if password == "" {
		// Without an initial password we'd send a reset email; that path
		// arrives in slice 1.5+ alongside the password-reset flow. For now
		// admins must supply a password.
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"initial_password is required in slice 1; password-reset email flow follows in a later slice")
		return
	}

	u, err := s.userSvc.Create(r.Context(), user.CreateInput{
		Email:       req.Email,
		DisplayName: req.DisplayName,
		Role:        user.Role(req.Role),
		Password:    password,
	}, s.hasher)
	if err != nil {
		// Map ErrAlreadyExists to 409 conflict per docs/planning/05-api-spec.md §3.2.
		if errors.Is(err, user.ErrAlreadyExists) {
			WriteError(w, r, err)
			return
		}
		WriteError(w, r, err)
		return
	}
	s.recordUserCreated(r, u)
	writeJSON(w, http.StatusCreated, dto.CreateUserResponseFromDomain(u))
}

func (s *Server) recordUserCreated(r *http.Request, created user.User) {
	if s.auditSvc == nil {
		return
	}
	var actorID *uuid.UUID
	var actorEmail string
	if actor, ok := userFromContext(r.Context()); ok {
		id := actor.ID
		actorID = &id
		actorEmail = actor.Email
	}
	s.auditSvc.Record(r.Context(), audit.Input{
		ActorID:    actorID,
		ActorEmail: actorEmail,
		Action:     audit.ActionUserCreate,
		Subject:    audit.Subject{Type: audit.SubjectUser, ID: created.ID.String()},
		Severity:   audit.SeverityInfo,
		Metadata: map[string]any{
			"role":         string(created.Role),
			"email":        created.Email,
			"display_name": created.DisplayName,
		},
	})
}
