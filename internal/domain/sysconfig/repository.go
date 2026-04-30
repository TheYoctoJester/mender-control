package sysconfig

import "context"

// Repository persists the singleton SystemConfig row. There is no Create:
// the migration seeds the singleton, and callers only Get and Update.
//
// The repository is responsible for decrypting WebhookSecret on Get and
// encrypting it on Update; callers see plaintext.
type Repository interface {
	Get(ctx context.Context) (SystemConfig, error)
	Update(ctx context.Context, cfg SystemConfig) error
}
