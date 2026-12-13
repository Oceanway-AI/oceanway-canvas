package app

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platformintegration"
)

func TestStudioTextReleasedTimeoutConsumesOnlyMatchingOriginal(t *testing.T) {
	for _, variant := range []string{"released", "pending", "other_failure", "wrong_id", "wrong_fingerprint", "wrong_version", "retry_allowed"} {
		t.Run(variant, func(t *testing.T) {
			s, db, _, _ := creationTestService(t)
			if err := db.AutoMigrate(&model.StudioExecution{}); err != nil {
				t.Fatal(err)
			}
			lease := time.Now().Add(time.Minute)
			task := model.Task{ID: "original", UserID: "user", ProjectID: "project", Provider: "platform", Type: "canvas_text", Status: model.TaskStatusRunning, LeaseOwner: "worker", LeaseExpiresAt: &lease, NextPollAt: &lease}
			body := []byte(`{"model":"fixture","messages":[]}`)
			receipt := platformclient.TextRecovery{Version: "oceanway.text-request.v1", RequestID: "original-request", TaskID: "platform-original", Protocol: "openai-chat", Fingerprint: fmt.Sprintf("%x", sha256.Sum256(append([]byte("openai-chat\x00"), body...))), Status: "failed", Failure: &platformclient.TextFailure{Code: "text_request_timeout_released", HTTPStatus: 524}}
			switch variant {
			case "pending":
				receipt.Status, receipt.ResponseTimedOut = "pending", true
			case "other_failure":
				receipt.Failure.Code = "text_request_failed"
			case "wrong_id":
				receipt.RequestID = "another"
			case "wrong_fingerprint":
				receipt.Fingerprint = strings.Repeat("0", 64)
			case "wrong_version":
				receipt.Version = ""
			case "retry_allowed":
				receipt.Failure.RetryAllowed = true
			}
			reads, writes := 0, 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.Path != "/internal/relay/text-requests/original-request" {
					writes++
					w.WriteHeader(500)
					return
				}
				reads++
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": receipt})
			}))
			t.Cleanup(server.Close)
			env := map[string]string{"STUDIO_PLATFORM_ORIGIN": server.URL, "STUDIO_PLATFORM_PRODUCT_KEY": "fixture.secret", "STUDIO_PUBLIC_ORIGIN": "https://studio.example.test", "STUDIO_PLATFORM_SESSION_HOSTS": "studio.example.test", "STUDIO_PLATFORM_ALLOWED_ORIGINS": "https://studio.example.test"}
			var err error
			s.studioPlatform, err = platformintegration.NewGatewayFromEnv(func(k string) string { return env[k] })
			if err != nil {
				t.Fatal(err)
			}
			envelope, err := s.encryptStudioValue(studioExecutionEnvelope{Task: task, Selection: platformintegration.ModelSelection{Kind: "text", NativeEndpoint: platformintegration.NativeEndpoint{Protocol: "openai-chat"}, TextProtocol: platformclient.ChatCompletions}, RequestID: "original-request", Body: body})
			if err != nil {
				t.Fatal(err)
			}
			auth, err := s.encryptSettingSecret("exb_" + strings.Repeat("a", 48))
			if err != nil {
				t.Fatal(err)
			}
			for _, value := range []any{&task, &model.StudioExecution{TaskID: task.ID, UserID: task.UserID, State: "submitted", EnvelopeEncrypted: envelope, AuthorizationEncrypted: auth, Released: true}} {
				if err := db.Create(value).Error; err != nil {
					t.Fatal(err)
				}
			}
			if err := s.processStudioTask(t.Context(), &task); err != nil {
				t.Fatal(err)
			}
			got, _ := s.repo.Task(task.ID)
			execution, _ := s.repo.StudioExecution(task.UserID, task.ID)
			if variant == "released" {
				if got.Status != model.TaskStatusFailed || got.NextPollAt != nil || got.Error != "生成超时，未扣费" || execution.State != "completed" {
					t.Fatalf("terminal=%s/%s poll=%v error=%s", got.Status, execution.State, got.NextPollAt, got.Error)
				}
				d := taskExecutionDiagnostic(got)
				if d == nil || d.SubmissionOutcome == "unknown" || d.RetryClass != "terminal_failure" {
					t.Fatalf("diagnostic=%+v", d)
				}
				funds := studioTaskFunds(*got)
				if funds == nil || funds.FundsState != "released" {
					t.Fatal("released receipt was not retained")
				}
				var result map[string]string
				if json.Unmarshal([]byte(got.ResultJSON), &result) != nil || result["settledPoints"] != "0" {
					t.Fatal("the confirmed zero-fee release was not retained")
				}
				_, mode, err := s.inspectOriginalDramaRetry(s.repo, task.UserID, &model.DramaJob{ProjectID: task.ProjectID, TaskID: task.ID, Kind: model.DramaJobScript})
				if err != nil || mode != "regenerate" {
					t.Fatalf("explicit new retry mode=%s err=%v", mode, err)
				}
				// A second lease cannot overwrite this original terminal outcome.
				if err := s.processStudioTask(t.Context(), &task); err == nil {
					t.Fatal("stale original worker changed the terminal task")
				}
				late := task
				late.Status = model.TaskStatusRunning
				if err := s.repo.SaveStudioExecutionResponse(&late, "late-ready-response"); err == nil {
					t.Fatal("an in-flight ready response overwrote the released terminal outcome")
				}
				after, _ := s.repo.Task(task.ID)
				afterExecution, _ := s.repo.StudioExecution(task.UserID, task.ID)
				if after.ResultJSON != got.ResultJSON || afterExecution.ResponseEncrypted != "" || afterExecution.State != "completed" {
					t.Fatal("late original response altered the completed release")
				}
			} else if got.Status != model.TaskStatusRunning || execution.State != "submitted" || got.NextPollAt == nil {
				t.Fatalf("unproven failure became terminal: %s/%s", got.Status, execution.State)
			}
			if reads < 1 || writes != 0 {
				t.Fatalf("reads=%d writes=%d", reads, writes)
			}
		})
	}
}

