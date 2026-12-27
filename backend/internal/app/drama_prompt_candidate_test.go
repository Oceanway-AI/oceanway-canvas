package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platformintegration"
	"yingce/backend/internal/production"
	"yingce/backend/internal/repository"
)

type promptCandidateFixture struct {
	s                *Service
	db               *gorm.DB
	session          platformclient.SessionContext
	provider         *dramaCommandProvider
	project, episode string
	segment          model.DramaSegment
	authority        studioDramaAuthority
}

func newPromptCandidateFixture(t *testing.T, status string) promptCandidateFixture {
	t.Helper()
	return newPromptCandidateFixtureForProduct(t, status, "studio")
}

func newPromptCandidateFixtureForProduct(t *testing.T, status, product string) promptCandidateFixture {
	t.Helper()
	s, db, session, provider := newDramaCommandTestServiceForProduct(t, product)
	t.Setenv("STUDIO_NATIVE_PAID_GENERATION", "true")
	t.Setenv("STUDIO_DRAMA_RUN_BUDGET_ENABLED", "true")
	req := dramaCommandDraftRequest("candidate-work")
	req.Settings.Models.Text = DramaModelChoice{ChannelID: StudioPlatformChannelID, ModelKey: "candidate-text"}
	req.Settings.Models.Video = DramaModelChoice{ChannelID: StudioPlatformChannelID, ModelKey: "candidate-video"}
	req.Settings.VideoContinuity = DramaContinuityParallel
	created, err := s.SaveStudioDramaDraftCommand(t.Context(), session, "1", "", req)
	if err != nil {
		t.Fatal(err)
	}
	project, episode := created.Project.ID, created.Episodes[0].ID
	if err = db.Model(&model.DramaProduction{}).Where("project_id = ?", project).Updates(map[string]any{"status": status, "stage": model.DramaStageProduce}).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Model(&model.DramaEpisode{}).Where("id = ?", episode).Updates(map[string]any{"stage": model.DramaEpisodeRender, "revision": 2}).Error; err != nil {
		t.Fatal(err)
	}
	segment := model.DramaSegment{ID: "candidate-segment", ProjectID: project, EpisodeID: episode, SegmentIndex: 0, Revision: 3, VideoPrompt: "原视频提示词，甲说：今天出发。", VideoPromptOverride: "手动有效稿，甲说：今天出发。", PromptStatus: model.DramaMediaReady, VideoStatus: model.DramaMediaReady, VideoResourceID: "old-video"}
	if err = db.Create(&segment).Error; err != nil {
		t.Fatal(err)
	}
	shot := model.DramaShot{ID: "candidate-shot", ProjectID: project, EpisodeID: episode, SegmentIndex: 0, Position: 0, SegmentTitle: "门前", Scene: "门前", Speaker: "甲", Dialogue: "今天出发。", Action: "走向门外", DurationMs: 5000}
	if err = db.Create(&shot).Error; err != nil {
		t.Fatal(err)
	}
	video := dramaVideoFixture()
	selection := platformintegration.ModelSelection{Name: "candidate-text", Kind: "text", NativeEndpoint: platformintegration.NativeEndpoint{Protocol: "openai-chat"}, Price: platformintegration.PublishedPrice{Version: "p1"}, TextProtocol: platformclient.ChatCompletions, TextCapability: &platformclient.TextCapability{ContextWindowTokens: 64000, MaxOutputTokens: 16000}}
	authority := studioDramaAuthority{Payer: "1", Product: product, Workspace: "personal-1", StartID: "candidate-start", BudgetID: "candidate-budget", MaxPoints: "100", Expires: time.Now().Add(time.Hour).Unix(), Models: map[string]platformintegration.ModelSelection{selection.Name: selection}, Media: map[string]studioDramaMediaModel{"candidate-video": {Caps: ModelCapabilityConfig{Video: &video}}}, VideoName: "candidate-video"}
	encrypted, err := s.encryptStudioValue(authority)
	if err != nil {
		t.Fatal(err)
	}
	grant, err := s.encryptSettingSecret("exb_" + strings.Repeat("a", 48))
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Create(&model.StudioExecution{TaskID: project, UserID: "1", CommandID: "drama:candidate-start", IntentHash: "original", State: "drama", EnvelopeEncrypted: encrypted, AuthorizationEncrypted: grant}).Error; err != nil {
		t.Fatal(err)
	}
	authority.grant = grant
	provider.budget.Store(platformclient.RunBudgetBalance{ID: authority.BudgetID, ObjectID: project, StartCommandID: authority.StartID, MaxPoints: "100", SpentPoints: "0", HeldPoints: "0", RemainingPoints: "100"})
	provider.textReply.Store(`{"choices":[{"message":{"content":"候选画面：甲缓缓走向门口，停下并看向前方，低声说：今天出发。镜头跟随动作推进，环境声保留脚步与门外风声。"}}],"usage":{"prompt_tokens":20,"completion_tokens":30}}`)
	s.activeCancels = map[string]context.CancelFunc{}
	return promptCandidateFixture{s: s, db: db, session: session, provider: provider, project: project, episode: episode, segment: segment, authority: authority}
}

