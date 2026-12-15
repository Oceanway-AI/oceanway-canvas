package app

import (
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/catalogtest"
	"yingce/backend/internal/platformintegration"
)

func TestStudioDramaMediaEstimateUsesReadOnlySample(t *testing.T) {
	for _, tc := range []struct {
		name, state, modelType string
		status                 int
		wantErr, priced        bool
	}{
		{"available", "available", "video", 200, false, true},
		{"unavailable", "unavailable", "video", 200, false, false},
		{"different_kind", "available", "image", 200, true, false},
		{"version_changed", "available", "video", 409, true, false},
		{"permission_denied", "available", "video", 403, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			selected, err := platformintegration.SelectModel(studioNativeFixtureModel(t, "modelark.video"), "choice")
			if err != nil {
				t.Fatal(err)
			}
			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				if r.Method != "POST" || r.URL.Path != "/api/platform/v1/products/studio/media/price-preview" {
					t.Errorf("unexpected operation: %s %s", r.Method, r.URL.Path)
					w.WriteHeader(500)
					return
				}
				if r.Header.Get("X-Platform-Execution-Authorization") != "" || r.Header.Get("Cookie") != "session=estimate" {
					t.Error("preview must use caller session and no execution grant")
				}
				var in platformclient.MediaPriceEstimateRequest
				if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
					t.Fatal(err)
				}
				var native map[string]any
				_ = json.Unmarshal(in.NativeRequest, &native)
				if native["duration"] != float64(4) || native["resolution"] != "720p" || native["ratio"] != "16:9" || native["generate_audio"] != false || len(native["content"].([]any)) != 1 {
					t.Errorf("sample lost output settings or invented references: %s", in.NativeRequest)
				}
				if in.ExpectedCapabilityRevision != "cap-1" || in.ExpectedConnectionRevision != 7 || in.ExpectedPriceVersion != "price-1" || in.VariantID != "choice" {
					t.Error("preview lost published revisions")
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				quote := platformclient.MediaPriceEstimate{State: tc.state, Model: in.Model, ModelType: tc.modelType, VariantID: in.VariantID, PriceVersion: in.ExpectedPriceVersion, CapabilityRevision: "cap-1", ConnectionRevision: 7, Unit: "points"}
				if tc.state == "available" {
					points := "200.7878"
					quote.Points = &points
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"success": tc.status == 200, "data": quote})
			}))
			t.Cleanup(server.Close)
			env := map[string]string{"STUDIO_PLATFORM_ORIGIN": server.URL, "STUDIO_PLATFORM_PRODUCT_KEY": "product-test", "STUDIO_PUBLIC_ORIGIN": "https://studio.example", "STUDIO_PLATFORM_SESSION_HOSTS": "studio.example", "STUDIO_PLATFORM_ALLOWED_ORIGINS": "https://studio.example"}
			gateway, err := platformintegration.NewGatewayFromEnv(func(key string) string { return env[key] })
			if err != nil {
				t.Fatal(err)
			}
			s := &Service{studioPlatform: gateway}
			cfg := map[string]any{"channelId": StudioPlatformChannelID, "model": selected.Name, "videoSeconds": "4", "size": "16:9", "vquality": "720p", "videoGenerateAudio": "false"}
			original, _ := json.Marshal(cfg)
			response := &platformclient.Response{Header: make(http.Header)}
			media := studioDramaMediaModel{Variants: []platformintegration.ModelSelection{selected}, CapRevision: "cap-1", Connection: 7}
			cache := newDramaEstimatePrices()
			amount, priced, err := s.studioDramaMediaEstimate(t.Context(), platformclient.SessionContext{Cookie: "session=estimate", Host: "studio.example", Origin: "https://studio.example"}, "user", platformclient.ModelDetail{Model: platformclient.Model{Price: selectedModelPrice(t, selected)}}, media, cfg, response, cache)
			if (err != nil) != tc.wantErr || priced != tc.priced {
				t.Fatalf("priced=%t err=%v", priced, err)
			}
			if priced {
				if amount.Cmp(big.NewRat(2007878, 10000)) != 0 {
					t.Fatalf("lost decimal amount %v", amount)
				}
				_, _, err = s.studioDramaMediaEstimate(t.Context(), platformclient.SessionContext{Cookie: "session=estimate"}, "user", platformclient.ModelDetail{}, media, cfg, response, cache)
				if err != nil || requests != 1 {
					t.Fatal("same sample did not reuse request-local quote")
				}
			}
			after, _ := json.Marshal(cfg)
			if string(original) != string(after) || strings.Contains(string(after), "nativeVariantId") {
				t.Fatal("price sample modified the real production choice")
			}
		})
	}
}

