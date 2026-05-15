package mender

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// CreateDeploymentRequest is the body Mender Server expects on
// POST /api/management/v1/deployments/deployments. The slice 7
// path uses an explicit `devices` array, never dynamic groups
// (per docs/planning/00-research-findings.md §2.2).
type CreateDeploymentRequest struct {
	Name         string   `json:"name"`
	ArtifactName string   `json:"artifact_name"`
	Devices      []string `json:"devices"`
}

// CreateDeployment posts a deployment chunk and returns the
// Mender-side deployment ID parsed from the Location header.
// Mender does NOT include the id in the response body —
// 03-mender-server-integration.md §8 calls this out explicitly.
func (c *Client) CreateDeployment(ctx context.Context, req CreateDeploymentRequest) (string, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return "", fmt.Errorf("marshalling create deployment request: %w", err)
	}
	resp, err := c.doRaw(ctx, http.MethodPost, "/api/management/v1/deployments/deployments", bytes.NewReader(body), "application/json")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	// Drain the body so the connection can be reused.
	_, _ = io.Copy(io.Discard, resp.Body)

	if resp.StatusCode != http.StatusCreated {
		// Read whatever body the server bothered to include for
		// the error path; use the existing classifier to map to a
		// typed error.
		errResp, _ := readResponseBody(resp)
		return "", classify(http.MethodPost, "/api/management/v1/deployments/deployments", resp.StatusCode, errResp, resp.Header)
	}

	loc := resp.Header.Get("Location")
	if loc == "" {
		return "", &Error{
			Cat:    CategoryUnknown,
			Method: http.MethodPost,
			Path:   "/api/management/v1/deployments/deployments",
			Status: resp.StatusCode,
			Cause:  errors.New("response has no Location header; cannot extract deployment ID"),
		}
	}
	// Location is /api/management/v1/deployments/deployments/{id}
	// (relative or absolute; we want the trailing path segment).
	idx := strings.LastIndex(loc, "/")
	if idx < 0 || idx == len(loc)-1 {
		return "", fmt.Errorf("malformed Location header: %q", loc)
	}
	return loc[idx+1:], nil
}

// MenderDeploymentStats mirrors the JSON Mender Server returns from
// GET /deployments/deployments/{id}/statistics. The keys match the
// AggregatedStatistics shape in our domain model so we can decode
// directly into it.
type MenderDeploymentStatsResponse struct {
	Pending          int `json:"pending"`
	Downloading      int `json:"downloading"`
	Installing       int `json:"installing"`
	Rebooting        int `json:"rebooting"`
	Success          int `json:"success"`
	Failed           int `json:"failure"` // Mender uses "failure"
	NoArtifact       int `json:"noartifact"`
	AlreadyInstalled int `json:"already-installed"`
	Aborted          int `json:"aborted"`
	Decommissioned   int `json:"decommissioned"`
}

// GetDeploymentStatistics calls the per-deployment stats endpoint.
// Returns the decoded stats; the caller maps to its own domain
// shape and aggregates across chunks.
func (c *Client) GetDeploymentStatistics(ctx context.Context, deploymentID string) (MenderDeploymentStatsResponse, error) {
	path := fmt.Sprintf("/api/management/v1/deployments/deployments/%s/statistics", deploymentID)
	body, err := c.do(ctx, http.MethodGet, path, nil)
	if err != nil {
		return MenderDeploymentStatsResponse{}, err
	}
	var stats MenderDeploymentStatsResponse
	if err := json.Unmarshal(body, &stats); err != nil {
		return MenderDeploymentStatsResponse{}, fmt.Errorf("decoding statistics: %w", err)
	}
	return stats, nil
}

// MenderDeploymentResponse mirrors GET /deployments/deployments/{id}.
// Only fields the worker actually consumes are listed; extra fields
// are ignored by the JSON decoder.
type MenderDeploymentResponse struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Status      string    `json:"status"`
	Created     time.Time `json:"created"`
	Finished    time.Time `json:"finished,omitempty"`
	DeviceCount int       `json:"device_count"`
}

// GetDeployment fetches the deployment-level metadata. Slice 7
// uses this for the top-level status; per-device drill-down is
// deferred.
func (c *Client) GetDeployment(ctx context.Context, deploymentID string) (MenderDeploymentResponse, error) {
	path := fmt.Sprintf("/api/management/v1/deployments/deployments/%s", deploymentID)
	body, err := c.do(ctx, http.MethodGet, path, nil)
	if err != nil {
		return MenderDeploymentResponse{}, err
	}
	var d MenderDeploymentResponse
	if err := json.Unmarshal(body, &d); err != nil {
		return MenderDeploymentResponse{}, fmt.Errorf("decoding deployment: %w", err)
	}
	return d, nil
}

// AbortDeployment posts to the abort endpoint. Mender accepts the
// abort and transitions the deployment toward the `aborted` status
// asynchronously; the caller polls via GetDeployment to confirm.
func (c *Client) AbortDeployment(ctx context.Context, deploymentID string) error {
	path := fmt.Sprintf("/api/management/v1/deployments/deployments/%s/status", deploymentID)
	body := []byte(`{"status":"aborted"}`)
	if _, err := c.do(ctx, http.MethodPut, path, bytes.NewReader(body)); err != nil {
		return err
	}
	return nil
}

// readResponseBody reads up to the configured maxBody from resp and
// returns it as a string. Used by the doRaw error path; the regular
// do() helper inlines the same logic.
func readResponseBody(resp *http.Response) (string, error) {
	const cap = 64 * 1024
	limited := io.LimitReader(resp.Body, cap)
	b, err := io.ReadAll(limited)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
