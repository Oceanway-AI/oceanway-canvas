package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platformintegration"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/testdb"
)

func TestStudioGenerationMissingOriginalStopsAutomaticQueriesWithoutRegeneration(t *testing.T) {
	s, db := newTimelineTaskTestService(t)
	var reads, writes atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writes.Add(1)
		} else {
			reads.Add(1)
		}
		w.WriteHeader(404)
		_, _ = w.Write([]byte(`{"error":{"code":"request_not_found","message":"Not Found"}}`))
	}))
	defer server.Close()
	client, err := platformclient.NewClient(platformclient.Config{Origin: server.URL, Product: "studio", ProductKey: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	s.studioPlatform = &platformintegration.Gateway{Client: client}
	started := time.Now().Add(-25 * time.Hour)
	diagnostic := `{"code":"media_submit_http_503","phase":"submission","taskSubmitted":false,"submissionOutcome":"unknown","retryClass":"recover_original"}`
	task := model.Task{ID: "original-task", UserID: "owner", Provider: "platform", Type: "canvas_video", Status: model.TaskStatusRunning, PlatformGenerationRequest: "original-request", StartedAt: &started, ExecutionDiagnosticJSON: diagnostic}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	auth := platformclient.MediaGenerationAuth{Execution: &platformclient.ExecutionContext{Authorization: "exb_" + strings.Repeat("a", 48)}}
	for i := 0; i < 20; i++ {
		fresh, err := s.repo.Task(task.ID)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = s.readStudioGenerationReceipt(context.Background(), fresh, auth)
	}
	fresh, err := s.repo.Task(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reads.Load() != 1 || writes.Load() != 0 {
		t.Fatalf("unresolved original must stop, never POST: GET=%d POST=%d", reads.Load(), writes.Load())
	}
	if fresh.Status != model.TaskStatusRunning || fresh.CompletedAt != nil || fresh.PlatformGenerationRequest != task.PlatformGenerationRequest || fresh.ResultJSON != "" {
		t.Fatal("unknown original was falsely finalized, replaced, or assigned a bill")
	}
	var d map[string]any
	if err := json.Unmarshal([]byte(fresh.ExecutionDiagnosticJSON), &d); err != nil {
		t.Fatal(err)
	}
	if d["submissionOutcome"] != "unknown" || fresh.Stage != "原请求状态待核对" {
		t.Fatalf("must expose retained uncertainty: %s %s", fresh.Stage, fresh.ExecutionDiagnosticJSON)
	}
}

func originalQueryFixture(t *testing.T, handler http.HandlerFunc) (*Service, *gorm.DB, model.Task, platformclient.MediaGenerationAuth) {
	t.Helper()
	s, db := newTimelineTaskTestService(t)
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, err := platformclient.NewClient(platformclient.Config{Origin: server.URL, Product: "studio", ProductKey: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	s.studioPlatform = &platformintegration.Gateway{Client: client}
	started := time.Now()
	task := model.Task{ID: "original-task", UserID: "owner", Provider: "platform", Type: "canvas_video", Status: model.TaskStatusRunning, PlatformGenerationRequest: "original-request", StartedAt: &started}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	return s, db, task, platformclient.MediaGenerationAuth{Execution: &platformclient.ExecutionContext{Authorization: "exb_" + strings.Repeat("a", 48)}}
}

func TestStudioGenerationQueryFailureLimitAndHealthyReset(t *testing.T) {
	var reads int
	healthy := false
	s, db, task, auth := originalQueryFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Error("reconciliation must never dispatch")
		}
		reads++
		if healthy {
			_ = json.NewEncoder(w).Encode(map[string]any{"request_id": "original-request", "task_id": "provider-original", "revision": 1, "execution_state": "running", "funds_state": "reserved", "outputs": []any{}, "retry_after_ms": 5000})
		} else {
			w.WriteHeader(503)
		}
	})
	read := func() error {
		past := time.Now().Add(-time.Second)
		if err := db.Model(&task).Update("next_poll_at", past).Error; err != nil {
			t.Fatal(err)
		}
		fresh, err := s.repo.Task(task.ID)
		if err != nil {
			t.Fatal(err)
		}
		_, err = s.readStudioGenerationReceipt(context.Background(), fresh, auth)
		return err
	}
	for i := 0; i < 3; i++ {
		_ = read()
	}
	healthy = true
	if err := read(); err != nil {
		t.Fatal(err)
	}
	fresh, _ := s.repo.Task(task.ID)
	if strings.Contains(fresh.ExecutionDiagnosticJSON, "originalQueryFailures") {
		t.Fatal("healthy receipt retained failure streak")
	}
	healthy = false
	for i := 0; i < 10; i++ {
		_ = read()
	}
	if err := read(); err != errStudioGenerationReadDeferred {
		t.Fatalf("expected persistent pause, got %v", err)
	}
	if reads != 14 {
		t.Fatalf("query cap/reset lost: reads=%d", reads)
	}
	fresh, _ = s.repo.Task(task.ID)
	if fresh.Status != model.TaskStatusRunning || studioMediaFailureAllowsNewRequest(fresh) {
		t.Fatal("unknown query authorized replacement")
	}
}

func TestStudioGenerationLateQueryFailureCannotOverwriteTerminalReceipt(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	s, db, task, auth := originalQueryFixture(t, func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-release
		w.WriteHeader(503)
	})
	done := make(chan struct{})
	go func() { defer close(done); _, _ = s.readStudioGenerationReceipt(context.Background(), &task, auth) }()
	<-entered
	now := time.Now()
	if err := db.Model(&model.Task{}).Where("id=?", task.ID).Updates(map[string]any{"platform_revision": 2, "status": model.TaskStatusSucceeded, "stage": "生成完成", "completed_at": now, "execution_diagnostic_json": ""}).Error; err != nil {
		t.Fatal(err)
	}
	close(release)
	<-done
	fresh, err := s.repo.Task(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.Status != model.TaskStatusSucceeded || fresh.PlatformRevision != 2 || fresh.ExecutionDiagnosticJSON != "" || fresh.Stage != "生成完成" {
		t.Fatal("late query failure corrupted terminal receipt")
	}
}

func TestStudioGenerationQueryBackoffSurvivesIndependentServiceAndConcurrentReads(t *testing.T) {
	s, db := newTimelineTaskTestService(t)
	var reads atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reads.Add(1)
		time.Sleep(20 * time.Millisecond)
		w.WriteHeader(503)
	}))
	defer server.Close()
	client, err := platformclient.NewClient(platformclient.Config{Origin: server.URL, Product: "studio", ProductKey: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	s.studioPlatform = &platformintegration.Gateway{Client: client}
	otherDB, err := testdb.Reopen(t, db)
	if err != nil {
		t.Fatal(err)
	}
	other := &Service{repo: repository.New(otherDB), studioPlatform: s.studioPlatform}
	started := time.Now()
	task := model.Task{ID: "original-task", UserID: "owner", Provider: "platform", Type: "canvas_video", Status: model.TaskStatusRunning, PlatformGenerationRequest: "original-request", StartedAt: &started}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	auth := platformclient.MediaGenerationAuth{Execution: &platformclient.ExecutionContext{Authorization: "exb_" + strings.Repeat("a", 48)}}
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			svc := s
			if i%2 == 0 {
				svc = other
			}
			fresh, e := svc.repo.Task(task.ID)
			if e != nil {
				t.Error(e)
				return
			}
			_, _ = svc.readStudioGenerationReceipt(context.Background(), fresh, auth)
		}(i)
	}
	wg.Wait()
	fresh, err := other.repo.Task(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = other.readStudioGenerationReceipt(context.Background(), fresh, auth)
	if reads.Load() != 1 {
		t.Fatalf("concurrent clients/restart bypassed persistent query backoff: %d", reads.Load())
	}
	fresh, err = other.repo.Task(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.NextPollAt == nil || !fresh.NextPollAt.After(time.Now()) || fresh.Status != model.TaskStatusRunning {
		t.Fatalf("missing persistent backoff: %+v", fresh.NextPollAt)
	}
}
