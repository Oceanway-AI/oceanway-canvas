package app

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platformintegration"
)

func TestStudioTerminalReceiptReadsPreserveWorksAndNeverDispatch(t *testing.T) {
	s, db, _, _ := creationTestService(t)
	if err := db.AutoMigrate(&model.StudioExecution{}); err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"model":"fixture","messages":[]}`)
	fingerprint := fmt.Sprintf("%x", sha256.Sum256(append([]byte("openai-chat\x00"), body...)))
	reads, writes := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writes++
			w.WriteHeader(500)
			return
		}
		reads++
		if r.URL.Path == "/internal/products/v1/media-generations/media-original" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(platformclient.MediaGeneration{RequestID: "media-original", TaskID: "platform-media-original", Revision: 1, Outputs: []platformclient.MediaGenerationOutput{}, ExecutionState: "failed", FundsState: "released", Error: &platformclient.MediaFailure{Code: "media_failure_unknown", Stage: "failed_after_dispatch", Category: "unknown", Source: "unknown", Message: "连接模型服务失败，请求未能正常完成。", Recovery: platformclient.MediaRecoveryAction{Action: "none", Availability: "unavailable"}}})
			return
		}
		id := strings.TrimPrefix(r.URL.Path, "/internal/relay/text-requests/")
		receipt := platformclient.TextRecovery{Version: "oceanway.text-request.v1", RequestID: id, TaskID: "platform-original", Protocol: "openai-chat", Fingerprint: fingerprint, Status: "ready", Ready: true, FundsState: "settled", SettledPoints: "1.2346"}
		if id == "pending" {
			receipt.FundsState, receipt.SettledPoints = "pending", ""
		}
		if id == "foreign" {
			receipt.Fingerprint = strings.Repeat("0", 64)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": receipt})
	}))
	defer server.Close()
	env := map[string]string{"STUDIO_PLATFORM_ORIGIN": server.URL, "STUDIO_PLATFORM_PRODUCT_KEY": "fixture.secret", "STUDIO_PUBLIC_ORIGIN": "https://studio.example.test", "STUDIO_PLATFORM_SESSION_HOSTS": "studio.example.test", "STUDIO_PLATFORM_ALLOWED_ORIGINS": "https://studio.example.test"}
	var err error
	s.studioPlatform, err = platformintegration.NewGatewayFromEnv(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	auth, err := s.encryptSettingSecret("exb_" + strings.Repeat("a", 48))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"settled", "pending", "foreign"} {
		task := model.Task{ID: id, UserID: "owner", ProjectID: "work", Provider: "platform", Type: "canvas_text", Status: model.TaskStatusSucceeded, Prompt: "preserved source", ResultJSON: `{"text":"preserved result","usage":{"totalTokens":123},"sourceVersion":9007199254740993}`}
		envelope, err := s.encryptStudioValue(studioExecutionEnvelope{Task: task, Selection: platformintegration.ModelSelection{Kind: "text", NativeEndpoint: platformintegration.NativeEndpoint{Protocol: "openai-chat"}}, RequestID: id, Body: body})
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range []any{&task, &model.StudioExecution{TaskID: id, UserID: "owner", CommandID: id, State: "completed", Released: true, EnvelopeEncrypted: envelope, AuthorizationEncrypted: auth}} {
			if err := db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
		if err := s.refreshStudioTaskReceipt(t.Context(), &task); err != nil {
			t.Fatal(err)
		}
		got, _ := s.repo.TaskForUser("owner", id)
		var result map[string]any
		_ = json.Unmarshal([]byte(got.ResultJSON), &result)
		if got.Status != model.TaskStatusSucceeded || got.Prompt != "preserved source" || result["text"] != "preserved result" || got.NextPollAt != nil || !strings.Contains(got.ResultJSON, "9007199254740993") {
			t.Fatal("receipt changed execution or work")
		}
		view := dramaJobTaskView(got, nil)
		switch id {
		case "settled":
			if view.SettledPoints != "1.2346" || view.FundsState != "settled" {
				t.Fatalf("bill missing: %+v", view)
			}
		case "pending":
			if view.SettledPoints != "" || view.FundsState != "pending" {
				t.Fatal("pending bill fabricated")
			}
		case "foreign":
			if view.SettledPoints != "" || view.FundsState != "" {
				t.Fatal("foreign original accepted")
			}
		}
		if id != "foreign" {
			if err := s.refreshStudioTaskReceipt(t.Context(), got); err != nil {
				t.Fatal(err)
			}
		}
	}
	diagnostic := model.TaskExecutionDiagnostic{Code: "media_failure_unknown", Phase: "failed_after_dispatch", TaskSubmitted: true, SubmissionOutcome: "submitted", RetryClass: "recover_original", RecoveryAction: "none", RecoveryAvailability: "unavailable", SafeMessage: "原因待确认：媒体请求失败。"}
	raw, _ := json.Marshal(diagnostic)
	media := model.Task{ID: "media", UserID: "owner", Provider: "platform", Type: "canvas_image", Status: model.TaskStatusFailed, PlatformGenerationRequest: "media-original", Error: diagnostic.SafeMessage, ExecutionDiagnosticJSON: string(raw), ResultJSON: `{"executionState":"failed","fundsState":"released"}`}
	for _, row := range []any{&media, &model.StudioExecution{TaskID: media.ID, UserID: media.UserID, CommandID: media.ID, State: "completed", Released: true, AuthorizationEncrypted: auth}} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := s.refreshStudioTaskReceipt(t.Context(), &media); err != nil {
		t.Fatal(err)
	}
	view := dramaJobTaskView(&media, nil)
	gotDiagnostic := taskExecutionDiagnostic(&media)
	if !strings.Contains(view.Error, "连接模型服务失败") || view.FundsState != "released" || view.FailureStage != diagnostic.Phase || view.FailureCode != diagnostic.Code || gotDiagnostic.RetryClass != diagnostic.RetryClass || studioMediaFailureAllowsNewRequest(&media) {
		t.Fatalf("failure details changed execution/funding/retry facts: %+v", view)
	}
	if reads != 4 || writes != 0 {
		t.Fatalf("reads=%d writes=%d", reads, writes)
	}
	var tasks, jobs int64
	db.Model(&model.Task{}).Count(&tasks)
	db.Model(&model.DramaJob{}).Count(&jobs)
	if tasks != 4 || jobs != 0 {
		t.Fatal("receipt read scheduled new work")
	}
}
