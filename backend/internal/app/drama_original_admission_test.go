package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

const admissionProject = "preview-project"
const admissionJob = "original-job"
const admissionTask = "original-task"

func pausedDramaFixture(t *testing.T, responder http.HandlerFunc) (*Service, *gorm.DB, platformclient.SessionContext, *dramaPreviewProvider) {
	t.Helper()
	s, db, session, provider, _ := newDramaProductionCommandFixtureForProduct(t, model.ProjectHomeDrama)
	root, err := s.repo.StudioExecution("1", admissionProject)
	if err != nil {
		t.Fatal(err)
	}
	cmd := platformclient.MediaCommand{RequestID: "studio-" + admissionTask, ProductTaskID: admissionProject, Model: "image-model", VariantID: "v1", ReceiptContract: platformclient.MediaTaskFundingReceiptV1, NativeRequest: json.RawMessage(`{"prompt":"original"}`), Consumption: &platformclient.MediaGenerationConstraints{ExpectedPriceVersion: "price", ExpectedCapabilityRevision: "cap", ExpectedConnectionRevision: 1}}
	wire, _ := json.Marshal(cmd)
	d, _ := json.Marshal(model.TaskExecutionDiagnostic{Code: "media_submit_http_503", Phase: "submission", SubmissionOutcome: "unknown", RetryClass: "recover_original", DiagnosticID: admissionTask, OriginalQueryPaused: true, OriginalQueryFailures: 10})
	task := model.Task{ID: admissionTask, PlatformProduct: model.ProjectHomeDrama, UserID: "1", ProjectID: admissionProject, Type: "canvas_image", Provider: "platform", Model: cmd.Model, Status: model.TaskStatusRunning, PlatformGenerationRequest: cmd.RequestID, ExecutionDiagnosticJSON: string(d)}
	frozen, err := s.freezeMediaOrigin(s.repo, &task, admissionProject, &cmd)
	if err != nil {
		t.Fatal(err)
	}
	limit := 3
	job := model.DramaJob{RetryLimit: &limit, ID: admissionJob, ProjectID: admissionProject, Kind: model.DramaJobCastImage, CastID: "preview-cast", Status: model.DramaJobRunning, TaskID: task.ID, PayloadJSON: `{"revision":2}`}
	ex := model.StudioExecution{UserID: "1", TaskID: task.ID, CommandID: cmd.RequestID, State: "generation_v1", IntentHash: fmt.Sprintf("%x", sha256.Sum256(wire)), EnvelopeEncrypted: frozen, AuthorizationEncrypted: root.AuthorizationEncrypted, Released: true}
	for _, o := range []any{&job, &task, &ex} {
		if e := db.Create(o).Error; e != nil {
			t.Fatal(e)
		}
	}
	want, _ := json.Marshal(cmd)
	provider.onAdmission.Store(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, _ := io.ReadAll(r.Body)
		resolve := r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/resolve-admission") && r.Header.Get("X-Platform-Run-Max-Points") == "auto" && string(want) == string(got)
		read := r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/"+cmd.RequestID) && len(got) == 0
		if (!resolve && !read) || r.Header.Get("Cookie") != "" || r.Header.Get("X-Platform-Execution-Authorization") != "exb_"+strings.Repeat("a", 48) {
			t.Error("unexpected authority or changed request")
		}
		responder(w, r)
	}))
	return s, db, session, provider
}

