//go:build test || integration

package api

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
)

// TestResponseShapesMatchTypeScript catches the
// slice-8.1 ChannelDetail.members→listings class of bug:
// renaming a JSON tag in a Go DTO without updating the
// corresponding TypeScript interface. The URL-drift contract
// test (url_contract_test.go) covers paths but not response
// bodies; this is its sibling.
//
// For each (Go DTO, TS type) pair, every JSON-tagged field on
// the Go struct must appear as a property in the TS body.
// The check is one-directional: TS may include extra optional
// fields the Go struct doesn't ship (e.g. legacy fields), and
// the test stays quiet about those. Renames or removals on the
// Go side that didn't propagate to TS show up as failures.
//
// The TS parser is regex-based and assumes the project's
// uniform "export type X = { foo: bar; baz?: qux; };" style.
// If a contributor introduces a fancier form (intersections,
// extends, generics with constraints), this test stops covering
// the new shape and the unmatched-pair check below catches it.
func TestResponseShapesMatchTypeScript(t *testing.T) {
	frontendRoot, err := findFrontendRoot()
	if err != nil {
		t.Skipf("frontend root not found: %v", err)
	}
	typesPath := filepath.Join(frontendRoot, "lib", "api", "types.ts")
	tsTypes, err := parseTypeScriptTypes(typesPath)
	if err != nil {
		t.Fatalf("parsing types.ts: %v", err)
	}
	if len(tsTypes) == 0 {
		t.Fatalf("no TS types parsed — regex broken?")
	}

	pairs := []struct {
		ts  string
		val any
	}{
		{"AuthMeResponse", dto.MeResponse{}},
		{"User", dto.ListUserItem{}},
		{"LoginResponse", dto.LoginResponse{}},
		{"AuditEvent", dto.AuditEventItem{}},
		{"AuditActor", dto.AuditActor{}},
		{"AuditSubject", dto.AuditSubject{}},
		{"SystemConfig", dto.SystemConfigResponse{}},
		{"SystemConfigBranding", dto.SystemConfigBranding{}},
		{"SystemConfigOperational", dto.SystemConfigOperational{}},
		{"SystemConfigMender", dto.SystemConfigMender{}},
		{"DeviceListItem", dto.DeviceItem{}},
		{"DeviceDetailResponse", dto.DeviceDetailResponse{}},
		{"DeviceOwnershipInfo", dto.DeviceOwnershipInfo{}},
		{"DeploymentItem", dto.DeploymentItem{}},
		{"DeploymentChunkItem", dto.DeploymentChunkItem{}},
		{"DeploymentDetail", dto.DeploymentDetailResponse{}},
		{"DeploymentStatistics", dto.DeploymentStatistics{}},
		{"Listing", dto.ListingResponse{}},
		{"Channel", dto.ChannelResponse{}},
		{"ChannelDetail", dto.ChannelDetailResponse{}},
		{"ChannelSubscriber", dto.ChannelSubscriberItem{}},
		{"ChannelOrgSubscriber", dto.ChannelOrgSubscriberItem{}},
		{"MyChannelItem", dto.MyChannelItem{}},
		{"ArtifactDownload", dto.ArtifactDownloadResponse{}},
		{"MenderReleaseItem", dto.MenderReleaseItem{}},
		{"OwnershipResponse", dto.OwnershipResponse{}},
		{"AdminOverviewResponse", dto.AdminOverviewResponse{}},
		{"OverviewDeviceCounts", dto.OverviewDeviceCounts{}},
		{"OverviewDeploymentCounts", dto.OverviewDeploymentCounts{}},
		{"OverviewChannelCounts", dto.OverviewChannelCounts{}},
		{"OverviewMenderHealth", dto.OverviewMenderHealth{}},
		{"Branding", dto.BrandingResponse{}},
		{"MenderProbeResponse", dto.TestMenderResponse{}},
		{"PutMenderPATResponse", dto.PutMenderPATResponse{}},
		{"RotateWebhookSecretResponse", dto.RotateWebhookSecretResponse{}},
		// Slice 11 organizations.
		{"Organization", dto.OrganizationResponse{}},
		{"OrganizationMember", dto.OrganizationMemberResponse{}},
		{"MyOrganizationItem", dto.MyOrganizationItem{}},
		// Role-scoped dashboards.
		{"OrgOverviewResponse", dto.OrgOverviewResponse{}},
		{"MyOverviewResponse", dto.MyOverviewResponse{}},
		{"OverviewDeviceTypeCount", dto.OverviewDeviceTypeCount{}},
		// Device groups.
		{"Group", dto.GroupResponse{}},
		{"GroupRef", dto.GroupRef{}},
		// Slice 12 claims + inbox.
		{"DeviceClaim", dto.ClaimResponse{}},
		{"AcceptClaimResponse", dto.AcceptClaimResponse{}},
		{"InboxItem", dto.InboxItem{}},
		{"InboxResponse", dto.InboxResponse{}},
	}

	for _, p := range pairs {
		t.Run(p.ts, func(t *testing.T) {
			tsFields, ok := tsTypes[p.ts]
			if !ok {
				t.Fatalf("TS type %q not found in types.ts", p.ts)
			}
			goFields := jsonFieldNames(p.val)
			if len(goFields) == 0 {
				t.Fatalf("no JSON-tagged fields on Go struct %T", p.val)
			}
			for _, f := range goFields {
				if _, present := tsFields[f]; !present {
					t.Errorf("Go %T tag %q has no matching field in TS type %q",
						p.val, f, p.ts)
				}
			}
		})
	}
}

