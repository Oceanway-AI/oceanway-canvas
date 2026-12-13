package app

import (
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestStudioDramaTextPreviewReadOnlyPartialAndHeldQueueVisible(t *testing.T) {
	f := newPromptCandidateFixture(t, model.DramaStatusWaiting)
	job := model.DramaJob{ID: "held-original", ProjectID: f.project, EpisodeID: f.episode, ShotID: f.segment.ID, Kind: model.DramaJobSegmentVideo, Status: model.DramaJobQueued, RunWhilePaused: false}
	if err := f.db.Create(&job).Error; err != nil {
		t.Fatal(err)
	}
	rootBefore, _ := f.s.repo.StudioExecution("1", f.project)
	p, _ := f.s.repo.DramaProduction(f.project)
	episode, _ := f.s.repo.DramaEpisode(f.project, f.episode)
	rewrite := RewriteDramaEpisodeRequest{Scope: "prompts", Revision: &episode.Revision, Prompt: &DramaRewriteStep{Model: DramaModelChoice{ChannelID: StudioPlatformChannelID, ModelKey: "candidate-text"}}}
	req := DramaActionPreviewRequest{Operation: "episode.rewrite", Target: DramaActionTarget{EpisodeID: f.episode}, Input: DramaActionPreviewInput{OnlySelected: true, Rewrite: &rewrite}, ExpectedProductionRevision: &p.Revision, ExpectedEpisodeRevision: &episode.Revision, DispatchPolicy: DramaDispatchSelectedOnly}
	var commandsBefore int64
	f.db.Model(&model.DramaCommand{}).Count(&commandsBefore)
	preview, err := f.s.PreviewStudioDramaAction(t.Context(), f.session, "1", f.project, req)
	if err != nil || !preview.Allowed || preview.PreviewID == "" || preview.Pricing.State != "partial" || preview.Pricing.QuotedPoints != nil || !preview.Pricing.IncludesText || preview.CanAdmitAllAtOnce {
		t.Fatalf("text preview=%+v %v", preview, err)
	}
	withdrawn, ok := preview.Effects["withdrawsQueuedJobIds"].([]string)
	if !ok || len(withdrawn) != 1 || withdrawn[0] != job.ID {
		t.Fatalf("withdrawn=%+v", preview.Effects)
	}
	rootAfter, _ := f.s.repo.StudioExecution("1", f.project)
	stored, _ := f.s.repo.DramaJob(f.project, job.ID)
	segment, _ := f.s.repo.DramaSegment(f.project, f.segment.ID)
	var commandsAfter, tasks, jobs int64
	f.db.Model(&model.DramaCommand{}).Count(&commandsAfter)
	f.db.Model(&model.Task{}).Count(&tasks)
	f.db.Model(&model.DramaJob{}).Count(&jobs)
	if rootAfter.EnvelopeEncrypted != rootBefore.EnvelopeEncrypted || stored.Status != model.DramaJobQueued || segment.Revision != f.segment.Revision || commandsAfter != commandsBefore || tasks != 0 || jobs != 1 || f.provider.textPosts.Load() != 0 || f.provider.issues.Load() != 0 {
		t.Fatal("read-only preview mutated a root, task, command, or prior queue")
	}
	accepted, err := f.s.ExecutePreviewedDramaAction(t.Context(), f.session, "1", f.project, ExecuteDramaActionRequest{DramaActionPreviewRequest: req, CommandID: "rewritten-via-preview", PreviewID: preview.PreviewID})
	if err != nil || accepted.Operation != "episode.rewrite" || accepted.State != model.DramaCommandAccepted {
		t.Fatalf("dispatch original endpoint=%+v %v", accepted, err)
	}
}

func TestStudioDramaTextPreviewRejectsExpiredChangedModelAndForgedIntent(t *testing.T) {
	for _, mode := range []string{"missing", "expired", "model-price", "model-capability", "source", "foreign-intent"} {
		t.Run(mode, func(t *testing.T) {
			f := newPromptCandidateFixture(t, model.DramaStatusWaiting)
			req := promptCommandInput(t, f, "preview-protected")
			switch mode {
			case "missing":
				req.PreviewID = ""
			case "expired":
				var token dramaActionPreviewToken
				if err := f.s.decryptStudioValue(req.PreviewID, &token); err != nil {
					t.Fatal(err)
				}
				token.Expires = time.Now().Add(-time.Minute).Unix()
				req.PreviewID, _ = f.s.encryptStudioValue(token)
			case "model-price", "model-capability":
				root, _ := f.s.repo.StudioExecution("1", f.project)
				var a studioDramaAuthority
				_ = f.s.decryptStudioValue(root.EnvelopeEncrypted, &a)
				selection := a.Models["candidate-text"]
				if mode == "model-price" {
					selection.Price.Version = "changed-price"
				} else {
					selection.TextCapability.MaxOutputTokens++
				}
				a.Models["candidate-text"] = selection
				encrypted, _ := f.s.encryptStudioValue(a)
				if err := f.db.Model(&model.StudioExecution{}).Where("task_id = ?", f.project).UpdateColumn("envelope_encrypted", encrypted).Error; err != nil {
					t.Fatal(err)
				}
			case "source":
				if err := f.db.Model(&model.DramaShot{}).Where("id = ?", "candidate-shot").UpdateColumn("action", "不同的原分镜输入").Error; err != nil {
					t.Fatal(err)
				}
			case "foreign-intent":
				var token dramaActionPreviewToken
				_ = f.s.decryptStudioValue(req.PreviewID, &token)
				token.Workspace = "foreign-space"
				req.PreviewID, _ = f.s.encryptStudioValue(token)
			}
			_, err := f.s.RequestStudioDramaSegmentPromptsCommand(t.Context(), f.session, "1", f.project, f.episode, req)
			assertDramaCommandReason(t, err, "drama_preview_stale")
			if err.(*AppError).Details["admitted"] != false {
				t.Fatal("invalid token did not settle rejection")
			}
			var jobs, tasks int64
			f.db.Model(&model.DramaJob{}).Count(&jobs)
			f.db.Model(&model.Task{}).Count(&tasks)
			if jobs != 0 || tasks != 0 || f.provider.textPosts.Load() != 0 || f.provider.issues.Load() != 0 {
				t.Fatal("invalid preview queued or called model")
			}
		})
	}
}
