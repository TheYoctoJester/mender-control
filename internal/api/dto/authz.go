package dto

import (
	"time"

	"github.com/google/uuid"
)

// CapabilityItem is one entry in the platform capability catalog.
type CapabilityItem struct {
	Key         string `json:"key"`
	Resource    string `json:"resource"`
	Action      string `json:"action"`
	Description string `json:"description"`
}

// ListCapabilitiesResponse is the response for GET /api/v1/capabilities.
type ListCapabilitiesResponse struct {
	Items []CapabilityItem `json:"items"`
}

// RoleResponse describes a default or custom role and the capability
// keys it grants.
type RoleResponse struct {
	ID             uuid.UUID  `json:"id"`
	OrganizationID *uuid.UUID `json:"organization_id"`
	Key            string     `json:"key"`
	Name           string     `json:"name"`
	Description    string     `json:"description"`
	IsDefault      bool       `json:"is_default"`
	IsAdminGrant   bool       `json:"is_admin_grant"`
	Capabilities   []string   `json:"capabilities"`
}

// ListRolesResponse is the response for GET /api/v1/organizations/{id}/roles.
type ListRolesResponse struct {
	Items []RoleResponse `json:"items"`
}

// CreateRoleRequest creates a custom role from a set of capability keys.
type CreateRoleRequest struct {
	Key          string   `json:"key"          validate:"required,min=1,max=64"`
	Name         string   `json:"name"         validate:"required,min=1,max=128"`
	Description  string   `json:"description"  validate:"max=256"`
	Capabilities []string `json:"capabilities" validate:"required,min=1,dive,required"`
}

// UpdateRoleRequest replaces a custom role's name/description and
// capability set.
type UpdateRoleRequest struct {
	Name         string   `json:"name"         validate:"required,min=1,max=128"`
	Description  string   `json:"description"  validate:"max=256"`
	Capabilities []string `json:"capabilities" validate:"required,min=1,dive,required"`
}

// CreateInvitationRequest invites an email to an org with a per-org
// role. The role vocabulary matches the current membership contract
// (admin|member); it widens to arbitrary role ids with the frontend
// membership rework.
type CreateInvitationRequest struct {
	Email  string    `json:"email"   validate:"required,email,max=320"`
	RoleID uuid.UUID `json:"role_id" validate:"required"`
}

// InvitationResponse describes an invitation. Token is populated only
// on the create response (the one time the raw token is available) so
// the admin can hand out the accept link.
type InvitationResponse struct {
	ID             uuid.UUID `json:"id"`
	OrganizationID uuid.UUID `json:"organization_id"`
	Email          string    `json:"email"`
	RoleID         uuid.UUID `json:"role_id"`
	RoleName       string    `json:"role_name"`
	Status         string    `json:"status"`
	ExpiresAt      time.Time `json:"expires_at"`
	CreatedAt      time.Time `json:"created_at"`
	Token          string    `json:"token,omitempty"`
}

// ListInvitationsResponse is the response for GET .../invitations.
type ListInvitationsResponse struct {
	Items []InvitationResponse `json:"items"`
}

// MyInvitationItem is a pending invitation addressed to the caller.
type MyInvitationItem struct {
	ID               uuid.UUID `json:"id"`
	OrganizationID   uuid.UUID `json:"organization_id"`
	OrganizationName string    `json:"organization_name"`
	RoleName         string    `json:"role_name"`
	ExpiresAt        time.Time `json:"expires_at"`
}

// MyInvitationsResponse is the response for GET /api/v1/me/invitations.
type MyInvitationsResponse struct {
	Items []MyInvitationItem `json:"items"`
}

// AcceptInvitationRequest accepts an invitation by token. Password and
// DisplayName are used only when the invited email has no account yet.
type AcceptInvitationRequest struct {
	Password    string `json:"password"     validate:"omitempty,min=12,max=256"`
	DisplayName string `json:"display_name" validate:"omitempty,max=256"`
}

// AcceptInvitationResponse reports the joined org and whether a new
// account was created.
type AcceptInvitationResponse struct {
	OrganizationID   uuid.UUID `json:"organization_id"`
	OrganizationName string    `json:"organization_name"`
	AccountCreated   bool      `json:"account_created"`
}

// AddParentRequest adds a parent edge (parent_id -> the URL org).
type AddParentRequest struct {
	ParentID uuid.UUID `json:"parent_id" validate:"required"`
}

// OrgRefItem is a lightweight org reference used by hierarchy listings.
type OrgRefItem struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// OrgRelativesResponse lists related orgs (ancestors, descendants,
// parents, or children depending on the endpoint).
type OrgRelativesResponse struct {
	Items []OrgRefItem `json:"items"`
}

// AccessAssignmentItem is one (org, role) grant held directly by a user.
type AccessAssignmentItem struct {
	OrganizationID   uuid.UUID `json:"organization_id"`
	OrganizationName string    `json:"organization_name"`
	RoleID           uuid.UUID `json:"role_id"`
	RoleKey          string    `json:"role_key"`
	RoleName         string    `json:"role_name"`
	GrantedAt        time.Time `json:"granted_at"`
}

// AccessResponse is the effective-access view for a user: their direct
// role assignments plus, for every organization those assignments
// reach (self + descendants), the union of capability keys that apply
// there. The SPA gates UI on effective_capabilities; assignments carry
// the "why".
type AccessResponse struct {
	Assignments           []AccessAssignmentItem `json:"assignments"`
	EffectiveCapabilities map[string][]string    `json:"effective_capabilities"`
}