func (f promptCandidateFixture) request() DramaPromptCandidateRequest {
	rev := f.segment.Revision
	return DramaPromptCandidateRequest{CommandID: "candidate-command", ExpectedSegmentID: f.segment.ID, ExpectedRevision: &rev, CurrentPrompt: "尚未保存的正文：甲推门而出，说今天出发。", Instruction: "放慢动作，保留对白", Model: DramaModelChoice{ChannelID: StudioPlatformChannelID, ModelKey: "candidate-text"}, DispatchPolicy: DramaDispatchSelectedOnly}
}

func (f promptCandidateFixture) run(t *testing.T) *dramaRun {
	t.Helper()
	project, p, err := f.s.dramaForUser("1", f.project)
	if err != nil {
		t.Fatal(err)
	}
	authority, err := f.s.readStudioDramaAuthority("1", f.project)
	if err != nil {
		t.Fatal(err)
	}
	return &dramaRun{s: f.s, project: project, production: p, settings: parseDramaSettings(p.SettingsJSON), platformRun: authority, running: map[string]int{}}
}

func TestStudioDramaPromptCandidatePersistsWithoutEditingLiveSlot(t *testing.T) {
	for _, status := range []string{model.DramaStatusWaiting, model.DramaStatusCompleted} {
		t.Run(status, func(t *testing.T) {
			f := newPromptCandidateFixture(t, status)
			req := f.request()
			accepted, err := f.s.RequestStudioDramaPromptCandidate(t.Context(), f.session, "1", f.project, f.episode, 0, req)
			if err != nil {
				t.Fatal(err)
			}
			job, err := f.s.repo.DramaJob(f.project, accepted.JobID)
			if err != nil || job.Kind != model.DramaJobPromptCandidate || !job.RunWhilePaused {
				t.Fatalf("job=%+v %v", job, err)
			}
			before, _ := f.s.repo.DramaSegment(f.project, f.segment.ID)
			if before.VideoPromptOverride != f.segment.VideoPromptOverride || before.Revision != f.segment.Revision || before.PromptStatus != model.DramaMediaReady {
				t.Fatalf("enqueue mutated live prompt: %+v", before)
			}
			p, _ := f.s.repo.DramaProduction(f.project)
			if p.Status != status {
				t.Fatalf("candidate changed production %s", p.Status)
			}
			run := f.run(t)
			if err = run.dispatch(false); err != nil {
				t.Fatal(err)
			}
			job, _ = f.s.repo.DramaJob(f.project, accepted.JobID)
			if job.TaskID == "" || job.Status != model.DramaJobRunning {
				t.Fatalf("not dispatched: %+v", job)
			}
			if err = f.s.ProcessNextTask(); err != nil {
				t.Fatal(err)
			}
			root, err := f.s.repo.StudioExecution("1", f.project)
			if err != nil || root.State != "drama" || root.Released {
				t.Fatalf("root released before candidate result application: %+v %v", root, err)
			}
			if err = run.syncRunningJob(job); err != nil {
				t.Fatal(err)
			}
			detail, err := f.s.DramaJobDetail("1", f.project, job.ID)
			if err != nil || detail.Candidate == nil || detail.Candidate.Stale || !strings.Contains(detail.Candidate.CandidateText, "今天出发") {
				t.Fatalf("result=%+v err=%v", detail.Candidate, err)
			}
			after, _ := f.s.repo.DramaSegment(f.project, f.segment.ID)
			if !reflect.DeepEqual(before, after) {
				t.Fatalf("candidate result edited live segment\nbefore=%+v\nafter=%+v", before, after)
			}
			var body map[string]any
			if err = json.Unmarshal([]byte(f.provider.textBody.Load().(string)), &body); err != nil {
				t.Fatal(err)
			}
			if body["stream"] != false || body["max_tokens"] != float64(16000) || !strings.Contains(f.provider.textBody.Load().(string), req.CurrentPrompt) {
				t.Fatalf("not frozen nonstreaming input: %v", body)
			}
			if f.provider.textPosts.Load() != 1 || f.provider.issues.Load() != 0 || f.provider.unexpected.Load() != 0 {
				t.Fatalf("wrong submission posts=%d grants=%d other=%d", f.provider.textPosts.Load(), f.provider.issues.Load(), f.provider.unexpected.Load())
			}
			// The already accepted command must still resolve after budget exhaustion.
			budget := f.provider.budget.Load().(platformclient.RunBudgetBalance)
			budget.RemainingPoints = "0"
			f.provider.budget.Store(budget)
			replay, err := f.s.RequestStudioDramaPromptCandidate(t.Context(), f.session, "1", f.project, f.episode, 0, req)
			if err != nil || replay.JobID != job.ID || !replay.Command.Replayed {
				t.Fatalf("replay=%+v err=%v", replay, err)
			}
			if err = f.db.Model(&model.DramaSegment{}).Where("id = ?", f.segment.ID).Update("revision", f.segment.Revision+1).Error; err != nil {
				t.Fatal(err)
			}
			replay, err = f.s.RequestStudioDramaPromptCandidate(t.Context(), f.session, "1", f.project, f.episode, 0, req)
			if err != nil || replay.JobID != job.ID || !replay.Command.Replayed {
				t.Fatalf("accepted replay revalidated stale baseline: %+v %v", replay, err)
			}
			changed := req
			changed.CommandID = "new-when-exhausted"
			_, err = f.s.RequestStudioDramaPromptCandidate(t.Context(), f.session, "1", f.project, f.episode, 0, changed)
			assertDramaCommandReason(t, err, "run_budget_exhausted")
		})
	}
}

