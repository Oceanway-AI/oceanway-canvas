package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platformintegration"
)

func TestStudioAgentPolicyAdmissionAndRecovery(t *testing.T) {
	for _, mode := range []string{"policy", "missing", "missing_legacy", "invalid_legacy", "conflict"} {
		t.Run(mode, func(t *testing.T) {
			s, db, _, _ := creationTestService(t)
			if err := db.AutoMigrate(&model.StudioExecution{}); err != nil {
				t.Fatal(err)
			}
			policy := &platformclient.AgentImagePolicy{MaxImagesPerInspection: 16, MaxImageObservationsPerRun: 16, MaxSourceImageBytes: 32 << 20, MaxEncodedImagesBytes: 32 << 20, MaxRequestBytes: 32 << 20}
			reads, grants := 0, 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/model-catalog/detail") {
					reads++
					if r.URL.Query().Get("expected_text_capability_revision") != "t1" || r.URL.Query().Get("expected_capability_revision") != "" || r.Header.Get("Cookie") != "platform_session=alice" {
						t.Error("text version or session lost")
					}
					if mode == "conflict" {
						w.WriteHeader(409)
						json.NewEncoder(w).Encode(map[string]any{"success": false, "code": "catalog_revision_conflict"})
						return
					}
					d := platformclient.ModelDetail{Version: platformclient.ModelCatalogVersion, State: "detail", CatalogRevision: "d1", ModelName: "vision", PriceVersion: "p1", TextCapabilityRevision: "t1", Model: platformclient.Model{ModelName: "vision", ModelType: "text", InvocationStatus: "published_text", SupportedProtocols: []string{"openai-chat"}, Price: json.RawMessage(`{"status":"available","version":"p1","rates":{}}`)}}
					if mode == "policy" {
						d.ImageInputPolicy = policy
					}
					if strings.HasSuffix(mode, "_legacy") {
						d.Model.Content = json.RawMessage(`{"text_capability":{"context_window_tokens":32000,"max_output_tokens":4096,"max_images":2,"max_image_bytes":1024}}`)
					}
					if mode == "invalid_legacy" {
						d.ImageInputPolicy = &platformclient.AgentImagePolicy{MaxImagesPerInspection: 100}
					}
					json.NewEncoder(w).Encode(map[string]any{"success": true, "data": d})
					return
				}
				if strings.HasSuffix(r.URL.Path, "/execution-authorizations") {
					grants++
					var body map[string]string
					json.NewDecoder(r.Body).Decode(&body)
					json.NewEncoder(w).Encode(map[string]any{"authorization_id": "exa_fixture", "task_reference": body["task_reference"], "product": "studio", "expires_at": time.Now().Add(time.Hour).Unix()})
					return
				}
				t.Errorf("unexpected request %s", r.URL.Path)
				w.WriteHeader(500)
			}))
			defer server.Close()
			client, err := platformclient.NewClient(platformclient.Config{Origin: server.URL, Product: "studio", ProductKey: "fixture.secret", AllowedSessionHosts: []string{"studio.example.test"}, AllowedOrigins: []string{"https://studio.example.test"}})
			if err != nil {
				t.Fatal(err)
			}
			s.studioPlatform = &platformintegration.Gateway{Client: client}
			req := CloudAgentRequest{Prompt: "hello", ChannelID: StudioPlatformChannelID, ChannelModelKey: "vision", ExpectedPriceVersion: "p1", ExpectedTextCapabilityRevision: "t1", PermissionMode: "read_only", IdempotencyKey: "image-policy-" + mode, PlatformImageInputPolicy: policy}
			session := platformclient.SessionContext{Host: "studio.example.test", Origin: "https://studio.example.test", Cookie: "platform_session=alice"}
			run, _, err := s.CreateStudioCloudAgentRun(t.Context(), "user", session, req, "")
			if mode == "conflict" {
				var e *AppError
				if !errors.As(err, &e) || e.Code != 409 || grants != 0 {
					t.Fatalf("conflict granted execution: %v %d", err, grants)
				}
				return
			}
			if err != nil || run == nil {
				t.Fatalf("admission: %v", err)
			}
			stored, err := s.repo.CloudAgent("user", run.ID)
			if err != nil {
				t.Fatal(err)
			}
			state, err := cloudAgentDecode(stored)
			if err != nil {
				t.Fatal(err)
			}
			if (state.Request.PlatformImageInputPolicy != nil) != (mode == "policy") || (state.Request.PlatformTextCapability != nil) != strings.HasSuffix(mode, "_legacy") || !state.Request.PlatformImagePolicyRequired {
				t.Fatal("policy missing, spoofed or token budget invented")
			}
			if state.Request.VisionEnabled != (mode == "policy") {
				t.Fatalf("vision enabled=%v", state.Request.VisionEnabled)
			}
			execution, err := s.repo.StudioExecution("user", run.ID)
			if err != nil {
				t.Fatal(err)
			}
			var envelope studioExecutionEnvelope
			if err = s.decryptStudioValue(execution.EnvelopeEncrypted, &envelope); err != nil {
				t.Fatal(err)
			}
			if (envelope.Selection.ImageInputPolicy != nil) != (mode == "policy") {
				t.Fatal("execution policy not frozen")
			}
			if !envelope.Selection.ImagePolicyRequired {
				t.Fatal("new admission policy requirement not frozen")
			}
			// Same command recovers its original authority without any catalog read.
			req.PlatformImageInputPolicy = nil
			again, _, err := s.CreateStudioCloudAgentRun(t.Context(), "user", session, req, "")
			if err != nil || again.ID != run.ID || reads != 1 {
				t.Fatalf("recovery: %v reads=%d", err, reads)
			}
		})
	}
}
