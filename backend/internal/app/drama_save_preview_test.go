package app

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platformintegration"
	"yingce/backend/internal/repository"
)

func TestStudioDramaSavePreviewUsesOriginalPreparationAndNoActiveBudget(t *testing.T) {
	for _, operation := range []string{"segment.edit", "shot.edit", "chapter.edit", "cast.edit"} {
		t.Run(operation, func(t *testing.T) {
			f := newPromptCandidateFixture(t, model.DramaStatusCompleted)
			if err := f.db.Model(&model.StudioExecution{}).Where("task_id = ?", f.project).Updates(map[string]any{"state": "completed", "released": true}).Error; err != nil {
				t.Fatal(err)
			}
			episode, _ := f.s.repo.DramaEpisode(f.project, f.episode)
			text := "甲走向门口，说：今天出发。"
			var request DramaActionPreviewRequest
			var save func(string) (DramaEditCommandAccepted, error)
			switch operation {
			case "segment.edit":
				req := DramaSegmentEditCommandRequest{CommandID: "save-segment", UpdateDramaSegmentRequest: UpdateDramaSegmentRequest{ExpectedRevision: &f.segment.Revision, ExpectedSegmentID: f.segment.ID, VideoPromptOverride: &text}}
				request = saveActionRequest(operation, DramaActionTarget{EpisodeID: f.episode, Segments: []int{0}}, DramaSavePreviewInput{Segment: &req.UpdateDramaSegmentRequest})
				save = func(token string) (DramaEditCommandAccepted, error) {
					req.PreviewID = token
					return f.s.UpdateStudioDramaSegmentCommand(t.Context(), f.session, "1", f.project, f.episode, 0, req)
				}
			case "shot.edit":
				req := DramaShotEditCommandRequest{CommandID: "save-shot", UpdateDramaShotRequest: UpdateDramaShotRequest{ExpectedEpisodeRevision: &episode.Revision, ExpectedSegmentRevision: &f.segment.Revision, ExpectedSegmentID: f.segment.ID, Action: &text}}
				request = saveActionRequest(operation, DramaActionTarget{ShotID: "candidate-shot"}, DramaSavePreviewInput{Shot: &req.UpdateDramaShotRequest})
				save = func(token string) (DramaEditCommandAccepted, error) {
					req.PreviewID = token
					return f.s.UpdateStudioDramaShotCommand(t.Context(), f.session, "1", f.project, "candidate-shot", req)
				}
			case "chapter.edit":
				chapters, err := f.s.repo.DramaChapters(f.project)
				if err != nil || len(chapters) == 0 {
					t.Fatal("chapter fixture missing")
				}
				chapter := chapters[0]
				req := DramaChapterEditCommandRequest{CommandID: "save-chapter", UpdateDramaChapterRequest: UpdateDramaChapterRequest{ExpectedRevision: &chapter.Revision, Text: &text}}
				request = saveActionRequest(operation, DramaActionTarget{ChapterID: chapter.ID}, DramaSavePreviewInput{Chapter: &req.UpdateDramaChapterRequest})
				save = func(token string) (DramaEditCommandAccepted, error) {
					req.PreviewID = token
					return f.s.UpdateStudioDramaChapterCommand(t.Context(), f.session, "1", f.project, chapter.ID, req)
				}
			case "cast.edit":
				cast := model.DramaCast{ID: "save-cast", ProjectID: f.project, Kind: "character", Name: "甲", Appearance: "灰衣", Revision: 1}
				if err := f.s.repo.CreateDramaCasts([]model.DramaCast{cast}); err != nil {
					t.Fatal(err)
				}
				if err := f.db.Model(&model.DramaShot{}).Where("id = ?", "candidate-shot").UpdateColumn("cast_ids_json", `["save-cast"]`).Error; err != nil {
					t.Fatal(err)
				}
				req := DramaCastEditCommandRequest{CommandID: "save-cast", UpdateDramaCastRequest: UpdateDramaCastRequest{ExpectedRevision: &cast.Revision, Appearance: &text}}
				request = saveActionRequest(operation, DramaActionTarget{CastID: cast.ID}, DramaSavePreviewInput{Cast: &req.UpdateDramaCastRequest})
				save = func(token string) (DramaEditCommandAccepted, error) {
					req.PreviewID = token
					return f.s.UpdateStudioDramaCastCommand(t.Context(), f.session, "1", f.project, cast.ID, req)
				}
			}
			before, _ := f.s.repo.StudioExecution("1", f.project)
			var beforeCommands int64
			f.db.Model(&model.DramaCommand{}).Count(&beforeCommands)
			preview, err := f.s.PreviewStudioDramaAction(t.Context(), f.session, "1", f.project, request)
			if err != nil || !preview.Allowed || preview.Pricing.QuotedPoints == nil || *preview.Pricing.QuotedPoints != "0" || preview.PreviewID == "" {
				t.Fatalf("free save preview=%+v %v", preview, err)
			}
			var commands, jobs, tasks int64
			f.db.Model(&model.DramaCommand{}).Count(&commands)
			f.db.Model(&model.DramaJob{}).Count(&jobs)
			f.db.Model(&model.Task{}).Count(&tasks)
			after, _ := f.s.repo.StudioExecution("1", f.project)
			if commands != beforeCommands || jobs != 0 || tasks != 0 || after.EnvelopeEncrypted != before.EnvelopeEncrypted || after.State != before.State || f.provider.issues.Load() != 0 || f.provider.unexpected.Load() != 0 {
				t.Fatal("save impact changed root/queue or read budget/model")
			}
			result, err := save(preview.PreviewID)
			if err != nil || !result.Saved {
				t.Fatalf("free save=%+v %v", result, err)
			}
			replay, err := save(preview.PreviewID)
			if err != nil || !replay.Command.Replayed || replay.Revision != result.Revision {
				t.Fatalf("save replay=%+v %v", replay, err)
			}
		})
	}
}