func TestOriginalDramaAdmissionConcurrent(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int64
	s, _, session, provider := pausedDramaFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			close(entered)
			<-release
		}
		w.WriteHeader(409)
		io.WriteString(w, `{"error":{"request_id":"studio-original-task","stage":"admission_rejected","code":"admission_closed"}}`)
	})
	reconcile := func(ctx context.Context) error {
		state, err := s.ReconcileOriginalDramaMedia(ctx, session, "1", admissionProject, admissionJob, admissionTask)
		if err == nil && state != "rejected" {
			return fmt.Errorf("unexpected state %s", state)
		}
		return err
	}
	done := make(chan error, 1)
	go func() { done <- reconcile(t.Context()) }()
	select {
	case <-entered:
	case err := <-done:
		t.Fatalf("first request did not reach the original resolver: %v", err)
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("timeout")
	}
	second := reconcile(t.Context())
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if second == nil || reconcile(t.Context()) == nil || calls.Load() != 1 || provider.otherWrites.Load() != 0 {
		t.Fatal("duplicate or new generation")
	}
	task, err := s.repo.Task(admissionTask)
	if err != nil || task.Status != model.TaskStatusFailed || task.PlatformRevision != 0 || task.ResultJSON != "" || retryableDramaMediaFailure(task) {
		t.Fatalf("unverified settlement or automatic retry: %v", err)
	}
	job, err := s.repo.DramaJob(admissionProject, admissionJob)
	if err != nil {
		t.Fatal(err)
	}
	if job.RetryLimit == nil || *job.RetryLimit != 3 {
		t.Fatal("refusal changed retry policy")
	}
	if err := (&dramaRun{s: s}).syncRunningJob(job); err != nil {
		t.Fatal(err)
	}
	cast, err := s.repo.DramaCast(admissionProject, job.CastID)
	if err != nil || job.Status != model.DramaJobFailed || cast.ImageStatus != model.DramaMediaFailed || job.AutoRetry != 0 || job.TaskID != admissionTask {
		t.Fatalf("failed to project durable rejection to the current cast: %v", err)
	}
	if _, mode, err := s.inspectOriginalDramaRetry(s.repo, "1", job); err != nil || mode != "regenerate" {
		t.Fatalf("manual retry route %q %v", mode, err)
	}
}

