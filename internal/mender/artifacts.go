package mender

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"time"
)

// ArtifactDownload is the shape Mender Server returns from
// `GET /api/management/v1/deployments/artifacts/{id}/download`. Per
// the Mender public API reference, the response is a JSON object
// with a short-lived signed URL (`uri`) and an `expire` timestamp.
// We surface them under Go-idiomatic names.
type ArtifactDownload struct {
	ArtifactID string
	URL        string
	ExpiresAt  time.Time
}

// rawArtifactDownload mirrors the wire shape exactly so the
// JSON decoder can do its work; the public type above is the
// caller-facing shape.
type rawArtifactDownload struct {
	URI    string    `json:"uri"`
	Expire time.Time `json:"expire"`
}

// ListReleaseArtifacts returns every artifact attached to the named
// release. Wraps `GET /api/management/v1/deployments/deployments/releases?name=<name>`,
// which the Mender server interprets as an exact-match filter and
// always returns 0 or 1 release. The artifact list is the embedded
// `Artifacts` field on that release.
//
// Returns nil + ErrNotFound semantics aren't formalised here: an
// unknown release name comes back as an empty array, and the
// caller is expected to interpret that as "no artifacts" rather
// than "release missing". Listing creation already validates the
// release name against the local cache (slice 7.5), so this path
// only sees names the worker has previously seen.
func (c *Client) ListReleaseArtifacts(ctx context.Context, releaseName string) ([]ReleaseArtifactSummary, error) {
	path := fmt.Sprintf(
		"/api/management/v1/deployments/deployments/releases?name=%s",
		url.QueryEscape(releaseName),
	)
	body, err := c.do(ctx, "GET", path, nil)
	if err != nil {
		return nil, err
	}
	var releases []ReleaseResponse
	if err := json.Unmarshal(body, &releases); err != nil {
		return nil, fmt.Errorf("decoding releases?name=%s response: %w", releaseName, err)
	}
	if len(releases) == 0 {
		return nil, nil
	}
	return releases[0].Artifacts, nil
}

// GetArtifactDownload mints a short-lived signed URL the caller
// can hand to a browser (or curl) to download the artifact bytes.
// Wraps `GET /api/management/v1/deployments/artifacts/{id}/download`.
//
// The returned URL is typically valid for a few minutes. Callers
// should not cache it — fetch fresh per click.
func (c *Client) GetArtifactDownload(ctx context.Context, artifactID string) (ArtifactDownload, error) {
	if artifactID == "" {
		return ArtifactDownload{}, fmt.Errorf("mender: artifactID is required")
	}
	path := fmt.Sprintf(
		"/api/management/v1/deployments/artifacts/%s/download",
		url.PathEscape(artifactID),
	)
	body, err := c.do(ctx, "GET", path, nil)
	if err != nil {
		return ArtifactDownload{}, err
	}
	var raw rawArtifactDownload
	if err := json.Unmarshal(body, &raw); err != nil {
		return ArtifactDownload{}, fmt.Errorf("decoding artifacts/%s/download response: %w", artifactID, err)
	}
	if raw.URI == "" {
		return ArtifactDownload{}, fmt.Errorf("mender: artifacts/%s/download returned empty uri", artifactID)
	}
	return ArtifactDownload{
		ArtifactID: artifactID,
		URL:        raw.URI,
		ExpiresAt:  raw.Expire,
	}, nil
}