func TestStudioDramaPromptCandidateRecoversOriginalTextAfterRestart(t *testing.T) {
	f := newPromptCandidateFixture(t, model.DramaStatusWaiting)
	f.provider.textUnknown.Store(true)
	accepted, err := f.s.RequestStudioDramaPromptCandidate(t.Context(), f.session, "1", f.project, f.episode, 0, f.request())
	if err != nil {
		t.Fatal(err)
	}
	if err = f.run(t).dispatch(false); err != nil {
		t.Fatal(err)
	}
	job, _ := f.s.repo.DramaJob(f.project, accepted.JobID)
	if err = f.s.ProcessNextTask(); err != nil {
		t.Fatal(err)
	}
	task, _ := f.s.repo.Task(job.TaskID)
	if task.Status != model.TaskStatusRunning || f.provider.textPosts.Load() != 1 {
		t.Fatalf("unknown task=%+v", task)
	}
	readsBeforeRestart := f.provider.textReads.Load()
	// A fresh Service uses only persisted job/task/receipt plus the same key.
	f.s = &Service{repo: f.s.repo, dataDir: f.s.dataDir, studioPlatform: f.s.studioPlatform, coordinator: f.s.coordinator, disablePiRuntime: true, activeCancels: map[string]context.CancelFunc{}}
	if err = f.db.Model(&model.Task{}).Where("id = ?", job.TaskID).Update("next_poll_at", time.Now().Add(-time.Second)).Error; err != nil {
		t.Fatal(err)
	}
	if err = f.s.ProcessNextTask(); err != nil {
		t.Fatal(err)
	}
	if err = f.run(t).syncRunningJob(job); err != nil {
		t.Fatal(err)
	}
	detail, err := f.s.DramaJobDetail("1", f.project, job.ID)
	if err != nil || detail.Candidate == nil || detail.Job.Status != model.DramaJobSucceeded {
		t.Fatalf("recover result=%+v err=%v", detail, err)
	}
	if f.provider.textPosts.Load() != 1 || f.provider.textReads.Load() <= readsBeforeRestart {
		t.Fatalf("recreated text: post=%d read=%d", f.provider.textPosts.Load(), f.provider.textReads.Load())
	}
}

