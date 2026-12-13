package app

import (
	"context"
	"encoding/json"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type DramaReleasePreviewInput struct {
	ReleaseDramaMediaRequest
	ExpectedEpisodes []DramaEpisodeVersion `json:"expectedEpisodes,omitempty"`
}

func releaseCommandPreviewRequest(req ReleaseDramaMediaCommandRequest) DramaActionPreviewRequest {
	return DramaActionPreviewRequest{Operation: "media.release", Input: DramaActionPreviewInput{Release: &DramaReleasePreviewInput{ReleaseDramaMediaRequest: req.ReleaseDramaMediaRequest, ExpectedEpisodes: req.ExpectedEpisodes}}, ExpectedProductionRevision: req.ExpectedProductionRevision, DispatchPolicy: req.DispatchPolicy}
}

func prepareDramaReleaseTargets(repo *repository.Repository, p *model.DramaProduction, req ReleaseDramaMediaCommandRequest) ([]string, string, error) {
	policy := req.DispatchPolicy
	if policy == "" && req.Target != "all" {
		policy = DramaDispatchSelectedOnly
	}
	if policy != DramaDispatchSelectedOnly || req.Target == "all" {
		return nil, policy, BadAuthRequest("请选择资产、分镜或视频步骤；全自动请使用制作模式操作")
	}
	if req.Target != "episodes" && req.Target != "assets" && req.Target != "storyboards" && len(req.EpisodeIDs) != 0 {
		return nil, policy, BadAuthRequest("此放行范围不接受集列表")
	}
	ids := slices.Clone(req.EpisodeIDs)
	switch req.Target {
	case "episodes", "assets", "storyboards":
		if req.Target != "assets" && len(ids) == 0 || len(ids) > 500 || len(req.ExpectedEpisodes) != len(ids) {
			return nil, policy, BadAuthRequest("请选择要放行的集并提供读取版本")
		}
		seen := map[string]bool{}
		for _, version := range req.ExpectedEpisodes {
			if seen[version.ID] || !slices.Contains(ids, version.ID) || version.Revision < 0 {
				return nil, policy, BadAuthRequest("所选集与读取版本不匹配")
			}
			seen[version.ID] = true
			episode, err := repo.DramaEpisode(p.ProjectID, version.ID)
			if err != nil {
				return nil, policy, dramaLookupError(err)
			}
			if err := checkDramaReadRevision(p.ProjectID, "episode", version.ID, &version.Revision, episode.Revision); err != nil {
				return nil, policy, err
			}
		}
		if req.Target == "assets" && len(ids) == 0 {
			episodes, err := repo.DramaEpisodes(p.ProjectID)
			if err != nil {
				return nil, policy, err
			}
			for _, episode := range episodes {
				ids = append(ids, episode.ID)
			}
		}
	case "all":
		episodes, err := repo.DramaEpisodes(p.ProjectID)
		if err != nil {
			return nil, policy, err
		}
		for _, episode := range episodes {
			ids = append(ids, episode.ID)
		}
	default:
		return nil, policy, BadAuthRequest("请选择要放行的范围")
	}
	return ids, policy, nil
}

func (s *Service) prepareStudioDramaReleasePreview(ctx context.Context, session platformclient.SessionContext, scope dramaCommandScope, projectID string, req DramaActionPreviewRequest) (*dramaActionPrepared, error) {
	if req.Input.Release == nil || req.Input.Adopt != nil || req.Input.Rewrite != nil || req.Input.VideoModel != nil || req.Target.CastID != "" || req.Target.EpisodeID != "" || len(req.Target.Segments) > 0 {
		return nil, BadAuthRequest("请提供原媒体放行范围")
	}
	if err := dramaRequireEditVersion(req.ExpectedProductionRevision); err != nil {
		return nil, err
	}
	project, p, err := s.dramaForUser(scope.Owner, projectID)
	if err != nil {
		return nil, err
	}
	if err := checkDramaReadRevision(projectID, "production", projectID, req.ExpectedProductionRevision, p.Revision); err != nil {
		return nil, err
	}
	if p.Status == model.DramaStatusDraft {
		return nil, BadAuthRequest("请先开始制作并确认整剧预算")
	}
	input := ReleaseDramaMediaCommandRequest{ReleaseDramaMediaRequest: req.Input.Release.ReleaseDramaMediaRequest, ExpectedProductionRevision: req.ExpectedProductionRevision, ExpectedEpisodes: req.Input.Release.ExpectedEpisodes, DispatchPolicy: req.DispatchPolicy}
	ids, policy, err := prepareDramaReleaseTargets(s.repo, p, input)
	if err != nil {
		return nil, err
	}
	plan, err := prepareDramaReleasedScope(s.repo, p, ids, dramaReleaseOptions{AllAssets: input.Target == "all", AssetsOnly: input.Target == "assets", StoryboardsOnly: input.Target == "storyboards", Paused: dramaScopedInactive(p.Status, policy), RetryFailed: true})
	if err != nil {
		return nil, err
	}
	view := DramaActionPreview{Allowed: true, Operation: req.Operation, DispatchPolicy: policy, Dependencies: []DramaActionDependency{}, Warnings: []DramaActionDependency{}, Scope: map[string]any{"target": input.Target, "episodeIds": ids}, Effects: map[string]any{"resumesProject": policy == DramaDispatchResumeProject && p.Status != model.DramaStatusRunning, "skipped": plan.Skipped, "queuesDependentAssets": plan.QueueCastIDs, "releasesEpisodeIds": plan.ReleaseEpisodeIDs, "permitsQueuedJobIds": plan.PermitJobIDs, "preservesCurrentUntilReady": true}}
	prepared := &dramaActionPrepared{View: view, Bindings: map[string]dramaPreviewMediaBinding{}, PlannedJobs: plan.Jobs}
	for _, item := range plan.Skipped {
		if item.Reason == "storyboard_exists" || item.Reason == "episode_complete" {
			continue
		}
		prepared.View.Warnings = append(prepared.View.Warnings, item)
		if len(plan.Jobs) == 0 {
			prepared.addDependency(item.ObjectID, item.Reason, item.Message)
		}
	}
	prepared.Checks, err = dramaBatchRevisionChecks(s.repo, projectID)
	if err != nil {
		return nil, err
	}
	changed := plan.changed() || policy == DramaDispatchResumeProject && p.Status == model.DramaStatusWaiting
	budgetID := ""
	if changed {
		root, err := s.repo.StudioExecution(scope.Owner, projectID)
		if err != nil {
			return nil, err
		}
		if err := s.requireDramaCommandBudget(root, scope, p); err != nil {
			return nil, err
		}
		authority, err := s.readStudioDramaAuthority(scope.Owner, projectID)
		if err != nil {
			return nil, err
		}
		budgetID = authority.BudgetID
		prepared.Run = &dramaRun{s: s, project: project, production: p, settings: parseDramaSettings(p.SettingsJSON), meta: parseDramaBibleMeta(p.BibleJSON), platformRun: authority}
		if err := prepared.Run.loadCasts(); err != nil {
			return nil, err
		}
		prepared.View.Budget, err = s.StudioDramaBudget(ctx, scope.Owner, projectID)
		if err != nil {
			return nil, err
		}
	}
	pending := policy == DramaDispatchResumeProject && changed
	if pending {
		prepared.View.Pricing.IncludesText = true
		prepared.View.Warnings = append(prepared.View.Warnings, DramaActionDependency{Reason: "future_work_unknown", Message: "恢复整剧还会执行后续尚未成形的步骤，当前报价仅覆盖已明确的媒体请求"})
	}
	jobs := []map[string]any{}
	for _, job := range plan.Jobs {
		kind := "new_generation"
		if job.ID != "" {
			kind = "continue_existing"
		}
		jobs = append(jobs, map[string]any{"jobId": job.ID, "kind": job.Kind, "episodeId": job.EpisodeID, "segmentId": job.ShotID, "castId": job.CastID, "action": kind})
		if job.Status == model.DramaJobRunning {
			continue
		}
		if prepared.Run == nil {
			pending = true
			continue
		}
		quoted, err := s.quoteDramaPlannedJob(ctx, session, prepared, job)
		if err != nil {
			return nil, err
		}
		pending = pending || !quoted
	}
	prepared.View.Scope["jobs"] = jobs
	finishDramaBatchPreviewPrice(prepared, pending, !changed)
	hash, err := s.dramaBatchSnapshotHash(s.repo, scope.Owner, projectID)
	if err != nil {
		return nil, err
	}
	prepared.SourceHash = hash
	snapshot := dramaPreviewHash(struct {
		Source string
		Quotes map[string]dramaPreviewMediaBinding
	}{hash, prepared.Bindings})
	prepared.Token = dramaActionPreviewToken{Version: 1, Owner: scope.Owner, Product: scope.Product, Workspace: scope.Workspace, ProjectID: projectID, BudgetID: budgetID, IntentHash: dramaPreviewHash(req), SnapshotHash: snapshot, Expires: time.Now().Add(5 * time.Minute).Unix()}
	return prepared, nil
}

func (s *Service) quoteDramaPlannedJob(ctx context.Context, session platformclient.SessionContext, p *dramaActionPrepared, job model.DramaJob) (bool, error) {
	run := p.Run
	switch job.Kind {
	case model.DramaJobCastImage:
		cast, err := s.repo.DramaCast(job.ProjectID, job.CastID)
		if err != nil {
			return false, err
		}
		input, waiting, err := run.castImageTask(&job, cast)
		if waiting || !dramaCastHasImageBrief(*cast) {
			p.View.Warnings = append(p.View.Warnings, DramaActionDependency{ObjectID: cast.ID, Reason: "asset_quote_pending", Message: "等待本体参考图或新增设定文本后才能完整报价"})
			return false, nil
		}
		if err != nil {
			p.addDependency(cast.ID, "media_unavailable", err.Error())
			return false, nil
		}
		if err := p.quote(ctx, session, cast.ID, input); err != nil {
			return false, err
		}
		_, ok := p.Bindings[cast.ID]
		return ok, nil
	case model.DramaJobSegmentVideo:
		assetState, err := loadDramaEpisodeAssets(s.repo, job.ProjectID, job.EpisodeID)
		if err != nil {
			return false, err
		}
		if !assetState.Ready {
			p.View.Warnings = append(p.View.Warnings, DramaActionDependency{ObjectID: job.EpisodeID, Reason: dramaEpisodeAssetsNotReady, Message: assetState.message()})
			return false, nil
		}
		segment, err := s.repo.DramaSegment(job.ProjectID, job.ShotID)
		if err != nil {
			return false, err
		}
		choice := segmentVideoChoice(*segment, run.settings.Models.Video)
		media, ok := run.platformRun.Media[choice.ModelKey]
		if !ok || len(media.Variants) == 0 {
			p.addDependency(segment.ID, "model_not_in_budget", "视频型号尚未纳入受管执行合同")
			return false, nil
		}
		rows, err := s.repo.DramaSegments(job.EpisodeID)
		if err != nil {
			return false, err
		}
		shots, err := s.repo.DramaShots(job.EpisodeID)
		if err != nil {
			return false, err
		}
		casts := map[string]model.DramaCast{}
		for _, cast := range run.casts {
			casts[cast.ID] = cast
		}
		var previous *model.DramaSegment
		for i := range rows {
			if rows[i].ID == segment.ID && i > 0 {
				previous = &rows[i-1]
			}
		}
		for _, draft := range buildDramaSegmentDrafts(run.settings, run.meta, shots, casts, rows) {
			if draft.view.Index != segment.SegmentIndex {
				continue
			}
			preparation := dramaSegmentPreparation{videoProfile: run.videoProfile, resource: s.repo.Resource, speakerIndex: dramaSpeakerIndex(casts)}
			request, refs, audios, e := preparation.prepare(run.settings, draft, *segment, previous, casts)
			waitingAsset := false
			for _, reference := range draft.view.Request.References {
				cast := casts[reference.CastID]
				if cast.ImageStatus != model.DramaMediaReady || cast.ImageResourceID == "" {
					waitingAsset = waitingAsset || slices.ContainsFunc(p.PlannedJobs, func(job model.DramaJob) bool {
						return job.Kind == model.DramaJobCastImage && job.CastID == reference.CastID
					})
				}
			}
			if request.FirstFramePending || waitingAsset {
				p.View.Warnings = append(p.View.Warnings, DramaActionDependency{ObjectID: segment.ID, Reason: "video_quote_pending", Message: "等待参考素材或前段尾帧，完整请求报价尚未确定"})
				return false, nil
			}
			if e != nil {
				p.addDependency(segment.ID, "media_unavailable", e.Error())
				return false, nil
			}
			if len(request.UnknownReferences) > 0 {
				p.addDependency(segment.ID, "prompt_needs_review", "请先核对视频提示词引用")
				return false, nil
			}
			input, e := run.segmentMediaTask(&job, *segment, request, refs, audios)
			if e != nil {
				p.addDependency(segment.ID, "media_unavailable", e.Error())
				return false, nil
			}
			if err := p.quote(ctx, session, segment.ID, input); err != nil {
				return false, err
			}
			_, ok := p.Bindings[segment.ID]
			return ok, nil
		}
		p.addDependency(segment.ID, "shots_missing", "视频段缺少分镜")
		return false, nil
	default:
		p.View.Pricing.IncludesText = true
		p.View.Warnings = append(p.View.Warnings, DramaActionDependency{ObjectID: job.ID, Reason: "text_usage_unknown", Message: "文字步骤按实际输入输出结算，未计入确定报价"})
		return false, nil
	}
}

func finishDramaBatchPreviewPrice(p *dramaActionPrepared, pending, noWork bool) {
	p.View.Allowed = len(p.View.Dependencies) == 0
	p.View.Pricing.Kind = "quoted_media"
	total := new(big.Rat)
	for _, binding := range p.Bindings {
		value, _ := new(big.Rat).SetString(binding.QuotedPoints)
		total.Add(total, value)
	}
	if len(p.Bindings) > 0 {
		value := strings.TrimRight(strings.TrimRight(total.FloatString(18), "0"), ".")
		if value == "" {
			value = "0"
		}
		p.View.Pricing.QuotedPoints = &value
	}
	if noWork {
		zero := "0"
		p.View.Pricing.State, p.View.Pricing.Kind, p.View.Pricing.QuotedPoints = "available", "no_generation", &zero
		p.View.CanAdmitAllAtOnce = p.View.Allowed
		return
	}
	p.View.Pricing.State = "available"
	if pending || len(p.Bindings) == 0 {
		p.View.Pricing.State = "partial"
		if p.View.Pricing.QuotedPoints != nil {
			p.View.Effects["quotedSubtotalPoints"] = *p.View.Pricing.QuotedPoints
			p.View.Pricing.QuotedPoints = nil
		}
	}
	if !p.View.Allowed {
		p.View.Pricing.State = "unavailable"
	}
	remaining, ok := new(big.Rat).SetString(p.View.Budget.RemainingPoints)
	p.View.CanAdmitAllAtOnce = p.View.Allowed && !pending && ok && remaining.Cmp(total) >= 0
}

func (s *Service) dramaBatchSnapshotHash(repo *repository.Repository, owner, projectID string) (string, error) {
	p, err := repo.DramaProduction(projectID)
	if err != nil {
		return "", err
	}
	episodes, err := repo.DramaEpisodes(projectID)
	if err != nil {
		return "", err
	}
	casts, err := repo.DramaCasts(projectID)
	if err != nil {
		return "", err
	}
	segments := []model.DramaSegment{}
	shots := []model.DramaShot{}
	for _, episode := range episodes {
		rows, err := repo.DramaSegments(episode.ID)
		if err != nil {
			return "", err
		}
		segments = append(segments, rows...)
		board, err := repo.DramaShots(episode.ID)
		if err != nil {
			return "", err
		}
		shots = append(shots, board...)
	}
	jobs, err := repo.DramaJobsByStatus(projectID, model.DramaJobQueued, model.DramaJobRunning, model.DramaJobFailed)
	if err != nil {
		return "", err
	}
	slices.SortFunc(jobs, func(a, b model.DramaJob) int { return strings.Compare(a.ID, b.ID) })
	root, _ := repo.StudioExecution(owner, projectID)
	var authority studioDramaAuthority
	if root != nil && root.EnvelopeEncrypted != "" {
		if err := s.decryptStudioValue(root.EnvelopeEncrypted, &authority); err != nil {
			return "", err
		}
	}
	return dramaPreviewHash(struct {
		Settings       string
		Status         string
		AssetsReleased bool
		SampleApproved bool
		Episodes       []model.DramaEpisode
		Casts          []model.DramaCast
		Segments       []model.DramaSegment
		Shots          []model.DramaShot
		Jobs           []model.DramaJob
		Authority      studioDramaAuthority
	}{p.SettingsJSON, p.Status, p.AssetsReleased, p.SampleApproved, episodes, casts, segments, shots, jobs, authority}), nil
}

func dramaBatchRevisionChecks(repo *repository.Repository, projectID string) ([]repository.DramaRevisionCheck, error) {
	checks := []repository.DramaRevisionCheck{}
	episodes, err := repo.DramaEpisodes(projectID)
	if err != nil {
		return nil, err
	}
	for _, episode := range episodes {
		revision := episode.Revision
		checks = append(checks, repository.DramaRevisionCheck{Kind: "episode", ID: episode.ID, Expected: &revision})
		rows, err := repo.DramaSegments(episode.ID)
		if err != nil {
			return nil, err
		}
		for _, segment := range rows {
			version := segment.Revision
			checks = append(checks, repository.DramaRevisionCheck{Kind: "segment", ID: segment.ID, Expected: &version})
		}
	}
	casts, err := repo.DramaCasts(projectID)
	if err != nil {
		return nil, err
	}
	for _, cast := range casts {
		revision := cast.Revision
		checks = append(checks, repository.DramaRevisionCheck{Kind: "cast", ID: cast.ID, Expected: &revision})
	}
	return checks, nil
}

func bindDramaReleaseQuotedJobs(plan *dramaReleasePlan, bindings map[string]dramaPreviewMediaBinding) error {
	for i := range plan.Jobs {
		job := &plan.Jobs[i]
		if job.ID != "" {
			continue
		}
		id := job.ShotID
		if job.Kind == model.DramaJobCastImage {
			id = job.CastID
		}
		binding, ok := bindings[id]
		if !ok {
			continue
		}
		var payload dramaRevisionPayload
		if job.PayloadJSON != "" {
			if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
				return err
			}
		}
		payload.PreviewBinding = &binding
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		job.PayloadJSON = string(raw)
	}
	return nil
}