func TestOriginalDramaAdmissionRestartAndUnknown(t *testing.T) {
	var calls atomic.Int64
	replies := []struct {
		status int
		body   string
	}{
		{404, `{"error":{"code":"request_not_found"}}`},
		{409, `{"error":{"request_id":"other","stage":"admission_rejected","code":"admission_closed"}}`},
		{409, `{"error":{"request_id":"studio-original-task","stage":"admission_rejected","code":"idempotency_conflict"}}`},
		{503, `{"error":{"request_id":"studio-original-task","stage":"admission_rejected","code":"admission_closed"}}`},
		{200, `{"request_id":"studio-original-task","task_id":"original-native","revision":1,"execution_state":"running","outputs":[]}`},
	}
	s, db, session, provider := pausedDramaFixture(t, func(w http.ResponseWriter, r *http.Request) {
		i := calls.Add(1) - 1
		if i >= int64(len(replies)) {
			t.Error("unexpected automatic retry")
			w.WriteHeader(500)
			return
		}
		w.WriteHeader(replies[i].status)
		io.WriteString(w, replies[i].body)
	})
	before, err := s.repo.Task(admissionTask)
	if err != nil {
		t.Fatal(err)
	}
	detail, err := s.DramaJobDetail("1", admissionProject, admissionJob)
	if err != nil || len(detail.Attempts) != 1 || detail.Attempts[0].Task == nil || !detail.Attempts[0].Task.OriginalQueryPaused {
		t.Fatalf("missing single task action: %v", err)
	}
	if e := db.Model(&model.DramaJob{}).Where("id=?", admissionJob).Update("auto_retry", 1).Error; e != nil {
		t.Fatal(e)
	}
	if e := db.Model(&model.Task{}).Where("id=?", admissionTask).Update("next_poll_at", time.Now().Add(time.Minute)).Error; e != nil {
		t.Fatal(e)
	}
	// Recovery after process loss must ignore a still-held lease; expiry by
	// itself never permits a new submission or an automatic lookup.
	restarted := &Service{repo: s.repo, dataDir: s.dataDir, studioPlatform: s.studioPlatform, coordinator: s.coordinator, disablePiRuntime: true}
	check := func() (string, error) {
		return restarted.ReconcileOriginalDramaMedia(t.Context(), session, "1", admissionProject, admissionJob, admissionTask)
	}
	if _, err := check(); err == nil || calls.Load() != 0 {
		t.Fatal("active lease ignored")
	}
	if e := db.Model(&model.Task{}).Where("id=?", admissionTask).Update("next_poll_at", time.Now().Add(-time.Minute)).Error; e != nil {
		t.Fatal(e)
	}
	if ok, e := s.repo.ClaimStudioGenerationRead(before, time.Now()); e != nil || ok {
		t.Fatal("automatic query resumed")
	}
	for i := range replies {
		state, err := check()
		if err != nil || calls.Load() != int64(i+1) || provider.otherWrites.Load() != 0 {
			t.Fatalf("check %d, %s: %v", i, state, err)
		}
		task, err := s.repo.Task(admissionTask)
		if err != nil || task.NextPollAt != nil || task.PlatformGenerationRequest != before.PlatformGenerationRequest {
			t.Fatalf("lost original: %v", err)
		}
		job, e := s.repo.DramaJob(admissionProject, admissionJob)
		if e != nil || job.RetryLimit == nil || job.AutoRetry != 1 {
			t.Fatal("missing original retry policy")
		}
		if i < len(replies)-1 {
			if *job.RetryLimit != 3 {
				t.Fatal("unknown reply changed retry policy")
			}
			if state != "unresolved" || !pausedDramaAdmission(task) || task.ExecutionDiagnosticJSON != before.ExecutionDiagnosticJSON || dramaAdmissionAllowsManualRetry(task) {
				t.Fatalf("lookup %d changed uncertain state", i)
			}
		} else {
			if *job.RetryLimit != job.AutoRetry {
				t.Fatal("recovered attempt could schedule another paid generation")
			}
			if state != "accepted" || task.ProviderRequestID != "original-native" || task.PlatformRevision != 0 || task.ResultJSON != "" || task.ExecutionDiagnosticJSON != "" || task.Status != model.TaskStatusRunning {
				t.Fatal("expected original identity only until the next GET")
			}
			if ex, e := s.repo.StudioExecution("1", admissionTask); e != nil || ex.ResponseEncrypted != "" {
				t.Fatal("recovery prematurely stored receipt")
			}
			if claimed, e := s.repo.ClaimStudioGenerationRead(task, time.Now()); e != nil || !claimed {
				t.Fatal("original polling not restored")
			}
			if _, e := check(); e == nil || calls.Load() != int64(len(replies)) {
				t.Fatal("accepted task reopened")
			}
		}
	}
}