func TestStudioDramaEstimateCompleteNativeRangeAndMissingPrice(t *testing.T) {
	for _, tc := range []struct {
		name                           string
		missingPrice, unavailableMedia bool
	}{
		{name: "complete"},
		{name: "missing_price", missingPrice: true},
		{name: "unavailable_media", unavailableMedia: true},
		{name: "unavailable_media_and_price", missingPrice: true, unavailableMedia: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := platformclient.Model{ModelName: "text", ModelType: "text", InvocationStatus: "published_text", SupportedProtocols: []string{"openai-chat"}, Price: json.RawMessage(`{"version":"text-p","status":"available","rate_unit":"million_tokens","rates":{"input":"100","output":"500"}}`)}
			if tc.missingPrice {
				text.Price = json.RawMessage(`{"version":"text-p","status":"usage_dependent","rate_unit":"usage_dependent","rates":{}}`)
			}
			image := studioNativeFixtureModel(t, "openai.image.generate")
			var imageProfile map[string]any
			_ = json.Unmarshal(image.MediaGenerationProfile, &imageProfile)
			variant := imageProfile["variants"].([]any)[0].(map[string]any)
			variant["media_generation_v1"] = !tc.unavailableMedia
			native := variant["native_request_variant"].(map[string]any)
			props := native["request_schema"].(map[string]any)["properties"].(map[string]any)
			flat := variant["specifications_schema"].(map[string]any)["properties"].(map[string]any)
			bindings := variant["parameter_bindings"].(map[string]any)
			for k, schema := range map[string]any{"size": map[string]any{"type": "string", "enum": []string{"16:9"}}, "n": map[string]any{"type": "integer", "minimum": 1, "maximum": 1}} {
				props[k], flat["/"+k], bindings["/"+k] = schema, schema, "/"+k
			}
			native["defaults"].(map[string]any)["size"] = "16:9"
			variant["defaults"].(map[string]any)["/size"] = "16:9"
			image.MediaGenerationProfile, _ = json.Marshal(imageProfile)
			image.Price = json.RawMessage(`{"version":"price-1","status":"available","usage_schema":{"image_count":{"type":"number","unit":"count"}},"display_items":[{"basis":"unit","amount":"25","rate_unit":"count","dimension":"image_count","specification":{}}]}`)
			video := studioNativeFixtureModel(t, "modelark.video")
			video.ModelName = "video-model"
			video.MediaGenerationProfile = json.RawMessage(strings.ReplaceAll(string(video.MediaGenerationProfile), "image-model", "video-model"))
			var videoProfile map[string]any
			_ = json.Unmarshal(video.MediaGenerationProfile, &videoProfile)
			videoProfile["variants"].([]any)[0].(map[string]any)["media_generation_v1"] = !tc.unavailableMedia
			video.MediaGenerationProfile, _ = json.Marshal(videoProfile)
			source, _ := json.Marshal(map[string]any{"success": true, "data": map[string]any{"items": []platformclient.Model{text, image, video}}})
			previews, otherWrites := 0, 0
			var reads, fullReads, summaries atomic.Int64
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if catalogtest.Route(r.URL.Path) {
					reads.Add(1)
					if strings.HasSuffix(r.URL.Path, "/model-catalog/summaries") {
						summaries.Add(1)
					}
					if strings.HasSuffix(r.URL.Path, "/models") {
						fullReads.Add(1)
					}
					catalogtest.Write(t, w, r, source)
					return
				}
				if r.Method != "POST" || !strings.HasSuffix(r.URL.Path, "/media/price-preview") {
					otherWrites++
					w.WriteHeader(500)
					return
				}
				previews++
				var in platformclient.MediaPriceEstimateRequest
				_ = json.NewDecoder(r.Body).Decode(&in)
				if in.Model != video.ModelName {
					t.Error("known image unit should not need preview")
				}
				points := "20"
				_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": platformclient.MediaPriceEstimate{State: "available", Model: in.Model, ModelType: "video", VariantID: in.VariantID, PriceVersion: in.ExpectedPriceVersion, CapabilityRevision: in.ExpectedCapabilityRevision, ConnectionRevision: in.ExpectedConnectionRevision, Unit: "points", Points: &points}})
			}))
			t.Cleanup(server.Close)
			client, err := platformclient.NewClient(platformclient.Config{Origin: server.URL, Product: "studio", ProductKey: "fixture.secret", AllowedSessionHosts: []string{"studio.example"}, AllowedOrigins: []string{"https://studio.example"}})
			if err != nil {
				t.Fatal(err)
			}
			s := &Service{studioPlatform: &platformintegration.Gateway{Client: client}}
			choice := func(name string) DramaModelChoice {
				return DramaModelChoice{ChannelID: StudioPlatformChannelID, ModelKey: name}
			}
			settings := (DramaSettings{Models: DramaModels{Text: choice("text"), Image: choice(image.ModelName), Video: choice(video.ModelName)}, EpisodeMode: DramaEpisodeModeChapter, VideoResolution: "1080p"}).normalized()
			pub := studioCatalogPublicModel(video, nil)
			var caps ModelCapabilityConfig
			raw, _ := json.Marshal(pub.CapabilityConfig)
			_ = json.Unmarshal(raw, &caps)
			profile, err := dramaProfileFromCapability(&caps)
			if err != nil {
				t.Fatal(err)
			}
			req := DramaEstimateRequest{ChapterCount: 2, WordCount: 5000, Settings: settings}
			work, err := estimateDramaWork(req, settings, settings.Models, profile)
			if err != nil {
				t.Fatal(err)
			}
			got, _, err := s.studioPriceDramaEstimate(t.Context(), platformclient.SessionContext{Host: "studio.example", Origin: "https://studio.example", Cookie: "test=estimate"}, "user", req, settings, profile, work, nil, newDramaEstimatePrices())
			wantPreviews := 1
			if tc.unavailableMedia {
				wantPreviews = 0
			}
			if err != nil || otherWrites != 0 || previews != wantPreviews {
				t.Fatalf("estimate: %+v error=%v previews=%d unexpected=%d", got, err, previews, otherWrites)
			}
			if tc.unavailableMedia {
				if got.Priced || got.MinMicrocredits != 0 || got.MaxMicrocredits != 0 || got.SampleMicrocredit != 0 || got.Episodes != 2 || got.Videos != 24 {
					t.Fatalf("unavailable media must keep work counts without a price: %+v", got)
				}
				if strings.Count(got.Note, image.ModelName) != 1 || strings.Count(got.Note, video.ModelName) != 1 || !strings.Contains(got.Note, "暂不可用于 Drama 制作") || !strings.Contains(got.Note, "可先保存草稿") || strings.Contains(got.Note, "请手动填写预算上限") {
					t.Fatalf("unavailable contract confused with missing price or duplicated: %s", got.Note)
				}
			} else if tc.missingPrice {
				if got.Priced || got.MaxMicrocredits != 0 || !strings.Contains(got.Note, "尚无法完整估价") {
					t.Fatalf("partial quote advertised as whole budget: %+v", got)
				}
			} else if !got.Priced || got.Episodes != 2 || got.Videos != 24 || got.TextCalls != 27 || got.MinMicrocredits != 752105880 || got.MaxMicrocredits != 1169942480 || got.SampleMicrocredit != 568923100 || got.Breakdown == nil || got.Breakdown.Text != "55.6732" || got.Breakdown.Total != "835.6732" {
				t.Fatalf("expected 1250 input tokens for extraction, 625 per episode and 53 per prompt: %+v", got)
			}
			if tc.unavailableMedia {
				unavailable, _, err := s.StudioDramaEstimate(t.Context(), platformclient.SessionContext{Host: "studio.example", Origin: "https://studio.example", Cookie: "test=unsupported"}, "user", req)
				if err != nil || unavailable.Priced || unavailable.Videos != got.Videos || !strings.Contains(unavailable.Note, "暂不可用于") {
					t.Fatalf("saved unsupported model lost its work count: %+v %v", unavailable, err)
				}
			}
			if tc.name == "complete" {
				session := platformclient.SessionContext{Host: "studio.example", Origin: "https://studio.example", Cookie: "test=estimate"}
				// A direct project link can price its saved choices before the picker arrives.
				first, _, err := s.StudioDramaEstimate(t.Context(), session, "user", req)
				if err != nil || first.MaxMicrocredits != got.MaxMicrocredits || fullReads.Load() != 0 {
					t.Fatalf("unexpected full catalog reads=%d or different price: %+v %v", fullReads.Load(), first, err)
				}
				cold, quotes := reads.Load(), previews
				req.ChapterCount = 25
				next, _, err := s.StudioDramaEstimate(t.Context(), session, "user", req)
				if err != nil || !next.Priced || next.MaxMicrocredits <= first.MaxMicrocredits || reads.Load() != cold || previews != quotes || otherWrites != 0 {
					t.Fatalf("repeated upstream reads or stale amount: %v", err)
				}
				// An ordinary interactive session already has the exact versions from
				// its text domain and media delta. No general or filtered summaries.
				session.Cookie = "test=picker"
				s.rememberDramaTextVersions(t.Context(), session, "user", platformclient.ModelSummaryPage{CatalogRevision: "text-1", Items: []platformclient.ModelSummary{{Model: text, PriceVersion: "text-p", TextCapabilityComplete: true}}})
				delta := platformclient.MediaPickerDelta{Revision: "media-1"}
				for _, model := range []platformclient.Model{image, video} {
					delta.Upsert = append(delta.Upsert, platformclient.MediaPickerItem{Submission: "workbench", ModelName: model.ModelName, ModelType: model.ModelType, Price: model.Price, CapabilityRevision: strings.Repeat("a", 64), ConnectionRevision: 7})
				}
				s.rememberDramaPickerVersions(t.Context(), session, "user", delta)
				start, prior := reads.Load(), summaries.Load()
				warm, _, err := s.StudioDramaEstimate(t.Context(), session, "user", req)
				if err != nil || warm.MaxMicrocredits != next.MaxMicrocredits || summaries.Load() != prior || reads.Load() != start+2 || fullReads.Load() != 0 {
					t.Fatalf("picker price mismatch: reads=%d summaries=%d err=%v", reads.Load()-start, summaries.Load()-prior, err)
				}
				delta.Revision = "media-2"
				delta.Upsert[1].Price = json.RawMessage(`{"version":"price-changed"}`)
				s.rememberDramaPickerVersions(t.Context(), session, "user", delta)
				if bad, _, err := s.StudioDramaEstimate(t.Context(), session, "user", req); err == nil || bad.Priced {
					t.Fatal("stale price reused after picker revision change")
				}
				cold, quotes = reads.Load(), previews
				session.Cookie = "test=another"
				if _, _, err := s.StudioDramaEstimate(t.Context(), session, "user", req); err != nil || reads.Load() == cold || previews == quotes {
					t.Fatal("unrelated sessions shared prices", err)
				}
			}
		})
	}
}

