package postgres

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// Cursor is the opaque pagination cursor exchanged with API clients. The
// encoded form is base64url(JSON({"k": <iso-timestamp>, "i": <uuid>})).
//
// See docs/planning/06-database-schema.md §3.
type Cursor struct {
	K time.Time `json:"k"`
	I uuid.UUID `json:"i"`
}

func EncodeCursor(c Cursor) string {
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b)
}

func DecodeCursor(s string) (Cursor, error) {
	if s == "" {
		return Cursor{}, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return Cursor{}, fmt.Errorf("decoding cursor: %w", err)
	}
	var c Cursor
	if err := json.Unmarshal(raw, &c); err != nil {
		return Cursor{}, fmt.Errorf("unmarshalling cursor: %w", err)
	}
	if c.I == uuid.Nil {
		return Cursor{}, fmt.Errorf("invalid cursor: missing id")
	}
	return c, nil
}
