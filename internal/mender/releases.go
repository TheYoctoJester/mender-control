package mender

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// ReleaseResponse mirrors one element of
// `GET /api/management/v1/deployments/deployments/releases`. Per the
// Mender public API doc set, the response is an array of releases;
// each release carries the name, modified timestamp, and an
// `Artifacts` list whose elements expose `device_types_compatible`.
//
// We unmarshal only the fields slice 7.5 needs to populate the local
// cache: name, modified, and the artifacts' compatible device types.
// Everything else is ignored.
type ReleaseResponse struct {
	Name      string                   `json:"Name"`
	Modified  time.Time                `json:"Modified"`
	Artifacts []ReleaseArtifactSummary `json:"Artifacts"`
}

type ReleaseArtifactSummary struct {
	ID                    string   `json:"id"`
	Name                  string   `json:"name"`
	DeviceTypesCompatible []string `json:"device_types_compatible"`
}

// ListReleases fetches a single page of the releases listing. Page
// numbers start at 1; perPage is bounded server-side at 500. Sorting
// follows the server default (modified descending).
func (c *Client) ListReleases(ctx context.Context, page, perPage int) ([]ReleaseResponse, error) {
	if page <= 0 {
		page = 1
	}
	if perPage <= 0 {
		perPage = 100
	}
	path := fmt.Sprintf(
		"/api/management/v1/deployments/deployments/releases?page=%d&per_page=%d",
		page, perPage,
	)
	body, err := c.do(ctx, "GET", path, nil)
	if err != nil {
		return nil, err
	}
	var releases []ReleaseResponse
	if err := json.Unmarshal(body, &releases); err != nil {
		return nil, fmt.Errorf("decoding deployments/releases response: %w", err)
	}
	return releases, nil
}

// AggregatedDeviceTypes returns the union of every artifact's
// device_types_compatible, deduplicated. Order is the order of first
// appearance.
func (r ReleaseResponse) AggregatedDeviceTypes() []string {
	seen := make(map[string]struct{}, 4)
	out := make([]string, 0, 4)
	for _, a := range r.Artifacts {
		for _, t := range a.DeviceTypesCompatible {
			if t == "" {
				continue
			}
			if _, ok := seen[t]; ok {
				continue
			}
			seen[t] = struct{}{}
			out = append(out, t)
		}
	}
	return out
}