func TestStudioDramaLegacyTextAndReleaseReceiptsSurviveAddedPreviewField(t *testing.T) {
	for _, operation := range []string{"segment.prompts", "episode.rewrite", "media.release"} {
		t.Run(operation, func(t *testing.T) {
			f := newPromptCandidateFixture(t, model.DramaStatusCompleted)
			version := int64(9)
			commandID := "legacy-receipt"
			scope := dramaCommandScope{Owner: "1", Product: "studio", Workspace: "personal-1"}
			var legacy, current any
			target := f.project + "/" + f.episode
			if operation == "segment.prompts" {
				current = DramaSegmentPromptsCommandRequest{CommandID: commandID, ExpectedProductionRevision: &version, ExpectedEpisodeRevision: &version, Segments: []int{0}, ExpectedSegments: []DramaActionSegmentVersion{{ID: f.segment.ID, Index: 0, Revision: 3}}, DispatchPolicy: DramaDispatchSelectedOnly}
				req := current.(DramaSegmentPromptsCommandRequest)
				legacy = struct {
					CommandID                  string                      `json:"commandId"`
					ExpectedProductionRevision *int64                      `json:"expectedProductionRevision"`
					ExpectedEpisodeRevision    *int64                      `json:"expectedEpisodeRevision"`
					Segments                   []int                       `json:"segments"`
					ExpectedSegments           []DramaActionSegmentVersion `json:"expectedSegments"`
					DispatchPolicy             string                      `json:"dispatchPolicy"`
				}{req.CommandID, req.ExpectedProductionRevision, req.ExpectedEpisodeRevision, req.Segments, req.ExpectedSegments, req.DispatchPolicy}
			} else if operation == "episode.rewrite" {
				current = DramaEpisodeRewriteCommandRequest{CommandID: commandID, ExpectedProductionRevision: &version, DispatchPolicy: DramaDispatchSelectedOnly, RewriteDramaEpisodeRequest: RewriteDramaEpisodeRequest{Scope: "prompts", Revision: &version, Prompt: &DramaRewriteStep{Model: DramaModelChoice{ChannelID: StudioPlatformChannelID, ModelKey: "candidate-text"}}}}
				req := current.(DramaEpisodeRewriteCommandRequest)
				legacy = struct {
					RewriteDramaEpisodeRequest
					CommandID                  string `json:"commandId"`
					ExpectedProductionRevision *int64 `json:"expectedProductionRevision"`
					DispatchPolicy             string `json:"dispatchPolicy"`
				}{req.RewriteDramaEpisodeRequest, req.CommandID, req.ExpectedProductionRevision, req.DispatchPolicy}
			} else {
				target = f.project
				current = ReleaseDramaMediaCommandRequest{ReleaseDramaMediaRequest: ReleaseDramaMediaRequest{Target: "assets"}, CommandID: commandID, ExpectedProductionRevision: &version, DispatchPolicy: DramaDispatchSelectedOnly}
				req := current.(ReleaseDramaMediaCommandRequest)
				legacy = struct {
					ReleaseDramaMediaRequest
					CommandID                  string                `json:"commandId"`
					ExpectedProductionRevision *int64                `json:"expectedProductionRevision"`
					ExpectedEpisodes           []DramaEpisodeVersion `json:"expectedEpisodes,omitempty"`
					DispatchPolicy             string                `json:"dispatchPolicy"`
				}{req.ReleaseDramaMediaRequest, req.CommandID, req.ExpectedProductionRevision, req.ExpectedEpisodes, req.DispatchPolicy}
			}
			oldJSON, _ := json.Marshal(legacy)
			newJSON, _ := json.Marshal(current)
			if string(oldJSON) != string(newJSON) {
				t.Fatalf("legacy intent shape changed: %s vs %s", oldJSON, newJSON)
			}
			intent, err := newDramaCommandIntent(scope, commandID, operation, target, legacy)
			if err != nil {
				t.Fatal(err)
			}
			intent.ProjectID = f.project
			result := `{"jobIds":["original-job"],"episodeRevision":9,"dispatchPolicy":"selected_only"}`
			if _, _, err := f.s.repo.CompleteDramaCommand(intent, repository.DramaCommandOutcome{ProjectID: f.project, State: model.DramaCommandApplied, ResultJSON: result}); err != nil {
				t.Fatal(err)
			}
			if err := f.db.Model(&model.StudioExecution{}).Where("task_id = ?", f.project).Updates(map[string]any{"state": "completed", "released": true}).Error; err != nil {
				t.Fatal(err)
			}
			switch operation {
			case "segment.prompts":
				out, err := f.s.RequestStudioDramaSegmentPromptsCommand(t.Context(), f.session, "1", f.project, f.episode, current.(DramaSegmentPromptsCommandRequest))
				if err != nil || !out.Command.Replayed {
					t.Fatalf("old prompt cannot replay: %+v %v", out, err)
				}
			case "episode.rewrite":
				out, err := f.s.RewriteStudioDramaEpisodeCommand(t.Context(), f.session, "1", f.project, f.episode, current.(DramaEpisodeRewriteCommandRequest))
				if err != nil || !out.Command.Replayed {
					t.Fatalf("old rewrite cannot replay: %+v %v", out, err)
				}
			case "media.release":
				out, err := f.s.ReleaseStudioDramaMediaCommand(t.Context(), f.session, "1", f.project, current.(ReleaseDramaMediaCommandRequest))
				if err != nil || !out.Replayed {
					t.Fatalf("old release cannot replay: %+v %v", out, err)
				}
			}
		})
	}
}