func TestStudioDramaPromptCandidateValidationAndStaleAdoption(t *testing.T) {
	f := newPromptCandidateFixture(t, model.DramaStatusWaiting)
	req := f.request()
	accepted, err := f.s.RequestStudioDramaPromptCandidate(t.Context(), f.session, "1", f.project, f.episode, 0, req)
	if err != nil {
		t.Fatal(err)
	}
	job, _ := f.s.repo.DramaJob(f.project, accepted.JobID)
	run := f.run(t)
	if err = run.applyPromptCandidate(job, &model.Task{ResultJSON: `{"text":"参考图99，没有原台词"}`}); err != nil {
		t.Fatal(err)
	}
	if err = f.s.repo.SaveDramaJob(job); err != nil {
		t.Fatal(err)
	}
	detail, err := f.s.DramaJobDetail("1", f.project, job.ID)
	if err != nil || detail.Candidate == nil || len(detail.Candidate.ValidationIssues) < 2 {
		t.Fatalf("invalid candidate not retained: %+v %v", detail.Candidate, err)
	}
	if err = f.db.Model(&model.DramaSegment{}).Where("id = ?", f.segment.ID).Update("revision", f.segment.Revision+1).Error; err != nil {
		t.Fatal(err)
	}
	detail, err = f.s.DramaJobDetail("1", f.project, job.ID)
	if err != nil || !detail.Candidate.Stale {
		t.Fatalf("stale candidate allowed: %+v %v", detail.Candidate, err)
	}
	value := detail.Candidate.CandidateText
	err = f.s.UpdateDramaSegment("1", f.project, f.episode, 0, UpdateDramaSegmentRequest{ExpectedRevision: req.ExpectedRevision, ExpectedSegmentID: req.ExpectedSegmentID, VideoPromptOverride: &value})
	assertDramaCommandReason(t, err, "drama_revision_conflict")
	if err = run.applyPromptCandidate(job, &model.Task{ResultJSON: `{"text":""}`}); err == nil {
		t.Fatal("empty candidate succeeded")
	}
	after, _ := f.s.repo.DramaSegment(f.project, f.segment.ID)
	if after.VideoPromptOverride != f.segment.VideoPromptOverride {
		t.Fatal("invalid candidate changed effective prompt")
	}
}

