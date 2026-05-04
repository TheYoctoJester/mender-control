//go:build test || integration

package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/channel"
	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

// TestHandleListMyChannels_OrgSubscriptionGrantsVisibility pins
// the slice-13 visibility predicate: a user can see a channel
// because their organization is subscribed, even without a direct
// user subscription.
func TestHandleListMyChannels_OrgSubscriptionGrantsVisibility(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)

	channelFake := channelFakeFromServer(t, srv)
	orgFake := orgFakeFromServer(t, srv)

	// Wire alice's owned device-types so the listing-side filter
	// passes; the channel-list call doesn't need owned types but
	// the inner-listings query does.
	channelFake.SetOwnedTypesLookup(func(_ context.Context, ownerID uuid.UUID) []string {
		if ownerID == alice.ID {
			return []string{"raspberrypi4"}
		}
		return nil
	})
	// Wire org-membership lookup against the organization fake.
	channelFake.SetMemberOrgsLookup(func(ctx context.Context, userID uuid.UUID) []uuid.UUID {
		ms, err := orgFake.ListMembershipsForUser(ctx, userID)
		if err != nil {
			return nil
		}
		out := make([]uuid.UUID, 0, len(ms))
		for _, m := range ms {
			out = append(out, m.OrganizationID)
		}
		return out
	})

	acme, _ := orgFake.CreateOrganization(t.Context(), organization.Organization{Name: "Acme"})
	if err := orgFake.AddMember(t.Context(), alice.ID, acme.ID, organization.RoleMember); err != nil {
		t.Fatalf("add member: %v", err)
	}

	stable, _ := srv.channels.CreateChannel(t.Context(), channel.Channel{Name: "Stable", Visible: true})
	listing, err := srv.channels.CreateListing(t.Context(), channel.Listing{
		Name:              "WidgetOS Pi",
		MenderReleaseName: "widgetos-pi",
		DeviceTypes:       []string{"raspberrypi4"},
	})
	if err != nil {
		t.Fatalf("seed listing: %v", err)
	}
	if err := srv.channels.AttachListing(t.Context(), stable.ID, listing.ID, nil); err != nil {
		t.Fatalf("attach: %v", err)
	}

	// Crucially: alice is NOT a direct subscriber of Stable. Only
	// her org Acme is subscribed.
	if err := srv.channels.AddOrgSubscriber(t.Context(), stable.ID, acme.ID, nil); err != nil {
		t.Fatalf("subscribe org: %v", err)
	}

	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")
	r := authedRequest(t, http.MethodGet, httpSrv.URL+"/api/v1/me/channels", sess, csrf, nil)
	resp, err := httpSrv.Client().Do(r)
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var got dto.ListMyChannelsResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got.Items) != 1 || got.Items[0].Channel.ID != stable.ID {
		t.Fatalf("expected only Stable via org subscription, got %d items: %+v", len(got.Items), got.Items)
	}
	if len(got.Items[0].Listings) != 1 || got.Items[0].Listings[0].ID != listing.ID {
		t.Errorf("expected Stable to carry the pi listing, got %+v", got.Items[0].Listings)
	}
}

// TestHandleListMyChannels_OrgSubscriptionRespectsVisibility
// confirms an invisible org-subscribed channel is still hidden.
func TestHandleListMyChannels_OrgSubscriptionRespectsVisibility(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	channelFake := channelFakeFromServer(t, srv)
	orgFake := orgFakeFromServer(t, srv)
	channelFake.SetOwnedTypesLookup(func(_ context.Context, _ uuid.UUID) []string { return []string{"raspberrypi4"} })
	channelFake.SetMemberOrgsLookup(func(ctx context.Context, userID uuid.UUID) []uuid.UUID {
		ms, _ := orgFake.ListMembershipsForUser(ctx, userID)
		out := make([]uuid.UUID, 0, len(ms))
		for _, m := range ms {
			out = append(out, m.OrganizationID)
		}
		return out
	})

	acme, _ := orgFake.CreateOrganization(t.Context(), organization.Organization{Name: "Acme"})
	_ = orgFake.AddMember(t.Context(), alice.ID, acme.ID, organization.RoleMember)
	hidden, _ := srv.channels.CreateChannel(t.Context(), channel.Channel{Name: "Hidden", Visible: false})
	_ = srv.channels.AddOrgSubscriber(t.Context(), hidden.ID, acme.ID, nil)

	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")
	r := authedRequest(t, http.MethodGet, httpSrv.URL+"/api/v1/me/channels", sess, csrf, nil)
	resp, _ := httpSrv.Client().Do(r)
	defer resp.Body.Close()
	var got dto.ListMyChannelsResponse
	_ = json.NewDecoder(resp.Body).Decode(&got)
	if len(got.Items) != 0 {
		t.Errorf("expected no channels for invisible org-subscribed, got %+v", got.Items)
	}
}

// TestAddChannelOrgSubscriber_Endpoint exercises the new HTTP
// surface end-to-end and asserts the channel detail response
// carries the org subscriber.
func TestAddChannelOrgSubscriber_Endpoint(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	orgFake := orgFakeFromServer(t, srv)
	// Tell the channel fake about the org so ListOrgSubscribers
	// returns name + description in the detail response.
	channelFakeFromServer(t, srv)

	acme, _ := orgFake.CreateOrganization(t.Context(), organization.Organization{Name: "Acme", Description: "Acme team"})
	channelFakeFromServer(t, srv).SetOrgDirectory([]channel.OrgSubscriber{{
		OrganizationID: acme.ID,
		Name:           "Acme",
		Description:    "Acme team",
	}})
	stable, _ := srv.channels.CreateChannel(t.Context(), channel.Channel{Name: "Stable", Visible: true})

	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")
	url := httpSrv.URL + "/api/v1/channels/" + stable.ID.String() + "/org-subscribers/" + acme.ID.String()
	resp, err := httpSrv.Client().Do(authedRequest(t, http.MethodPost, url, sess, csrf, nil))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("POST status = %d, want 204", resp.StatusCode)
	}

	// Detail endpoint reflects the new org subscriber.
	resp2, err := httpSrv.Client().Do(authedRequest(t, http.MethodGet, httpSrv.URL+"/api/v1/channels/"+stable.ID.String(), sess, csrf, nil))
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp2.Body.Close()
	var detail dto.ChannelDetailResponse
	if err := json.NewDecoder(resp2.Body).Decode(&detail); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(detail.OrgSubscribers) != 1 || detail.OrgSubscribers[0].OrganizationID != acme.ID {
		t.Fatalf("expected Acme as org subscriber, got %+v", detail.OrgSubscribers)
	}
	if !strings.Contains(detail.OrgSubscribers[0].Name, "Acme") {
		t.Errorf("expected Acme in name, got %q", detail.OrgSubscribers[0].Name)
	}

	// Removing again returns 204.
	resp3, _ := httpSrv.Client().Do(authedRequest(t, http.MethodDelete, url, sess, csrf, nil))
	resp3.Body.Close()
	if resp3.StatusCode != http.StatusNoContent {
		t.Errorf("DELETE status = %d, want 204", resp3.StatusCode)
	}
	// Idempotency: removing twice surfaces 404.
	resp4, _ := httpSrv.Client().Do(authedRequest(t, http.MethodDelete, url, sess, csrf, nil))
	resp4.Body.Close()
	if resp4.StatusCode != http.StatusNotFound {
		t.Errorf("DELETE-again status = %d, want 404", resp4.StatusCode)
	}
}