func TestStudioDramaSettingsImpactAndSaveUseCachedCapabilitiesAfterRootEnds(t *testing.T) {
	s, db, session, provider, _ := newDramaPreviewFixture(t)
	p, _ := s.repo.DramaProduction("preview-project")
	root, _ := s.repo.StudioExecution("1", p.ProjectID)
	var a studioDramaAuthority
	if err := s.decryptStudioValue(root.EnvelopeEncrypted, &a); err != nil {
		t.Fatal(err)
	}
	text := platformintegration.ModelSelection{Name: "text-model", Kind: "text", TextProtocol: platformclient.ChatCompletions, TextCapability: &platformclient.TextCapability{ContextWindowTokens: 64000, MaxOutputTokens: 16000}}
	a.Models = map[string]platformintegration.ModelSelection{text.Name: text}
	encrypted, _ := s.encryptStudioValue(a)
	if err := db.Model(&model.StudioExecution{}).Where("task_id = ?", p.ProjectID).Updates(map[string]any{"state": "completed", "released": true, "envelope_encrypted": encrypted}).Error; err != nil {
		t.Fatal(err)
	}
	settings := parseDramaSettings(p.SettingsJSON)
	settings.Models.Text = DramaModelChoice{ChannelID: StudioPlatformChannelID, ModelKey: text.Name}
	if err := db.Model(&model.DramaProduction{}).Where("project_id = ?", p.ProjectID).UpdateColumn("settings_json", encodeDramaSettings(settings)).Error; err != nil {
		t.Fatal(err)
	}
	settings.Concurrency = 8
	req := DramaSettingsEditCommandRequest{CommandID: "settings-ended", UpdateDramaSettingsRequest: UpdateDramaSettingsRequest{ExpectedRevision: &p.Revision, Settings: &settings}}
	request := saveActionRequest("settings.edit", DramaActionTarget{}, DramaSavePreviewInput{Settings: &req.UpdateDramaSettingsRequest})
	preview, err := s.PreviewStudioDramaAction(t.Context(), session, "1", p.ProjectID, request)
	if err != nil || !preview.Allowed || preview.Effects["futureSettingsOnly"] != true {
		t.Fatalf("settings preview=%+v %v", preview, err)
	}
	req.PreviewID = preview.PreviewID
	result, err := s.UpdateStudioDramaSettingsCommand(t.Context(), session, "1", p.ProjectID, req)
	if err != nil || result.Revision != p.Revision+1 {
		t.Fatalf("settings save=%+v %v", result, err)
	}
	current, _ := s.repo.StudioExecution("1", p.ProjectID)
	if current.EnvelopeEncrypted != encrypted || current.State != "completed" || provider.otherWrites.Load() != 0 || provider.quotes.Load() != 0 {
		t.Fatal("free settings refreshed authorization or called pricing")
	}
}

