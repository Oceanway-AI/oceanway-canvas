package app

import (
	"testing"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
)

func TestStudioPublicMaterialAccessKeepsStableAndLegacyLifetimesSeparate(t *testing.T) {
	now := time.Now()
	for _, test := range []struct {
		name  string
		item  platformclient.AccessResult
		want  string
		valid bool
	}{
		{"public", platformclient.AccessResult{PublicURL: "https://cdn.example/public/original"}, "https://cdn.example/public/original", true},
		{"legacy", platformclient.AccessResult{URL: "https://cdn.example/private", ExpiresAt: now.Add(time.Minute).Format(time.RFC3339), RefreshAt: now.Add(time.Second).Format(time.RFC3339)}, "https://cdn.example/private", true},
		{"expired", platformclient.AccessResult{URL: "https://cdn.example/private", ExpiresAt: now.Add(-time.Second).Format(time.RFC3339), RefreshAt: now.Add(-time.Minute).Format(time.RFC3339)}, "", false},
		{"unsafe-public", platformclient.AccessResult{PublicURL: "http://cdn.example/public"}, "", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			address, expires, refresh, err := studioMaterialAddress(test.item, now, true)
			if (err == nil) != test.valid || address != test.want {
				t.Fatalf("address=%q valid=%v err=%v", address, test.valid, err)
			}
			if test.name == "public" && (expires != nil || !refresh.IsZero()) {
				t.Fatal("public address acquired a ticket lifetime")
			}
		})
	}
}

func TestStudioPublicMaterialLibraryLegacyTicketDoesNotRequireRefresh(t *testing.T) {
	now := time.Now()
	item := platformclient.AccessResult{URL: "https://cdn.example/private", ExpiresAt: now.Add(time.Minute).Format(time.RFC3339)}
	address, expires, refresh, err := studioMaterialAddress(item, now, false)
	if err != nil || address != item.URL || expires == nil || !refresh.IsZero() {
		t.Fatalf("library ticket rejected: address=%q expires=%v refresh=%v err=%v", address, expires, refresh, err)
	}
	if _, _, _, err := studioMaterialAddress(item, now, true); err == nil {
		t.Fatal("batch access accepted a ticket without its required refresh time")
	}
	item.ExpiresAt = now.Add(-time.Minute).Format(time.RFC3339)
	if _, _, _, err := studioMaterialAddress(item, now, false); err == nil {
		t.Fatal("library access accepted an expired ticket")
	}
}