func TestStudioDramaPromptCandidateRefusesChangedAuthorityAndScope(t *testing.T) {
	f := newPromptCandidateFixture(t, model.DramaStatusWaiting)
	req := f.request()
	wrong := req
	wrong.ExpectedSegmentID = "foreign-segment"
	_, err := f.s.RequestStudioDramaPromptCandidate(t.Context(), f.session, "1", f.project, f.episode, 0, wrong)
	assertDramaCommandReason(t, err, "drama_segment_identity_conflict")
	assertCandidateNotAdmitted(t, f, wrong.CommandID, err)
	stale := req
	stale.CommandID = "stale-before-enqueue"
	zero := int64(0)
	stale.ExpectedRevision = &zero
	_, err = f.s.RequestStudioDramaPromptCandidate(t.Context(), f.session, "1", f.project, f.episode, 0, stale)
	assertDramaCommandReason(t, err, "drama_revision_conflict")
	assertCandidateNotAdmitted(t, f, stale.CommandID, err)
	foreign := model.Project{ID: "other-work", UserID: "2", Name: "other"}
	if err = f.db.Create(&foreign).Error; err != nil {
		t.Fatal(err)
	}
	_, err = f.s.RequestStudioDramaPromptCandidate(t.Context(), f.session, "1", foreign.ID, f.episode, 0, req)
	assertSkillRuntimeStatus(t, err, 404)
	if err = f.db.Model(&model.StudioExecution{}).Where("task_id = ?", f.project).Updates(map[string]any{"state": "completed", "released": true}).Error; err != nil {
		t.Fatal(err)
	}
	req.CommandID = "released-root"
	_, err = f.s.RequestStudioDramaPromptCandidate(t.Context(), f.session, "1", f.project, f.episode, 0, req)
	assertSkillRuntimeStatus(t, err, 409)
	assertCandidateNotAdmitted(t, f, req.CommandID, err)
	var count int64
	if err = f.db.Model(&model.DramaJob{}).Where("project_id = ?", f.project).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("refused candidate queued: %d %v", count, err)
	}
	if f.provider.textPosts.Load() != 0 || f.provider.issues.Load() != 0 {
		t.Fatal("refused candidate created execution")
	}
}

func assertCandidateNotAdmitted(t *testing.T, f promptCandidateFixture, commandID string, err error) {
	t.Helper()
	var appErr *AppError
	if !errors.As(err, &appErr) || appErr.Details["admitted"] != false || appErr.Details["commandId"] != commandID || appErr.Details["operation"] != "segment.prompt_candidate" {
		t.Fatalf("missing explicit non-admission: %#v", appErr)
	}
	row, lookup := f.s.repo.DramaCommand("1", "studio", commandID)
	if lookup != nil || row.State != model.DramaCommandRejected {
		t.Fatalf("rejection was not durable: %+v %v", row, lookup)
	}
	view, lookup := f.s.GetStudioDramaCommand(t.Context(), f.session, "1", commandID, f.project)
	if lookup != nil || view.State != model.DramaCommandRejected {
		t.Fatalf("rejected command not queryable: %+v %v", view, lookup)
	}
}

func TestStudioDramaPromptCandidateRejectionCannotReplaceAccepted(t *testing.T) {
	f := newPromptCandidateFixture(t, model.DramaStatusWaiting)
	req := f.request()
	accepted, err := f.s.RequestStudioDramaPromptCandidate(t.Context(), f.session, "1", f.project, f.episode, 0, req)
	if err != nil {
		t.Fatal(err)
	}
	intent, err := newDramaCommandIntent(dramaCommandScope{Owner: "1", Product: "studio", Workspace: "personal-1"}, req.CommandID, "segment.prompt_candidate", fmt.Sprintf("%s/%s/%d", f.project, f.episode, 0), req)
	if err != nil {
		t.Fatal(err)
	}
	// This is the loser of a concurrent pre-validation failure after another
	// identical request committed its Job. The unique lock returns the winner.
	recovered, err := f.s.settleDramaPromptCandidateRejection(t.Context(), intent, f.project, NewAppError(409, "stale"))
	if err != nil || recovered.JobID != accepted.JobID || !recovered.Command.Replayed {
		t.Fatalf("accepted command overwritten by rejection: %+v %v", recovered, err)
	}
	reject := req
	reject.CommandID = "rejected-original"
	wrong := int64(0)
	reject.ExpectedRevision = &wrong
	_, err = f.s.RequestStudioDramaPromptCandidate(t.Context(), f.session, "1", f.project, f.episode, 0, reject)
	assertCandidateNotAdmitted(t, f, reject.CommandID, err)
	rejectIntent, _ := newDramaCommandIntent(dramaCommandScope{Owner: "1", Product: "studio", Workspace: "personal-1"}, reject.CommandID, "segment.prompt_candidate", fmt.Sprintf("%s/%s/%d", f.project, f.episode, 0), reject)
	row, replayed, err := f.s.repo.ApplyDramaCommand(rejectIntent, func(*repository.Repository) (repository.DramaCommandOutcome, error) {
		t.Fatal("rejected command mutated on concurrent replay")
		return repository.DramaCommandOutcome{}, nil
	})
	if err != nil || !replayed || row.State != model.DramaCommandRejected {
		t.Fatalf("rejected guard=%+v %v", row, err)
	}
}

