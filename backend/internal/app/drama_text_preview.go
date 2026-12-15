package app

import (
	"context"
	"slices"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/platformintegration"
	"yingce/backend/internal/repository"
)

type dramaTextActionPrepared struct {
	Production   *model.DramaProduction
	Episode      *model.DramaEpisode
	Steps        *dramaRewriteSteps
	Indexes      []int
	Segments     []model.DramaSegment
	Checks       []repository.DramaRevisionCheck
	Models       map[string]platformintegration.ModelSelection
	BudgetID     string
	SnapshotHash string
	InputHash    string
	Withdrawn    []model.DramaJob
}

func promptCommandPreviewRequest(episodeID string, req DramaSegmentPromptsCommandRequest) DramaActionPreviewRequest {
	return DramaActionPreviewRequest{Operation: "segment.prompts", Target: DramaActionTarget{EpisodeID: episodeID, Segments: req.Segments}, Input: DramaActionPreviewInput{OnlySelected: true}, ExpectedProductionRevision: req.ExpectedProductionRevision, ExpectedEpisodeRevision: req.ExpectedEpisodeRevision, ExpectedSegments: req.ExpectedSegments, DispatchPolicy: req.DispatchPolicy}
}
func rewriteCommandPreviewRequest(episodeID string, req DramaEpisodeRewriteCommandRequest) DramaActionPreviewRequest {
	rewrite := req.RewriteDramaEpisodeRequest
	return DramaActionPreviewRequest{Operation: "episode.rewrite", Target: DramaActionTarget{EpisodeID: episodeID}, Input: DramaActionPreviewInput{OnlySelected: true, Rewrite: &rewrite}, ExpectedProductionRevision: req.ExpectedProductionRevision, ExpectedEpisodeRevision: req.Revision, DispatchPolicy: req.DispatchPolicy}
}