func TestOriginalDramaAdmissionBinding(t *testing.T) {
	for _, scenario := range []string{"other task", "other owner", "other workspace", "released root", "replaced grant", "missing origin", "legacy command", "changed command", "already accepted", "job replaced during call", "late lease", "new receipt during call"} {
		t.Run(scenario, func(t *testing.T) {
			var calls atomic.Int64
			var bound atomic.Pointer[gorm.DB]
			s, db, session, provider := pausedDramaFixture(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				db := bound.Load()
				var e error
				switch scenario {
				case "job replaced during call":
					e = db.Model(&model.DramaJob{}).Where("id=?", admissionJob).Update("task_id", "replacement").Error
				case "late lease":
					e = db.Model(&model.Task{}).Where("id=?", admissionTask).Update("next_poll_at", time.Now().Add(time.Minute)).Error
				case "new receipt during call":
					e = db.Model(&model.Task{}).Where("id=?", admissionTask).Updates(map[string]any{"platform_revision": 2, "provider_request_id": "original-native"}).Error
				default:
					t.Error("unauthorized check")
				}
				if e != nil {
					t.Error(e)
				}
				w.WriteHeader(409)
				io.WriteString(w, `{"error":{"request_id":"studio-original-task","stage":"admission_rejected","code":"admission_closed"}}`)
			})
			bound.Store(db)
			update := func(id, field string, value any) {
				t.Helper()
				if err := db.Model(&model.StudioExecution{}).Where("task_id=?", id).Update(field, value).Error; err != nil {
					t.Fatal(err)
				}
			}
			taskID, owner := admissionTask, "1"
			var want int64
			switch scenario {
			case "other task":
				taskID = "not-current"
			case "other owner":
				owner = "2"
			case "other workspace":
				root, e := s.readStudioDramaAuthority("1", admissionProject)
				if e != nil {
					t.Fatal(e)
				}
				root.Workspace = "other"
				value, e := s.encryptStudioValue(root)
				if e != nil {
					t.Fatal(e)
				}
				update(admissionProject, "envelope_encrypted", value)
			case "released root":
				update(admissionProject, "released", true)
			case "replaced grant":
				update(admissionTask, "authorization_encrypted", "different")
			case "missing origin":
				session.Origin = ""
			case "legacy command":
				ex, e := s.repo.StudioExecution("1", admissionTask)
				if e != nil {
					t.Fatal(e)
				}
				var cmd platformclient.MediaCommand
				if e := s.decryptStudioValue(ex.EnvelopeEncrypted, &cmd); e != nil {
					t.Fatal(e)
				}
				cmd.ProjectID = ""
				value, e := s.encryptStudioValue(cmd)
				if e != nil {
					t.Fatal(e)
				}
				update(admissionTask, "envelope_encrypted", value)
			case "changed command":
				update(admissionTask, "intent_hash", "invalid")
			case "already accepted":
				if err := db.Model(&model.Task{}).Where("id=?", admissionTask).Update("platform_revision", 1).Error; err != nil {
					t.Fatal(err)
				}
			default:
				want = 1
			}
			if _, err := s.ReconcileOriginalDramaMedia(t.Context(), session, owner, admissionProject, admissionJob, taskID); err == nil || calls.Load() != want || provider.otherWrites.Load() != 0 {
				t.Errorf("binding changed but check not blocked, calls=%d err=%v", calls.Load(), err)
			}
			task, e := s.repo.Task(admissionTask)
			if e != nil || task.Status != model.TaskStatusRunning || !taskExecutionDiagnostic(task).OriginalQueryPaused {
				t.Fatal("uncertain state overwritten")
			}
			if scenario == "new receipt during call" && (task.PlatformRevision != 2 || task.ProviderRequestID != "original-native") {
				t.Fatal("newer receipt overwritten")
			}
		})
	}
}

func TestOriginalDramaAdmissionManualRetryOnly(t *testing.T) {
	for _, code := range []string{"admission_closed", "run_quote_unavailable", "capacity_exceeded", "request_not_found", "idempotency_conflict"} {
		_, raw := studioAdmissionRejectionDiagnostic(admissionTask, platformclient.MediaFailure{Code: code, Stage: "admission_rejected", RequestID: "studio-" + admissionTask})
		task := model.Task{ID: admissionTask, PlatformProduct: model.ProjectHomeDrama, Provider: "platform", Type: "canvas_video", PlatformGenerationRequest: "studio-" + admissionTask, ProjectID: admissionProject, Status: model.TaskStatusFailed, ExecutionDiagnosticJSON: raw}
		if retryableDramaMediaFailure(&task) || dramaAdmissionAllowsManualRetry(&task) != (code == "admission_closed" || code == "run_quote_unavailable") {
			t.Fatalf("incorrect retry class for %s", code)
		}
		task.ResultJSON = `{"fundsState":"reserved"}`
		if dramaAdmissionAllowsManualRetry(&task) {
			t.Fatal("cannot replace a reservation")
		}
	}
}