func TestStudioDramaReleasedTextTimeoutExplicitRetryCreatesNewChildAndReplays(t *testing.T) {
	f := newPromptCandidateFixture(t, model.DramaStatusWaiting)
	lease := time.Now().Add(time.Minute)
	original := model.Task{ID: "released-original", UserID: "1", ProjectID: f.project, Provider: "platform", Type: "canvas_text", Status: model.TaskStatusRunning, LeaseOwner: "worker", LeaseExpiresAt: &lease}
	job := model.DramaJob{ID: "released-job", ProjectID: f.project, EpisodeID: f.episode, ShotID: f.segment.ID, Kind: model.DramaJobSegmentPrompt, Status: model.DramaJobFailed, TaskID: original.ID, PayloadJSON: encodeDramaRevision(f.segment.Revision)}
	for _, v := range []any{&original, &model.StudioExecution{TaskID: original.ID, UserID: "1", State: "submitted", Released: true}, &job} {
		if err := f.db.Create(v).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := f.s.failStudioReleasedTextTimeout(&original); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Model(&model.DramaSegment{}).Where("id = ?", f.segment.ID).Update("prompt_status", model.DramaMediaFailed).Error; err != nil {
		t.Fatal(err)
	}
	p := mustDramaProduction(t, f.s, f.project)
	req := mustDramaRetryPreview(t, f.s, f.session, f.project, RetryFailedDramaCommandRequest{CommandID: "user-new-text-retry", ExpectedProductionRevision: &p.Revision, Scope: "all", DispatchPolicy: DramaDispatchResumeProject})
	receipt, err := f.s.RetryFailedStudioDramaCommand(t.Context(), f.session, "1", f.project, req)
	if err != nil {
		t.Fatal(err)
	}
	result := productionCommandResult(t, receipt)
	if len(result.JobIDs) != 1 || result.JobIDs[0] == job.ID {
		t.Fatalf("new explicit job=%+v", result)
	}
	nextJob, err := f.s.repo.DramaJob(f.project, result.JobIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	input, err := dramaTaskRequest(f.project, DramaModelChoice{ChannelID: StudioPlatformChannelID, ModelKey: "candidate-text"}, "text", "text", "synthetic new request", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	next, err := f.run(t).submitStudioDramaJob(nextJob, input)
	if err != nil {
		t.Fatal(err)
	}
	if next.ID == original.ID {
		t.Fatal("explicit retry reused original task")
	}
	replay, err := f.s.RetryFailedStudioDramaCommand(t.Context(), f.session, "1", f.project, req)
	if err != nil || !replay.Replayed {
		t.Fatalf("command replay=%+v %v", replay, err)
	}
	old, _ := f.s.repo.Task(original.ID)
	oldJob, _ := f.s.repo.DramaJob(f.project, job.ID)
	if old.Status != model.TaskStatusFailed || oldJob.Status != model.DramaJobFailed || oldJob.TaskID != original.ID {
		t.Fatal("original failure was reopened")
	}
	nextExecution, _ := f.s.repo.StudioExecution("1", next.ID)
	var envelope studioExecutionEnvelope
	if err := f.s.decryptStudioValue(nextExecution.EnvelopeEncrypted, &envelope); err != nil || envelope.DramaBudgetID != f.authority.BudgetID {
		t.Fatal("new request lost original run budget")
	}
	if f.provider.textPosts.Load() != 0 || f.provider.releases.Load() != 0 {
		t.Fatal("retry preparation submitted or released without worker dispatch")
	}
}

func TestStudioDramaReleasedScriptTimeoutExplicitRetryKeepsOriginalFailure(t *testing.T) {
	f := newPromptCandidateFixture(t, model.DramaStatusWaiting)
	lease := time.Now().Add(time.Minute)
	original := model.Task{ID: "released-script", UserID: "1", ProjectID: f.project, Provider: "platform", Type: "canvas_text", Status: model.TaskStatusRunning, LeaseOwner: "worker", LeaseExpiresAt: &lease}
	oldJob := model.DramaJob{ID: "released-script-job", ProjectID: f.project, EpisodeID: f.episode, Kind: model.DramaJobScript, Status: model.DramaJobFailed, TaskID: original.ID}
	for _, value := range []any{&original, &oldJob, &model.StudioExecution{TaskID: original.ID, UserID: "1", State: "submitted", Released: true}} {
		if err := f.db.Create(value).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := f.s.failStudioReleasedTextTimeout(&original); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Model(&model.DramaEpisode{}).Where("id = ?", f.episode).Updates(map[string]any{"stage": model.DramaEpisodeScript, "error": "生成超时，未扣费"}).Error; err != nil {
		t.Fatal(err)
	}
	p := mustDramaProduction(t, f.s, f.project)
	req := mustDramaRetryPreview(t, f.s, f.session, f.project, RetryFailedDramaCommandRequest{CommandID: "user-new-script-retry", ExpectedProductionRevision: &p.Revision, Scope: "all", DispatchPolicy: DramaDispatchResumeProject})
	if _, err := f.s.RetryFailedStudioDramaCommand(t.Context(), f.session, "1", f.project, req); err != nil {
		t.Fatal(err)
	}
	episode, _ := f.s.repo.DramaEpisode(f.project, f.episode)
	if episode.Error != "" {
		t.Fatal("explicit retry did not release the script failure gate")
	}
	run := f.run(t)
	if err := run.syncJobs(); err != nil {
		t.Fatal(err)
	}
	if err := run.advanceEpisode(episode, episode.Stage); err != nil {
		t.Fatal(err)
	}
	if len(run.newJobs) != 1 || run.newJobs[0].ID == oldJob.ID || run.newJobs[0].Kind != model.DramaJobScript {
		t.Fatalf("new script jobs=%+v", run.newJobs)
	}
	if err := f.s.repo.CreateDramaJobs(run.newJobs); err != nil {
		t.Fatal(err)
	}
	input, err := dramaTaskRequest(f.project, DramaModelChoice{ChannelID: StudioPlatformChannelID, ModelKey: "candidate-text"}, "text", "text", "synthetic script retry", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	child, err := run.submitStudioDramaJob(&run.newJobs[0], input)
	if err != nil || child.ID == original.ID {
		t.Fatalf("new script child=%v err=%v", child != nil, err)
	}
	before, _ := f.s.repo.Task(original.ID)
	job, _ := f.s.repo.DramaJob(f.project, oldJob.ID)
	if before.Status != model.TaskStatusFailed || job.Status != model.DramaJobFailed || job.TaskID != original.ID {
		t.Fatal("original script failure reopened")
	}
	if replay, err := f.s.RetryFailedStudioDramaCommand(t.Context(), f.session, "1", f.project, req); err != nil || !replay.Replayed {
		t.Fatalf("script retry replay=%+v err=%v", replay, err)
	}
	if f.provider.textPosts.Load() != 0 || f.provider.releases.Load() != 0 {
		t.Fatal("script retry preparation dispatched or released")
	}
}
