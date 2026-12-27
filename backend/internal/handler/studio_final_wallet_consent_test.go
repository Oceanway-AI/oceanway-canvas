package handler

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func seedStudioWalletConsentTask(t *testing.T, f *studioFixture, task model.Task) {
	t.Helper()
	// Ordinary historical media generation also persisted this owner-scoped
	// execution record atomically; a Task alone is not a valid recovery fixture.
	created, err := repository.NewStudio(f.db).RegisterStudioGeneration(model.StudioExecution{TaskID: task.ID, UserID: task.UserID, CommandID: task.PlatformGenerationRequest, IntentHash: "wallet-consent-fixture", State: "generation_v1"}, &task)
	if err != nil || !created {
		t.Fatalf("register original wallet task: created=%v error=%v", created, err)
	}
}

func TestStudioHistoricalWalletConsent(t *testing.T) {
	f := newStudioFixture(t)
	const id = "old-capped-video"
	task := model.Task{ID: id, UserID: "101", Type: "canvas_video", Provider: "platform", Status: model.TaskStatusRunning,
		PlatformGenerationRequest: "original-command", ProviderRequestID: "original-task", PlatformRevision: 1, ResultJSON: `{"fundsState":"reserved"}`}
	seedStudioWalletConsentTask(t, f, task)
	state, writes := "required", 0
	f.execution = func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "platform_session=alice" || r.Header.Get("X-Platform-Product-Key") != "fixture.secret" {
			t.Fatal("missing original payer and product")
		}
		switch {
		case r.Method == "GET" && r.URL.Path == "/internal/products/v1/media-generations/original-command":
			_ = json.NewEncoder(w).Encode(map[string]any{"request_id": "original-command", "task_id": "original-task", "operation_id": "original-operation", "revision": 1, "execution_state": "succeeded", "funds_state": "reserved", "outputs": []any{}, "final_wallet_consent": map[string]string{"state": state, "total_points": "25.1234"}})
		case r.Method == "POST" && r.URL.Path == "/internal/products/v1/media-generations/original-command/final-wallet-consent":
			var in map[string]string
			if json.NewDecoder(r.Body).Decode(&in) != nil || in["task_id"] != "original-task" || in["operation_id"] != "original-operation" || in["total_points"] != "25.1234" {
				t.Error("unexpected final consent")
			}
			writes++
			state = "recorded"
			w.WriteHeader(204)
		default:
			t.Errorf("unexpected call %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
		}
	}
	const url, cookie = "/api/tasks/" + id, "platform_session=alice"
	const exact = `{"totalPoints":"25.1234"}`
	confirm := url + "/final-wallet-consent"
	detail := f.request(t, "GET", url, cookie, "", 200).Body.String()
	f.request(t, "POST", confirm, "platform_session=bob", exact, 404)
	f.request(t, "POST", confirm, cookie, `{"totalPoints":"4e0"}`, 400)
	if !strings.Contains(detail, `"finalWalletConsent":{"state":"required","totalPoints":"25.1234"}`) {
		t.Fatalf("missing authoritative consent from detail %s", detail)
	}
	f.request(t, "POST", confirm, cookie, `{"totalPoints":"0.1234"}`, 409)
	f.request(t, "POST", confirm, cookie, exact, 200)
	f.request(t, "POST", confirm, cookie, exact, 200)
	if writes != 1 || state != "recorded" {
		t.Fatalf("confirmation not recorded exactly once: writes=%d state=%s", writes, state)
	}
	// The first detail read sets the original-request polling deadline.
	// Advance only this fixture to the next permitted read without sleeping.
	if err := f.db.Model(&model.Task{}).Where("id = ?", id).Update("next_poll_at", nil).Error; err != nil {
		t.Fatal(err)
	}
	if got := f.request(t, "GET", url, cookie, "", 200).Body.String(); !strings.Contains(got, `"finalWalletConsent":{"state":"recorded","totalPoints":"25.1234"}`) || writes != 1 {
		t.Fatalf("confirmation was not recovered from original task: %s writes=%d", got, writes)
	}
}