func TestOriginalDramaAdmissionOrdinaryRejection(t *testing.T) {
	for _, code := range []string{"run_quote_unavailable", "admission_closed", "insufficient_quota"} {
		t.Run(code, func(t *testing.T) {
			s, _, _, provider := pausedDramaFixture(t, func(http.ResponseWriter, *http.Request) { t.Error("rejected request was submitted again") })
			task, e := s.repo.Task(admissionTask)
			if e != nil {
				t.Fatal(e)
			}
			f := &platformclient.MediaFailure{RequestID: task.PlatformGenerationRequest, Code: code, Stage: "admission_rejected"}
			err := &platformclient.MediaGenerationError{RequestID: task.PlatformGenerationRequest, Failure: f, RejectedBeforeDispatch: true}
			f.RequestID = "different-request"
			if known, e := s.studioGenerationRejection(task, err); known || e != nil {
				t.Fatal("incorrect request ID accepted")
			}
			f.RequestID = task.PlatformGenerationRequest
			if known, e := s.studioGenerationRejection(task, err); !known || e != nil {
				t.Fatalf("durable rejection lost: %v", e)
			}
			stored, e := s.repo.Task(admissionTask)
			if e != nil || stored.Status != model.TaskStatusFailed || taskExecutionDiagnostic(stored).Code != code || dramaAdmissionAllowsManualRetry(stored) != (code != "insufficient_quota") || provider.otherWrites.Load() != 0 {
				t.Fatal("incorrect admission result")
			}
		})
	}
}

func TestOriginalDramaAdmissionSavedReceiptOnlyResumesGET(t *testing.T) {
	const saved = `{"request_id":"studio-original-task","task_id":"original-native","revision":4,"execution_state":"succeeded","funds_state":"settled","settled_points":"25","outputs":[{"index":0,"kind":"image","content_state":"available","preview_state":"available","material_state":"saved","asset_id":"asset_1","version_id":"version_1","file_id":"file_1","sha256":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","bytes":12,"mime_type":"image/png","owner":{"kind":"account","id":"1"},"width":24,"height":13}]}`
	for _, mode := range []string{"current", "late", "expired", "expired_missing", "expired_revoked"} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int64
			var bound atomic.Pointer[gorm.DB]
			expired := strings.HasPrefix(mode, "expired")
			s, db, session, provider := pausedDramaFixture(t, func(w http.ResponseWriter, r *http.Request) {
				n := calls.Add(1)
				if (expired || n > 1) != (r.Method == http.MethodGet) {
					t.Errorf("unexpected request method %s for %s", r.Method, mode)
				}
				if n > 2 {
					t.Error("unexpected follow-up query")
				}
				switch mode {
				case "late":
					if e := bound.Load().Model(&model.Task{}).Where("id=?", admissionTask).Update("next_poll_at", time.Now().Add(time.Minute)).Error; e != nil {
						t.Error(e)
					}
				case "expired_missing":
					w.WriteHeader(404)
					io.WriteString(w, `{"error":{"code":"request_not_found"}}`)
					return
				case "expired_revoked":
					w.WriteHeader(403)
					io.WriteString(w, `{"error":{"code":"permission_denied"}}`)
					return
				}
				io.WriteString(w, saved)
			})
			bound.Store(db)
			if e := db.AutoMigrate(&model.StudioMaterialReference{}); e != nil {
				t.Fatal(e)
			}
			if expired {
				root, e := s.readStudioDramaAuthority("1", admissionProject)
				if e != nil {
					t.Fatal(e)
				}
				root.Expires = time.Now().Add(-time.Hour).Unix()
				envelope, e := s.encryptStudioValue(root)
				if e != nil {
					t.Fatal(e)
				}
				if e = db.Model(&model.StudioExecution{}).Where("task_id=?", admissionProject).Update("envelope_encrypted", envelope).Error; e != nil {
					t.Fatal(e)
				}
			}
			state, err := s.ReconcileOriginalDramaMedia(t.Context(), session, "1", admissionProject, admissionJob, admissionTask)
			for _, table := range []any{&model.Resource{}, &model.StudioMaterialReference{}} {
				var count int64
				if e := db.Model(table).Count(&count).Error; e != nil || count != 0 {
					t.Fatalf("material write before projection: %T count=%d err=%v", table, count, e)
				}
			}
			if calls.Load() != 1 || provider.otherWrites.Load() != 0 || provider.bindingReads.Load() != 0 {
				t.Fatalf("unexpected external call: %d %d", calls.Load(), provider.otherWrites.Load())
			}
			task, e := s.repo.Task(admissionTask)
			if e != nil || task.ResultJSON != "" || task.Status != model.TaskStatusRunning || task.PlatformRevision != 0 {
				t.Fatal("early receipt projection")
			}
			job, e := s.repo.DramaJob(admissionProject, admissionJob)
			if e != nil || job.RetryLimit == nil {
				t.Fatal("missing job")
			}
			if mode == "late" || mode == "expired_missing" || mode == "expired_revoked" {
				if (mode == "late") != (err != nil) || (mode != "late" && state != "unresolved") || !pausedDramaAdmission(task) || *job.RetryLimit != 3 {
					t.Fatalf("invalid reply changed paused task: %s %v", state, err)
				}
				return
			}
			if err != nil || state != "accepted" || task.ProviderRequestID != "original-native" || task.ExecutionDiagnosticJSON != "" || *job.RetryLimit != 0 {
				t.Fatalf("original task not resumed: %s %v", state, err)
			}
			root, e := s.readStudioDramaAuthority("1", admissionProject)
			if e != nil {
				t.Fatal(e)
			}
			if e = (&dramaRun{s: s, platformRun: root}).readOriginalMedia(task); e != nil {
				t.Fatal(e)
			}
			stored, e := s.repo.Task(admissionTask)
			if e != nil || stored.PlatformRevision != 4 || stored.Status != model.TaskStatusSucceeded || calls.Load() != 2 || provider.otherWrites.Load() != 0 || provider.bindingReads.Load() != 1 {
				t.Fatalf("existing original GET did not resume normal projection: revision=%d status=%s reads=%d binding=%d unexpected=%d", stored.PlatformRevision, stored.Status, calls.Load(), provider.bindingReads.Load(), provider.otherWrites.Load())
			}
			if view := dramaJobTaskView(stored, nil); view.SettledPoints != "25" || view.FundsState != "settled" {
				t.Fatalf("original settlement missing after GET: %q %q", view.SettledPoints, view.FundsState)
			}
			// Use the production resolver for native outputs, then verify both
			// the ready local resource and its immutable Platform reference.
			resourceID := dramaTaskResource(stored)
			resource, e := s.repo.ResourceForUser("1", resourceID)
			if e != nil || resource.Status != model.ResourceStatusReady {
				t.Fatalf("recovered original not ready: %v", e)
			}
			ref, e := s.repo.StudioMaterialReference("1", resourceID)
			if e != nil || ref.BindingID != "binding_1" || ref.AssetID != "asset_1" || ref.VersionID != "version_1" {
				t.Fatalf("original version not bound: %v", e)
			}
		})
	}
}