func TestStudioDramaPromptCandidateEmptyOutputFailsWithoutSlotMutation(t *testing.T) {
	f := newPromptCandidateFixture(t, model.DramaStatusWaiting)
	f.provider.textReply.Store(`{"choices":[{"message":{"content":""}}]}`)
	accepted, err := f.s.RequestStudioDramaPromptCandidate(t.Context(), f.session, "1", f.project, f.episode, 0, f.request())
	if err != nil {
		t.Fatal(err)
	}
	run := f.run(t)
	if err = run.dispatch(false); err != nil {
		t.Fatal(err)
	}
	job, _ := f.s.repo.DramaJob(f.project, accepted.JobID)
	if err = f.s.ProcessNextTask(); err != nil {
		t.Fatal(err)
	}
	if err = run.syncRunningJob(job); err != nil {
		t.Fatal(err)
	}
	job, _ = f.s.repo.DramaJob(f.project, job.ID)
	segment, _ := f.s.repo.DramaSegment(f.project, f.segment.ID)
	if job.Status != model.DramaJobFailed || job.ResultJSON != "" || segment.PromptStatus != model.DramaMediaReady || segment.VideoPromptOverride != f.segment.VideoPromptOverride || segment.Revision != f.segment.Revision {
		t.Fatalf("empty candidate corrupted slot: job=%+v segment=%+v", job, segment)
	}
	if f.provider.textPosts.Load() != 1 {
		t.Fatal("candidate was automatically regenerated")
	}
}

func TestStudioDramaPromptCandidateAdoptionChecksFrozenRequest(t *testing.T) {
	for _, changed := range []bool{false, true} {
		t.Run(map[bool]string{false: "adopt-original", true: "changed-video-context"}[changed], func(t *testing.T) {
			f := newPromptCandidateFixture(t, model.DramaStatusWaiting)
			req := f.request()
			accepted, err := f.s.RequestStudioDramaPromptCandidate(t.Context(), f.session, "1", f.project, f.episode, 0, req)
			if err != nil {
				t.Fatal(err)
			}
			run := f.run(t)
			if err = run.dispatch(false); err != nil {
				t.Fatal(err)
			}
			job, _ := f.s.repo.DramaJob(f.project, accepted.JobID)
			if err = f.s.ProcessNextTask(); err != nil {
				t.Fatal(err)
			}
			if err = run.syncRunningJob(job); err != nil {
				t.Fatal(err)
			}
			detail, err := f.s.DramaJobDetail("1", f.project, job.ID)
			if err != nil || detail.Candidate == nil || len(detail.Candidate.ValidationIssues) > 0 {
				t.Fatalf("candidate=%+v err=%v", detail.Candidate, err)
			}
			candidate := detail.Candidate.CandidateText
			modified := candidate + " changed"
			err = f.s.UpdateDramaSegment("1", f.project, f.episode, 0, UpdateDramaSegmentRequest{CandidateJobID: job.ID, ExpectedSegmentID: f.segment.ID, ExpectedRevision: req.ExpectedRevision, VideoPromptOverride: &modified})
			assertDramaCommandReason(t, err, "drama_prompt_candidate_stale")
			if changed {
				p, _ := f.s.repo.DramaProduction(f.project)
				settings := parseDramaSettings(p.SettingsJSON)
				settings.SoundMode = production.SoundSilent
				// Simulate a dependency changing without a segment revision change.
				if err = f.db.Model(&model.DramaProduction{}).Where("project_id = ?", f.project).Update("settings_json", encodeDramaSettings(settings)).Error; err != nil {
					t.Fatal(err)
				}
				detail, err = f.s.DramaJobDetail("1", f.project, job.ID)
				if err != nil || !detail.Candidate.Stale {
					t.Fatalf("request hash did not invalidate: %+v %v", detail.Candidate, err)
				}
			}
			err = f.s.UpdateDramaSegment("1", f.project, f.episode, 0, UpdateDramaSegmentRequest{CandidateJobID: job.ID, ExpectedSegmentID: f.segment.ID, ExpectedRevision: req.ExpectedRevision, VideoPromptOverride: &candidate})
			if changed {
				assertDramaCommandReason(t, err, "drama_prompt_candidate_stale")
			} else if err != nil {
				t.Fatal(err)
			}
			segment, _ := f.s.repo.DramaSegment(f.project, f.segment.ID)
			if changed && segment.VideoPromptOverride != f.segment.VideoPromptOverride || !changed && segment.VideoPromptOverride != candidate {
				t.Fatalf("adopted wrong text: %+v", segment)
			}
			if f.provider.textPosts.Load() != 1 || f.provider.issues.Load() != 0 {
				t.Fatal("adoption generated or renewed budget")
			}
		})
	}
}