func selectedModelPrice(t *testing.T, selected platformintegration.ModelSelection) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(selected.Price)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestStudioDramaEstimateRoundingAndUnknownUsage(t *testing.T) {
	for _, tc := range []struct {
		points string
		want   int64
		ok     bool
	}{{"0", 0, true}, {"1.0000001", 1000001, true}, {"0.00000001", 1, true}, {"9007199254.740991", 9007199254740991, true}, {"9007199254.740992", 0, false}, {"-1", 0, false}} {
		amount, _ := new(big.Rat).SetString(tc.points)
		if got, ok := studioDramaEstimateMicrocredits(amount); got != tc.want || ok != tc.ok {
			t.Errorf("%s => %d,%t", tc.points, got, ok)
		}
	}
	facts := studioDramaMediaEstimateFacts("video", []byte(`{"duration":8,"metadata":{"resolution":"720p","aspect_ratio":"9:16","generate_audio":false}}`))
	if _, invented := facts["completion_tokens"]; invented || !reflect.DeepEqual(facts, map[string]any{"call": 1, "requests": 1, "seconds": float64(8), "resolution": "720p", "aspect_ratio": "9:16", "generate_audio": false, "video_input": "none"}) {
		t.Fatalf("incorrect planning facts: %#v", facts)
	}
}