func TestStudioDramaSavePreviewRejectsChangedImpactButLegacyCASStillWorks(t *testing.T) {
	f := newPromptCandidateFixture(t, model.DramaStatusWaiting)
	text := "甲走向门口，说：今天出发。"
	req := DramaSegmentEditCommandRequest{CommandID: "save-with-impact", UpdateDramaSegmentRequest: UpdateDramaSegmentRequest{ExpectedRevision: &f.segment.Revision, ExpectedSegmentID: f.segment.ID, VideoPromptOverride: &text}}
	request := saveActionRequest("segment.edit", DramaActionTarget{EpisodeID: f.episode, Segments: []int{0}}, DramaSavePreviewInput{Segment: &req.UpdateDramaSegmentRequest})
	preview, err := f.s.PreviewStudioDramaAction(context.Background(), f.session, "1", f.project, request)
	if err != nil {
		t.Fatal(err)
	}
	req.PreviewID = preview.PreviewID
	if err := f.db.Create(&model.DramaJob{ID: "late-queue", ProjectID: f.project, EpisodeID: f.episode, ShotID: f.segment.ID, Kind: model.DramaJobSegmentVideo, Status: model.DramaJobQueued}).Error; err != nil {
		t.Fatal(err)
	}
	_, err = f.s.UpdateStudioDramaSegmentCommand(t.Context(), f.session, "1", f.project, f.episode, 0, req)
	assertDramaCommandReason(t, err, "drama_preview_stale")
	segment, _ := f.s.repo.DramaSegment(f.project, f.segment.ID)
	if segment.VideoPromptOverride != f.segment.VideoPromptOverride {
		t.Fatal("changed impact still saved")
	}
	req.CommandID, req.PreviewID = "legacy-cas", ""
	if _, err := f.s.UpdateStudioDramaSegmentCommand(t.Context(), f.session, "1", f.project, f.episode, 0, req); err != nil {
		t.Fatal(err)
	}
}
