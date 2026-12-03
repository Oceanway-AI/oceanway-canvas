package handler

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
)

func TestStudioPublicMaterialBrowseAndPendingAdoption(t *testing.T) {
	f := newStudioFixture(t)
	asset := studioMaterialFixtureAsset()
	asset.File.PublicURL = "https://cdn.example/public/original"
	asset.File.PublicURLs = map[string]string{"original": asset.File.PublicURL, "preview": "https://cdn.example/public/preview", "download": "https://cdn.example/public/download"}
	asset.File.DeliveryState = "pending"
	f.materials = func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/platform/v1/materials/assets":
			_ = json.NewEncoder(w).Encode(platformclient.Page[platformclient.Asset]{Items: []platformclient.Asset{asset}, Total: "1"})
		case "GET /api/platform/v1/materials/assets/asset_1":
			_ = json.NewEncoder(w).Encode(asset)
		case "POST /api/platform/v1/materials/access":
			var input platformclient.AccessRequest
			_ = json.NewDecoder(r.Body).Decode(&input)
			item := input.Items[0]
			_ = json.NewEncoder(w).Encode(platformclient.AccessResponse{Protocol: platformclient.MaterialsProtocol, Results: []platformclient.AccessResult{{ItemID: item.ItemID, Status: "ready", AssetID: item.AssetID, VersionID: item.VersionID, FileID: asset.File.FileID, RequestedVariant: item.Variant, ActualVariant: item.Variant, PublicURL: asset.File.PublicURLs[item.Variant], URL: "https://cdn.example/old", ExpiresAt: "2000-01-01T00:00:00Z", RefreshAt: "2000-01-01T00:00:00Z", Revision: "1"}}})
		default:
			t.Errorf("unexpected write or request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(500)
		}
	}
	list := f.request(t, "GET", "/api/materials/assets", "platform_session=alice", "", 200)
	if !strings.Contains(list.Body.String(), `"public_urls"`) || !strings.Contains(list.Body.String(), `"delivery_state":"pending"`) {
		t.Fatal("library lost published metadata")
	}
	f.request(t, "POST", "/api/resources/adopt", "platform_session=alice", `{"assetId":"asset_1","versionId":"version_1"}`, 409)
	read := f.request(t, "POST", "/api/materials/access", "platform_session=alice", `{"items":[{"item_id":"view","asset_id":"asset_1","version_id":"version_1","variant":"preview","purpose":"display"}]}`, 200)
	if !strings.Contains(read.Body.String(), `"public_url":"https://cdn.example/public/preview"`) {
		t.Fatal("stable variant rejected due to legacy expiry")
	}
	f.request(t, "GET", "/api/materials/assets", "", "", 401)
}