// parseTypeScriptTypes extracts the field-name set of every
// "export type X = { ... };" alias in the supplied file. Inline
// nested objects (rare in this codebase) get flattened by treating
// the regex match as the body within the *outermost* braces.
func parseTypeScriptTypes(path string) (map[string]map[string]struct{}, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	src := string(body)

	out := map[string]map[string]struct{}{}
	// Match "export type Name = (Intersections & )?{...};" where
	// the closing `};` is anchored to the start of a line so an
	// inline nested object (`field?: { id: string; email: string };`)
	// doesn't terminate the body prematurely.
	objectDeclRe := regexp.MustCompile(
		`(?m)export\s+type\s+(\w+)\s*=\s*((?:\w+\s*&\s*)*)\{([\s\S]*?)^\};`)
	// Top-level field names live at exactly two-space indent
	// (the convention the codebase uses). Restricting to ^  (\w+)
	// excludes inline nested-object fields that are deeper.
	fieldRe := regexp.MustCompile(`(?m)^  (\w+)\??\s*:`)

	intersectsRe := regexp.MustCompile(`(\w+)\s*&`)
	for _, m := range objectDeclRe.FindAllStringSubmatch(src, -1) {
		name := m[1]
		intersectionPrefix := m[2]
		body := m[3]
		fields := map[string]struct{}{}
		for _, fm := range fieldRe.FindAllStringSubmatch(body, -1) {
			fields[fm[1]] = struct{}{}
		}
		// Pull in fields from any intersected parent types
		// captured in the prefix (e.g. "AuthMeResponse =
		// UserBrief & { … }").
		for _, im := range intersectsRe.FindAllStringSubmatch(intersectionPrefix, -1) {
			parent := im[1]
			if pf, ok := out[parent]; ok {
				for k := range pf {
					fields[k] = struct{}{}
				}
			}
		}
		out[name] = fields
	}
	return out, nil
}

// jsonFieldNames returns the json-tag names of every exported
// field on the supplied struct (or struct pointer). Embedded
// anonymous fields aren't followed; that's fine — the project's
// DTOs don't use embedding.
func jsonFieldNames(v any) []string {
	t := reflect.TypeOf(v)
	if t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return nil
	}
	var out []string
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		tag := f.Tag.Get("json")
		if tag == "" || tag == "-" {
			continue
		}
		name := strings.SplitN(tag, ",", 2)[0]
		if name == "" {
			continue
		}
		out = append(out, name)
	}
	return out
}