func (s *Service) prepareDramaTextAction(ctx context.Context, scope dramaCommandScope, projectID string, req DramaActionPreviewRequest) (*dramaTextActionPrepared, error) {
	if err := dramaTextPreconditions(req.DispatchPolicy, req.ExpectedProductionRevision, req.ExpectedEpisodeRevision); err != nil {
		return nil, err
	}
	if req.Target.EpisodeID == "" || req.Target.CastID != "" || req.Input.VideoModel != nil || req.Input.RestyleSegments || req.Input.Adopt != nil || req.Input.Retry != nil || !req.Input.OnlySelected {
		return nil, BadAuthRequest("请提供文字制作的明确分集范围")
	}
	p, err := s.prepareDramaTextCommand(ctx, scope, projectID)
	if err != nil {
		return nil, err
	}
	episode, err := s.repo.DramaEpisode(projectID, req.Target.EpisodeID)
	if err != nil {
		return nil, dramaLookupError(err)
	}
	checks := []repository.DramaRevisionCheck{{Kind: "production", ID: projectID, Expected: req.ExpectedProductionRevision}, {Kind: "episode", ID: episode.ID, Expected: req.ExpectedEpisodeRevision}}
	if err := s.checkDramaStructureReadVersions(projectID, checks); err != nil {
		return nil, err
	}
	if err := requireDramaEpisodeAssets(s.repo, projectID, episode.ID); err != nil {
		return nil, err
	}
	prepared := &dramaTextActionPrepared{Production: p, Episode: episode, Checks: checks, Models: map[string]platformintegration.ModelSelection{}}
	var rewrite RewriteDramaEpisodeRequest
	if req.Operation == "segment.prompts" {
		if req.Input.Rewrite != nil {
			return nil, BadAuthRequest("片段撰写使用当前作品的文字设置")
		}
		indexes, err := (GenerateDramaSegmentsRequest{Segments: req.Target.Segments}).segmentIndexes()
		if err != nil {
			return nil, err
		}
		if len(indexes) != len(req.Target.Segments) || len(indexes) != len(req.ExpectedSegments) {
			return nil, BadAuthRequest("所选片段与读取版本不一致")
		}
		prepared.Indexes = indexes
		settings := parseDramaSettings(p.SettingsJSON)
		rewrite = RewriteDramaEpisodeRequest{Scope: "prompts", Revision: req.ExpectedEpisodeRevision, Prompt: &DramaRewriteStep{Model: settings.Models.textFor(DramaStepPrompt), Skill: settings.PromptSkill}}
		seen := map[string]bool{}
		for _, version := range req.ExpectedSegments {
			if version.ID == "" || version.Revision < 0 || seen[version.ID] || !slices.Contains(indexes, version.Index) {
				return nil, BadAuthRequest("片段读取版本无效")
			}
			seen[version.ID] = true
			segment, err := s.repo.DramaSegment(projectID, version.ID)
			if err != nil {
				return nil, dramaLookupError(err)
			}
			if segment.EpisodeID != episode.ID || segment.SegmentIndex != version.Index {
				return nil, dramaPreviewStale()
			}
			if err := checkDramaReadRevision(projectID, "segment", segment.ID, &version.Revision, segment.Revision); err != nil {
				return nil, err
			}
			if mediaBusyStatus(segment.PromptStatus) {
				return nil, dramaEpisodeRewriteBusy()
			}
			revision := version.Revision
			prepared.Checks = append(prepared.Checks, repository.DramaRevisionCheck{Kind: "segment", ID: segment.ID, Expected: &revision})
			prepared.Segments = append(prepared.Segments, *segment)
		}
	} else if req.Operation == "episode.rewrite" {
		if req.Input.Rewrite == nil || req.Input.Rewrite.Revision == nil || *req.Input.Rewrite.Revision != *req.ExpectedEpisodeRevision || len(req.Target.Segments) > 0 || len(req.ExpectedSegments) > 0 {
			return nil, BadAuthRequest("本集重写范围与读取版本不一致")
		}
		rewrite = *req.Input.Rewrite
		prepared.Segments, err = s.repo.DramaSegments(episode.ID)
		if err != nil {
			return nil, err
		}
		held := p.Status == model.DramaStatusWaiting || p.Status == model.DramaStatusCompleted
		prepared.Withdrawn, err = inspectEpisodeRewriteQueue(s.repo, episode, held)
		if err != nil {
			return nil, err
		}
		if err := validateEpisodeRewriteSlots(episode, prepared.Segments, rewrite.Script != nil, held); err != nil {
			return nil, err
		}
		for _, segment := range prepared.Segments {
			revision := segment.Revision
			prepared.Checks = append(prepared.Checks, repository.DramaRevisionCheck{Kind: "segment", ID: segment.ID, Expected: &revision})
		}
	} else {
		return nil, BadAuthRequest("未知的文字预检操作")
	}
	steps, err := s.prepareDramaRewriteStepsWithResolver(scope.Owner, rewrite, func(choice DramaModelChoice) (DramaModelChoice, error) {
		_, authority, _, err := s.readStudioDramaModelExpansion(scope.Owner, projectID, map[string][]DramaModelChoice{"text": {choice}})
		if err != nil {
			return choice, err
		}
		selected, ok := authority.Models[choice.ModelKey]
		if !ok || selected.TextCapability == nil || selected.TextCapability.MaxOutputTokens <= 0 {
			return choice, BadAuthRequest("平台尚未发布文字模型的输出能力")
		}
		prepared.Models[choice.ModelKey] = selected
		prepared.BudgetID = authority.BudgetID
		return choice, nil
	})
	if err != nil {
		return nil, err
	}
	prepared.Steps = steps
	shots, err := s.repo.DramaShots(episode.ID)
	if err != nil {
		return nil, err
	}
	known := map[int]bool{}
	for _, shot := range shots {
		known[shot.SegmentIndex] = true
	}
	for _, index := range prepared.Indexes {
		if !known[index] {
			return nil, BadAuthRequest("剧情段缺少分镜")
		}
	}
	casts, err := s.repo.DramaCasts(projectID)
	if err != nil {
		return nil, err
	}
	chapters, err := s.repo.DramaChaptersByIDs(projectID, decodeStringList(episode.ChapterIDsJSON))
	if err != nil {
		return nil, err
	}
	for _, cast := range casts {
		revision := cast.Revision
		prepared.Checks = append(prepared.Checks, repository.DramaRevisionCheck{Kind: "cast", ID: cast.ID, Expected: &revision})
	}
	for _, chapter := range chapters {
		revision := chapter.Revision
		prepared.Checks = append(prepared.Checks, repository.DramaRevisionCheck{Kind: "chapter", ID: chapter.ID, Expected: &revision})
	}
	skillHashes := map[string]string{}
	for _, item := range []struct {
		step  string
		value *DramaRewriteStep
	}{{DramaStepScript, steps.Script}, {DramaStepPrompt, steps.Prompt}} {
		if item.value == nil || item.value.Skill == nil {
			continue
		}
		skill, err := s.dramaWritingSkillForStep(scope.Owner, item.value.Skill, item.step, "文字预检", nil)
		if err != nil {
			return nil, err
		}
		skillHashes[item.step] = dramaPreviewHash(skill)
	}
	prepared.InputHash, err = dramaTextInputHash(s.repo, projectID, episode.ID, prepared.Segments)
	if err != nil {
		return nil, err
	}
	prepared.SnapshotHash = dramaPreviewHash(struct {
		Input  string
		Models map[string]platformintegration.ModelSelection
		Skills map[string]string
	}{prepared.InputHash, prepared.Models, skillHashes})
	return prepared, nil
}