func TestStudioDramaPromptCandidateCancelLeavesEffectivePrompt(t *testing.T) {
	f := newPromptCandidateFixture(t, model.DramaStatusWaiting)
	accepted, err := f.s.RequestStudioDramaPromptCandidate(t.Context(), f.session, "1", f.project, f.episode, 0, f.request())
	if err != nil {
		t.Fatal(err)
	}
	view, err := f.s.CancelDramaJob("1", f.project, accepted.JobID)
	if err != nil || view.Status != model.DramaJobCanceled {
		t.Fatalf("cancel=%+v %v", view, err)
	}
	segment, err := f.s.repo.DramaSegment(f.project, f.segment.ID)
	if err != nil || segment.Revision != f.segment.Revision || segment.PromptStatus != f.segment.PromptStatus || segment.VideoPromptOverride != f.segment.VideoPromptOverride {
		t.Fatalf("cancel modified slot: %+v %v", segment, err)
	}
	if err = f.run(t).dispatch(false); err != nil {
		t.Fatal(err)
	}
	if f.provider.textPosts.Load() != 0 || f.provider.issues.Load() != 0 {
		t.Fatal("canceled candidate submitted")
	}
}

func TestStudioDramaPromptCandidateRemainsAdoptableAfterRootCompletion(t *testing.T) {
	f := newPromptCandidateFixture(t, model.DramaStatusCompleted)
	req := f.request()
	accepted, err := f.s.RequestStudioDramaPromptCandidate(t.Context(), f.session, "1", f.project, f.episode, 0, req)
	if err != nil {
		t.Fatal(err)
	}
	run := f.run(t)
	if err = run.dispatch(false); err != nil {
		t.Fatal(err)
	}
	job, _ := f.s.repo.DramaJob(f.project, accepted.JobID)
	if err = f.s.ProcessNextTask(); err != nil {
		t.Fatal(err)
	}
	if err = run.syncRunningJob(job); err != nil {
		t.Fatal(err)
	}
	f.s.releaseCompletedStudioExecutions(t.Context())
	root, err := f.s.repo.StudioExecution("1", f.project)
	if err != nil || root.State != "completed" || !root.Released {
		t.Fatalf("root completion fixture: %+v %v", root, err)
	}
	detail, err := f.s.DramaJobDetail("1", f.project, job.ID)
	if err != nil || detail.Candidate == nil || detail.Candidate.Stale {
		t.Fatalf("unchanged completed candidate lost readability/adoption: %+v %v", detail.Candidate, err)
	}
	prompt := detail.Candidate.CandidateText
	if err = f.s.UpdateDramaSegment("1", f.project, f.episode, 0, UpdateDramaSegmentRequest{CandidateJobID: job.ID, ExpectedSegmentID: req.ExpectedSegmentID, ExpectedRevision: req.ExpectedRevision, VideoPromptOverride: &prompt}); err != nil {
		t.Fatal(err)
	}
	if f.provider.textPosts.Load() != 1 || f.provider.issues.Load() != 0 {
		t.Fatal("free candidate adoption regenerated")
	}
}
