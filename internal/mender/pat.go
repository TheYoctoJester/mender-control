package mender

import (
	"context"
	"errors"
	"time"
)

// PATSecret is the persisted form of a verified Mender Server PAT.
// In-memory the Token is plaintext; the Postgres-backed PATSecretStore
// encrypts it at the BYTEA column boundary.
type PATSecret struct {
	Token     string    // plaintext PAT JWT
	PATID     string    // JWT 'jti' claim, used by the rotation flow to revoke
	CreatedAt time.Time
}

// PATSecretStore persists exactly one PAT (the active one). The rotation
// flow that introduces a "pending" companion table arrives in a later slice;
// for now Save replaces the active record.
type PATSecretStore interface {
	Get(ctx context.Context) (PATSecret, error)
	Save(ctx context.Context, s PATSecret) error
	Clear(ctx context.Context) error
}

// ErrPATSecretNotFound is returned by Get when no PAT has been configured.
var ErrPATSecretNotFound = errors.New("mender: no PAT configured")
