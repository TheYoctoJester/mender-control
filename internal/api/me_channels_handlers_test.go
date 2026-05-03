//go:build test || integration

package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/channel"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

func TestHandleListMyChannels_VisibleSubscribedAndDeviceTypeCompat(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)

	channelFake := channelFakeFromServer(t, srv)
	// Alice's owned device-type universe — wired into the fake's
	// end-user filter the same way ListListingsForEndUser uses it.
	channelFake.SetOwnedTypesLookup(func(_ context.Context, ownerID uuid.UUID) []string {
		if ownerID == alice.ID {
			return []string{"raspberrypi4"}
		}
		return nil
	})

	stable, err := srv.channels.CreateChannel(t.Context(), channel.Channel{Name: "Stable", Visible: true})
	if err != nil {
		t.Fatalf("seed Stable: %v", err)
	}
	beta, err := srv.channels.CreateChannel(t.Context(), channel.Channel{Name: "Beta", Visible: true})
	if err != nil {
		t.Fatalf("seed Beta: %v", err)
	}
	hidden, err := srv.channels.CreateChannel(t.Context(), channel.Channel{Name: "Hidden", Visible: false})
	if err != nil {
		t.Fatalf("seed Hidden: %v", err)
	}
	otherChannel, err := srv.channels.CreateChannel(t.Context(), channel.Channel{Name: "OtherTeam", Visible: true})
	if err != nil {
		t.Fatalf("seed OtherTeam: %v", err)
	}

	listingPiOK, err := srv.channels.CreateListing(t.Context(), channel.Listing{
		Name: "WidgetOS Pi", MenderReleaseName: "widgetos-pi", DeviceTypes: []string{"raspberrypi4"},
	})
	if err != nil {
		t.Fatalf("seed pi listing: %v", err)
	}
	listingNoMatch, err := srv.channels.CreateListing(t.Context(), channel.Listing{
		Name: "WidgetOS x86", MenderReleaseName: "widgetos-x86", DeviceTypes: []string{"x86_64"},
	})
	if err != nil {
		t.Fatalf("seed x86 listing: %v", err)
	}

	for _, m := range []struct{ ch, l uuid.UUID }{
		{stable.ID, listingPiOK.ID},
		{stable.ID, listingNoMatch.ID},
		{beta.ID, listingNoMatch.ID},
		{hidden.ID, listingPiOK.ID},
		{otherChannel.ID, listingPiOK.ID},
	} {
		if err := srv.channels.AttachListing(t.Context(), m.ch, m.l, nil); err != nil {
			t.Fatalf("attach: %v", err)
		}
	}

	// Alice subscribes to Stable, Beta, and Hidden — the latter
	// must still NOT come back because it's invisible. She is NOT
	// subscribed to OtherTeam.
	for _, c := range []uuid.UUID{stable.ID, beta.ID, hidden.ID} {
		if err := srv.channels.AddSubscriber(t.Context(), c, alice.ID, nil); err != nil {
			t.Fatalf("subscribe: %v", err)
		}
	}

	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")
	r := authedRequest(t, http.MethodGet, httpSrv.URL+"/api/v1/me/channels", sess, csrf, nil)
	resp, err := httpSrv.Client().Do(r)
	if err != nil {
		t.Fatalf("GET /me/channels: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}

	var got dto.ListMyChannelsResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}

	if len(got.Items) != 2 {
		t.Fatalf("expected 2 channels (Stable, Beta), got %d: %+v", len(got.Items), got.Items)
	}
	byName := map[string]dto.MyChannelItem{}
	for _, it := range got.Items {
		byName[it.Channel.Name] = it
	}
	if _, ok := byName["Hidden"]; ok {
		t.Errorf("Hidden channel must not appear: %+v", got.Items)
	}
	if _, ok := byName["OtherTeam"]; ok {
		t.Errorf("OtherTeam (not subscribed) must not appear: %+v", got.Items)
	}
	stableItem, ok := byName["Stable"]
	if !ok {
		t.Fatalf("Stable missing")
	}
	if len(stableItem.Listings) != 1 || stableItem.Listings[0].ID != listingPiOK.ID {
		t.Errorf("Stable should carry only the pi-compatible listing, got %+v", stableItem.Listings)
	}
	betaItem, ok := byName["Beta"]
	if !ok {
		t.Fatalf("Beta missing")
	}
	if len(betaItem.Listings) != 0 {
		t.Errorf("Beta has only an x86 listing — alice should see no listings under it; got %+v", betaItem.Listings)
	}
}
