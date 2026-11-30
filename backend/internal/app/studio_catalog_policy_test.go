package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/platformintegration"
)

func TestStudioCatalogTextPolicyProjection(t *testing.T) {
	p := &platformclient.AgentImagePolicy{MaxImagesPerInspection: 16, MaxImageObservationsPerRun: 16, MaxSourceImageBytes: 32 << 20, MaxEncodedImagesBytes: 32 << 20, MaxRequestBytes: 32 << 20}
	m := platformclient.Model{ModelName: "vision", ModelType: "text", InvocationStatus: "published_text", SupportedProtocols: []string{"openai-chat"}, Price: json.RawMessage(`{"status":"available","version":"p1","rates":{}}`)}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "platform_session=alice" {
			t.Error("missing identity")
		}
		if r.URL.Query().Get("expected_text_capability_revision") != "t1" {
			t.Error("missing text revision")
		}
		json.NewEncoder(w).Encode(map[string]any{"success": true, "data": platformclient.ModelDetail{Version: platformclient.ModelCatalogVersion, State: "detail", CatalogRevision: "scope-detail", ModelName: m.ModelName, Model: m, PriceVersion: "p1", TextCapabilityRevision: "t1", ImageInputPolicy: p}})
	}))
	defer server.Close()
	client, err := platformclient.NewClient(platformclient.Config{Origin: server.URL, Product: "studio", ProductKey: "fixture.secret", AllowedSessionHosts: []string{"studio.example.test"}})
	if err != nil {
		t.Fatal(err)
	}
	s := &Service{studioPlatform: &platformintegration.Gateway{Client: client}}
	q := platformclient.ModelDetailQuery{ModelName: "vision", ExpectedPriceVersion: "p1", ExpectedTextCapabilityRevision: "t1"}
	result, _, err := s.StudioModelCatalogDetail(t.Context(), platformclient.SessionContext{Host: "studio.example.test", Cookie: "platform_session=alice"}, q, nil)
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		Revision string                           `json:"text_capability_revision"`
		Policy   *platformclient.AgentImagePolicy `json:"image_input_policy"`
		Content  map[string]any                   `json:"content"`
	}
	if json.Unmarshal(result.Platform, &wire) != nil || wire.Revision != "t1" || wire.Policy == nil || wire.Policy.MaxImagesPerInspection != 16 {
		t.Fatalf("top-level policy lost: %s", result.Platform)
	}
	if wire.Content["text_capability"] != nil {
		t.Fatal("invented token capability")
	}
	d := platformclient.ModelDetail{Version: platformclient.ModelCatalogVersion, State: "detail", CatalogRevision: "scope-detail", ModelName: m.ModelName, Model: m, PriceVersion: "p1", TextCapabilityRevision: "t2"}
	if studioValidateCatalogDetail(d, q) == nil {
		t.Fatal("same price accepted stale text capability")
	}
}