func TestStudioNativeWalletConsent(t *testing.T) {
	for _, lost := range []bool{false, true} {
		t.Run(map[bool]string{false: "confirmed", true: "lost-ack"}[lost], func(t *testing.T) {
			f := newStudioFixture(t)
			const id = "native-capped-video"
			task := model.Task{ID: id, UserID: "101", Type: "canvas_video", Provider: "platform", Status: model.TaskStatusRunning,
				PlatformGenerationRequest: "native-command", ProviderRequestID: "native-task", PlatformRevision: 1, ResultJSON: `{}`}
			seedStudioWalletConsentTask(t, f, task)
			state, writes := "required", 0
			f.execution = func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Cookie") != "platform_session=alice" || r.Header.Get("X-Platform-Product-Key") != "fixture.secret" {
					t.Error("missing original payer and product")
				}
				switch {
				case r.Method == "GET" && r.URL.Path == "/internal/products/v1/media-generations/native-command":
					_ = json.NewEncoder(w).Encode(map[string]any{"request_id": "native-command", "task_id": "native-task", "revision": 1, "execution_state": "succeeded", "outputs": []any{}, "retry_after_ms": 2500,
						"final_wallet_consent": map[string]string{"state": state, "total_points": "25.1234", "price_version": "frozen-original-price"}})
				case r.Method == "POST" && r.URL.Path == "/internal/products/v1/media-generations/native-command/final-wallet-consent":
					var input map[string]string
					if err := json.NewDecoder(r.Body).Decode(&input); err != nil || len(input) != 3 || input["task_id"] != "native-task" || input["price_version"] != "frozen-original-price" || input["total_points"] != "25.1234" {
						t.Errorf("incorrect original Task confirmation: %+v %v", input, err)
					}
					writes++
					state = "recorded"
					if lost {
						w.WriteHeader(http.StatusServiceUnavailable)
						return
					}
					w.WriteHeader(http.StatusNoContent)
				default:
					t.Errorf("unexpected generation/replay: %s %s", r.Method, r.URL.Path)
					w.WriteHeader(404)
				}
			}
			const path, cookie = "/api/tasks/" + id, "platform_session=alice"
			const body = `{"totalPoints":"25.1234"}`
			detail := f.request(t, "GET", path, cookie, "", 200).Body.String()
			if !strings.Contains(detail, `"finalWalletConsent":{"state":"required","totalPoints":"25.1234"}`) {
				t.Fatalf("native bill missing from actual task response: %s", detail)
			}
			f.request(t, "POST", path+"/final-wallet-consent", "platform_session=bob", body, 404)
			f.request(t, "POST", path+"/final-wallet-consent", cookie, `{"totalPoints":"25.1233"}`, 409)
			status := http.StatusOK
			if lost {
				status = http.StatusServiceUnavailable
			}
			f.request(t, "POST", path+"/final-wallet-consent", cookie, body, status)
			f.restart()
			f.router = gin.New()
			if err := RegisterStudioAPI(f.router.Group("/api"), f.svc); err != nil {
				t.Fatal(err)
			}
			f.request(t, "POST", path+"/final-wallet-consent", cookie, body, 200)
			if writes != 1 {
				t.Fatalf("confirmation posted %d times", writes)
			}
		})
	}
}

func TestStudioWalletConsentRequiresOriginalExecutionScope(t *testing.T) {
	for _, kind := range []string{"missing-execution", "drama-root"} {
		t.Run(kind, func(t *testing.T) {
			f := newStudioFixture(t)
			task := model.Task{ID: "guarded-video", UserID: "101", Type: "canvas_video", Provider: "platform", Status: model.TaskStatusRunning, PlatformGenerationRequest: "guarded-command", ProviderRequestID: "guarded-task", PlatformRevision: 1, ResultJSON: `{"fundsState":"reserved"}`}
			if err := f.db.Create(&task).Error; err != nil {
				t.Fatal(err)
			}
			status := http.StatusInternalServerError
			if kind == "drama-root" {
				if err := f.db.Create(&model.StudioExecution{TaskID: task.ID, UserID: task.UserID, CommandID: task.PlatformGenerationRequest, State: "generation_v1", DramaProjectID: "original-drama"}).Error; err != nil {
					t.Fatal(err)
				}
				status = http.StatusConflict
			}
			calls := 0
			f.execution = func(w http.ResponseWriter, r *http.Request) {
				calls++
				t.Errorf("invalid execution reached payer/provider: %s %s", r.Method, r.URL.Path)
				w.WriteHeader(500)
			}
			path := "/api/tasks/" + task.ID
			f.request(t, "GET", path, "platform_session=alice", "", status)
			f.request(t, "POST", path+"/final-wallet-consent", "platform_session=alice", `{"totalPoints":"25.1234"}`, status)
			if calls != 0 {
				t.Fatal("missing/rooted execution fell back to ordinary personal wallet")
			}
		})
	}
}