func TestOriginalDramaAdmissionPermanentRefusal(t *testing.T) {
	for _, code := range []string{"run_budget_exhausted", "invalid_request", "future_refusal"} {
		t.Run(code, func(t *testing.T) {
			s, _, session, provider := pausedDramaFixture(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(403)
				fmt.Fprintf(w, `{"error":{"request_id":"studio-original-task","stage":"admission_rejected","code":%q}}`, code)
			})
			state, e := s.ReconcileOriginalDramaMedia(t.Context(), session, "1", admissionProject, admissionJob, admissionTask)
			if e != nil || state != "rejected" {
				t.Fatalf("rejection %s %v", state, e)
			}
			p := mustDramaProduction(t, s, admissionProject)
			if (p.PauseReason == "run_budget_exhausted") != (code == "run_budget_exhausted") || p.Status != model.DramaStatusWaiting {
				t.Fatal("incorrect production state")
			}
			job, e := s.repo.DramaJob(admissionProject, admissionJob)
			if e != nil {
				t.Fatal(e)
			}
			if e = (&dramaRun{s: s}).syncRunningJob(job); e != nil {
				t.Fatal(e)
			}
			if _, mode, err := s.inspectOriginalDramaRetry(s.repo, "1", job); err == nil || mode != "" || provider.otherWrites.Load() != 0 {
				t.Fatalf("permanent refusal could be retried as %q: %v", mode, err)
			}
		})
	}
}