func (s *Service) prepareStudioDramaTextPreview(ctx context.Context, scope dramaCommandScope, projectID string, req DramaActionPreviewRequest) (*dramaActionPrepared, error) {
	prepared, err := s.prepareDramaTextAction(ctx, scope, projectID, req)
	if err != nil {
		return nil, err
	}
	p := &dramaActionPrepared{Episode: prepared.Episode, Segments: prepared.Segments, Checks: prepared.Checks, View: DramaActionPreview{Allowed: true, Operation: req.Operation, DispatchPolicy: DramaDispatchSelectedOnly, Dependencies: []DramaActionDependency{}, Warnings: []DramaActionDependency{{Reason: "text_usage_unknown", Message: "文字费用按实际输入输出结算，当前预检不提供确定总价"}}, Scope: map[string]any{"episodeId": prepared.Episode.ID}, Effects: map[string]any{"resumesProject": false, "preservesCurrentUntilReady": true, "requiresReview": req.Operation == "episode.rewrite"}}}
	ids := make([]string, 0, len(prepared.Segments))
	for _, segment := range prepared.Segments {
		ids = append(ids, segment.ID)
	}
	p.View.Scope["segmentIds"] = ids
	jobs := make([]string, 0, len(prepared.Withdrawn))
	for _, job := range prepared.Withdrawn {
		jobs = append(jobs, job.ID)
	}
	p.View.Effects["withdrawsQueuedJobIds"] = jobs
	p.View.Pricing.State, p.View.Pricing.Kind, p.View.Pricing.IncludesText = "partial", "usage_dependent_text", true
	p.View.Budget, err = s.StudioDramaBudget(ctx, scope.Owner, projectID)
	if err != nil {
		return nil, err
	}
	p.Token = dramaActionPreviewToken{Version: 1, Owner: scope.Owner, Product: scope.Product, Workspace: scope.Workspace, ProjectID: projectID, BudgetID: prepared.BudgetID, IntentHash: dramaPreviewHash(req), SnapshotHash: prepared.SnapshotHash, Expires: time.Now().Add(5 * time.Minute).Unix()}
	return p, nil
}

func (s *Service) validateDramaTextPreview(scope dramaCommandScope, projectID, token string, req DramaActionPreviewRequest, prepared *dramaTextActionPrepared) error {
	var frozen dramaActionPreviewToken
	if len(token) > 32768 || s.decryptStudioValue(token, &frozen) != nil || frozen.Version != 1 || frozen.Expires < time.Now().Unix() || frozen.Owner != scope.Owner || frozen.Product != scope.Product || frozen.Workspace != scope.Workspace || frozen.ProjectID != projectID || frozen.BudgetID != prepared.BudgetID || frozen.IntentHash != dramaPreviewHash(req) || frozen.SnapshotHash != prepared.SnapshotHash {
		return dramaPreviewStale()
	}
	return nil
}

func validateLockedDramaTextModels(repo *repository.Repository, s *Service, owner, projectID string, prepared *dramaTextActionPrepared) error {
	root, err := repo.StudioExecution(owner, projectID)
	if err != nil {
		return err
	}
	var authority studioDramaAuthority
	if s.decryptStudioValue(root.EnvelopeEncrypted, &authority) != nil || authority.BudgetID != prepared.BudgetID {
		return dramaPreviewStale()
	}
	for name, frozen := range prepared.Models {
		current, ok := authority.Models[name]
		if !ok || dramaPreviewHash(frozen) != dramaPreviewHash(current) {
			return dramaPreviewStale()
		}
	}
	input, err := dramaTextInputHash(repo, projectID, prepared.Episode.ID, prepared.Segments)
	if err != nil {
		return err
	}
	if input != prepared.InputHash {
		return dramaPreviewStale()
	}
	return nil
}

func dramaTextInputHash(repo *repository.Repository, projectID, episodeID string, selected []model.DramaSegment) (string, error) {
	p, err := repo.DramaProduction(projectID)
	if err != nil {
		return "", err
	}
	episode, err := repo.DramaEpisode(projectID, episodeID)
	if err != nil {
		return "", err
	}
	segments := make([]model.DramaSegment, 0, len(selected))
	for _, before := range selected {
		current, err := repo.DramaSegment(projectID, before.ID)
		if err != nil {
			return "", err
		}
		segments = append(segments, *current)
	}
	shots, err := repo.DramaShots(episodeID)
	if err != nil {
		return "", err
	}
	casts, err := repo.DramaCasts(projectID)
	if err != nil {
		return "", err
	}
	chapters, err := repo.DramaChaptersByIDs(projectID, decodeStringList(episode.ChapterIDsJSON))
	if err != nil {
		return "", err
	}
	jobs, err := repo.ActiveDramaEpisodeJobs(projectID, episodeID, -1)
	if err != nil {
		return "", err
	}
	return dramaPreviewHash(struct {
		Settings    string
		Bible       string
		Status      string
		PauseReason string
		Episode     *model.DramaEpisode
		Segments    []model.DramaSegment
		Shots       []model.DramaShot
		Casts       []model.DramaCast
		Chapters    []model.ProjectUnit
		Jobs        []model.DramaJob
	}{p.SettingsJSON, p.BibleJSON, p.Status, p.PauseReason, episode, segments, shots, casts, chapters, jobs}), nil
}
