package mender

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/device"
)

// InventoryDevice mirrors the shape Mender Server returns from
// `GET /api/management/v1/inventory/devices`. The attributes array contains
// scoped name/value/scope triples; status, device_type, and installed
// artifact are extracted from there during normalisation.
type InventoryDevice struct {
	ID         uuid.UUID            `json:"id"`
	Attributes []InventoryAttribute `json:"attributes"`
	UpdatedTS  time.Time            `json:"updated_ts"`
}

// InventoryAttribute is one row of Mender's scoped attribute model. Value
// may be a string, number, or array thereof. We preserve it as-is.
type InventoryAttribute struct {
	Name  string `json:"name"`
	Value any    `json:"value"`
	Scope string `json:"scope"`
}

// GetInventoryDevice fetches the inventory record for a single device.
// Used by the webhook receiver path (slice 4.4) to refresh just the
// device that changed, without re-listing the whole fleet.
//
// Returns *Error{Cat: CategoryNotFound} if the device is unknown to
// Mender Server (handler interpretation: drop the cache row).
func (c *Client) GetInventoryDevice(ctx context.Context, id string) (InventoryDevice, error) {
	path := "/api/management/v1/inventory/devices/" + id
	body, err := c.do(ctx, "GET", path, nil)
	if err != nil {
		return InventoryDevice{}, err
	}
	var d InventoryDevice
	if err := json.Unmarshal(body, &d); err != nil {
		return InventoryDevice{}, fmt.Errorf("decoding inventory/devices/%s response: %w", id, err)
	}
	return d, nil
}

// ListInventoryDevices fetches a single page of the inventory device list.
// Page numbers start at 1; perPage is bounded server-side at 500.
func (c *Client) ListInventoryDevices(ctx context.Context, page, perPage int) ([]InventoryDevice, error) {
	if page <= 0 {
		page = 1
	}
	if perPage <= 0 {
		perPage = 100
	}

	path := fmt.Sprintf(
		"/api/management/v1/inventory/devices?page=%d&per_page=%d",
		page, perPage,
	)
	body, err := c.do(ctx, "GET", path, nil)
	if err != nil {
		return nil, err
	}
	var devices []InventoryDevice
	if err := json.Unmarshal(body, &devices); err != nil {
		return nil, fmt.Errorf("decoding inventory/devices response: %w", err)
	}
	return devices, nil
}

// ToDomain converts a raw Mender inventory device into the cached
// device.Device shape. Status defaults to pending if no `identity.status`
// attribute is present.
func (d InventoryDevice) ToDomain() device.Device {
	out := device.Device{
		ID:                d.ID,
		Status:            device.StatusPending,
		LastInventorySync: time.Now().UTC(),
		InventoryAttrs:    map[string]any{},
		Tags:              map[string]string{},
	}
	if !d.UpdatedTS.IsZero() {
		out.UpdatedAt = d.UpdatedTS
		out.CreatedAt = d.UpdatedTS // best-effort; refined when the row already exists
	}

	for _, a := range d.Attributes {
		key := a.Scope + "." + a.Name
		out.InventoryAttrs[key] = a.Value

		switch {
		case a.Scope == "identity" && a.Name == "status":
			if s, ok := a.Value.(string); ok {
				st := device.Status(s)
				if st.Valid() {
					out.Status = st
				}
			}
		case a.Scope == "inventory" && a.Name == "device_type":
			out.DeviceType = stringValue(a.Value)
		case a.Scope == "inventory" && a.Name == "artifact_name":
			out.InstalledArtifact = stringValue(a.Value)
		case a.Scope == "system" && a.Name == "check_in_time":
			if s, ok := a.Value.(string); ok {
				if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
					tCopy := t.UTC()
					out.LastSeenAt = &tCopy
				}
			}
		case a.Scope == "tags":
			out.Tags[a.Name] = stringValue(a.Value)
		}
	}
	out.DeviceType = truncTo(out.DeviceType, device.MaxDeviceTypeLength)
	out.InstalledArtifact = truncTo(out.InstalledArtifact, device.MaxArtifactLength)
	return out
}

func stringValue(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		if x {
			return "true"
		}
		return "false"
	case []any:
		parts := make([]string, 0, len(x))
		for _, p := range x {
			parts = append(parts, stringValue(p))
		}
		return strings.Join(parts, ",")
	default:
		return ""
	}
}

func truncTo(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
