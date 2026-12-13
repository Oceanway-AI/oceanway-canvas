package app

import (
	"context"
	"errors"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type DramaRetryPreviewInput struct {
	Scope string `json:"scope"`
}

type dramaRetryAction struct {
	JobID     string `json:"jobId,omitempty"`
	TaskID    string `json:"taskId,omitempty"`
	ObjectID  string `json:"objectId"`
	EpisodeID string `json:"episodeId,omitempty"`
	Kind      string `json:"kind"`
	Mode      string `json:"mode"`
}

func retryCommandPreviewRequest(req RetryFailedDramaCommandRequest) DramaActionPreviewRequest {
	return DramaActionPreviewRequest{Operation: "retry_failed", Input: DramaActionPreviewInput{Retry: &DramaRetryPreviewInput{Scope: req.Scope}}, ExpectedProductionRevision: req.ExpectedProductionRevision, DispatchPolicy: req.DispatchPolicy}
}

func (s *Service) dramaRetryActions(repo *repository.Repository, owner string, p *model.DramaProduction, scope string) ([]dramaRetryAction, error) {
	kind := ""
	if scope == "images" {
		kind = model.DramaJobCastImage
	}
	if scope == "videos" {
		kind = model.DramaJobSegmentVideo
	}
	failed, err := repo.DramaJobsByStatus(p.ProjectID, model.DramaJobFailed)
	if err != nil {
		return nil, err
	}
	segments, err := repo.FailedDramaSegments(p.ProjectID, 0)
	if err != nil {
		return nil, err
	}
	castIDs, err := repo.FailedDramaCastIDs(p.ProjectID)
	if err != nil {
		return nil, err
	}
	unlocked := []string{}
	for _, id := range castIDs {
		cast, err := repo.DramaCast(p.ProjectID, id)
		if err != nil {
			return nil, err
		}
		if !cast.Locked {
			unlocked = append(unlocked, id)
		}
	}
	episodes, err := repo.DramaEpisodes(p.ProjectID)
	if err != nil {
		return nil, err
	}
	failed = currentDramaRetryJobs(p, failed, unlocked, segments, episodes, kind)
	actions := []dramaRetryAction{}
	known := map[string]bool{}
	for _, job := range failed {
		_, mode, err := s.inspectOriginalDramaRetry(repo, owner, &job)
		if err != nil {
			return nil, err
		}
		object := firstNonEmpty(job.ShotID, job.CastID, job.EpisodeID, p.ProjectID)
		actions = append(actions, dramaRetryAction{JobID: job.ID, TaskID: job.TaskID, ObjectID: object, EpisodeID: job.EpisodeID, Kind: job.Kind, Mode: mode})
		known[job.Kind+":"+object] = true
	}
	add := func(kind, id, episode string) {
		if !known[kind+":"+id] {
			actions = append(actions, dramaRetryAction{ObjectID: id, EpisodeID: episode, Kind: kind, Mode: "regenerate"})
			known[kind+":"+id] = true
		}
	}
	if scope != "videos" {
		for _, id := range unlocked {
			add(model.DramaJobCastImage, id, "")
		}
	}
	if scope != "images" {
		for _, segment := range segments {
			if segment.VideoStatus == model.DramaMediaFailed {
				add(model.DramaJobSegmentVideo, segment.ID, segment.EpisodeID)
			}
			if scope == "all" && segment.PromptStatus == model.DramaMediaFailed {
				add(model.DramaJobSegmentPrompt, segment.ID, segment.EpisodeID)
			}
		}
	}
	if scope == "all" {
		for _, episode := range episodes {
			if episode.Error != "" && episode.Stage == model.DramaEpisodeScript {
				add(model.DramaJobScript, episode.ID, episode.ID)
			}
		}
	}
	slices.SortFunc(actions, func(a, b dramaRetryAction) int { return strings.Compare(a.Kind+":"+a.ObjectID, b.Kind+":"+b.ObjectID) })
	return actions, nil
}

func (s *Service) dramaRetrySnapshotHash(repo *repository.Repository, owner, projectID, scope string) (string, error) {
	p, err := repo.DramaProduction(projectID)
	if err != nil {
		return "", err
	}
	actions, err := s.dramaRetryActions(repo, owner, p, scope)
	if err != nil {
		return "", err
	}
	root, err := repo.StudioExecution(owner, projectID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		root = nil
	} else if err != nil {
		return "", err
	}
	sources, err := dramaRetrySourceHashes(repo, p, actions)
	if err != nil {
		return "", err
	}
	jobs, err := repo.DramaJobsByStatus(projectID, model.DramaJobFailed, model.DramaJobQueued, model.DramaJobRunning)
	if err != nil {
		return "", err
	}
	slices.SortFunc(jobs, func(a, b model.DramaJob) int { return strings.Compare(a.ID, b.ID) })
	jobHashes := []string{}
	for _, job := range jobs {
		object := firstNonEmpty(job.ShotID, job.CastID, job.EpisodeID, projectID)
		if !slices.ContainsFunc(actions, func(action dramaRetryAction) bool { return action.Kind == job.Kind && action.ObjectID == object }) {
			continue
		}
		jobHashes = append(jobHashes, dramaPreviewHash(struct {
			ID, Kind, Status, EpisodeID, ShotID, CastID, TaskID, Payload, Result, Attempts string
			Attempt                                                                        int
			RunWhilePaused                                                                 bool
		}{job.ID, job.Kind, job.Status, job.EpisodeID, job.ShotID, job.CastID, job.TaskID, job.PayloadJSON, job.ResultJSON, job.AttemptsJSON, job.Attempt, job.RunWhilePaused}))
	}
	tasks := []string{}
	executions := []model.StudioExecution{}
	for _, action := range actions {
		if action.TaskID == "" {
			continue
		}
		task, err := repo.Task(action.TaskID)
		if err != nil {
			return "", err
		}
		tasks = append(tasks, dramaRetryTaskHash(task))
		execution, err := repo.StudioExecution(owner, task.ID)
		if err == nil {
			execution.CreatedAt, execution.UpdatedAt = time.Time{}, time.Time{}
			executions = append(executions, *execution)
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return "", err
		}
	}
	p.LastTickAt, p.CreatedAt, p.UpdatedAt = nil, time.Time{}, time.Time{}
	if root != nil {
		root.CreatedAt, root.UpdatedAt = time.Time{}, time.Time{}
	}
	return dramaPreviewHash(struct {
		Scope      string
		Production *model.DramaProduction
		Root       *model.StudioExecution
		Actions    []dramaRetryAction
		Sources    []string
		Jobs       []string
		Tasks      []string
		Executions []model.StudioExecution
	}{scope, p, root, actions, sources, jobHashes, tasks, executions}), nil
}

func (s *Service) prepareStudioDramaRetryPreview(ctx context.Context, session platformclient.SessionContext, scope dramaCommandScope, projectID string, req DramaActionPreviewRequest) (*dramaActionPrepared, error) {
	if req.Input.Retry == nil || req.Input.Adopt != nil || req.Input.Rewrite != nil || req.Input.VideoModel != nil || req.Input.RestyleSegments || req.Input.OnlySelected || req.Target.EpisodeID != "" || req.Target.CastID != "" || len(req.Target.Segments) > 0 || len(req.ExpectedSegments) > 0 {
		return nil, BadAuthRequest("失败重试仅接受原失败范围")
	}
	if err := dramaRequireEditVersion(req.ExpectedProductionRevision); err != nil {
		return nil, err
	}
	kind := req.Input.Retry.Scope
	if kind != "all" && kind != "images" && kind != "videos" {
		return nil, BadAuthRequest("未知的失败重试范围")
	}
	if req.DispatchPolicy != DramaDispatchSelectedOnly {
		return nil, BadAuthRequest("失败重试派发范围不匹配")
	}
	project, row, err := s.dramaForUser(scope.Owner, projectID)
	if err != nil {
		return nil, err
	}
	if err := checkDramaReadRevision(projectID, "production", projectID, req.ExpectedProductionRevision, row.Revision); err != nil {
		return nil, err
	}
	if row.Status == model.DramaStatusDraft {
		return nil, BadAuthRequest("请先开始制作")
	}
	sourceHash, err := s.dramaRetrySnapshotHash(s.repo, scope.Owner, projectID, kind)
	if err != nil {
		return nil, err
	}
	actions, err := s.dramaRetryActions(s.repo, scope.Owner, row, kind)
	if err != nil {
		return nil, err
	}
	p := &dramaActionPrepared{Bindings: map[string]dramaPreviewMediaBinding{}, View: DramaActionPreview{Allowed: true, Operation: "retry_failed", DispatchPolicy: req.DispatchPolicy, Scope: map[string]any{"kind": kind, "actions": actions}, Effects: map[string]any{"preservesOldResults": true, "resumesProject": false, "submitsNewModels": false}, Dependencies: []DramaActionDependency{}, Warnings: []DramaActionDependency{}}}
	newCount := 0
	unknownSettlement := false
	for _, action := range actions {
		unknownSettlement = unknownSettlement || action.Mode == "recover_original"
		if action.Mode == "regenerate" {
			newCount++
		}
		if action.JobID == "" {
			p.View.Warnings = append(p.View.Warnings, DramaActionDependency{ObjectID: action.ObjectID, Reason: "retry_slot_without_job", Message: "当前失败槽位没有可恢复作业，将明确新建生成作业"})
		}
	}
	p.View.Effects["submitsNewModels"] = newCount > 0
	p.View.Pricing.Kind, p.View.Pricing.State = "original_request_recovery", "not_applicable"
	budgetID := ""
	if len(actions) > 0 {
		root, err := s.repo.StudioExecution(scope.Owner, projectID)
		if err != nil {
			return nil, err
		}
		var authority studioDramaAuthority
		if s.decryptStudioValue(root.EnvelopeEncrypted, &authority) != nil || authority.Payer != scope.Owner || authority.Workspace != scope.Workspace || authority.Product != "" && authority.Product != scope.Product || authority.BudgetID == "" {
			return nil, Forbidden("原作品预算授权与当前空间不符")
		}
		if newCount > 0 {
			if err := s.requireDramaCommandBudget(root, scope, row); err != nil {
				return nil, err
			}
		}
		budgetID = authority.BudgetID
		p.View.Budget, err = s.StudioDramaBudget(ctx, scope.Owner, projectID)
		if err != nil {
			return nil, err
		}
		if newCount > 0 && strings.Trim(p.View.Budget.RemainingPoints, "0.") == "" {
			return nil, dramaRunBudgetExhaustedError()
		}
		p.Run = &dramaRun{s: s, project: project, production: row, settings: parseDramaSettings(row.SettingsJSON), meta: parseDramaBibleMeta(row.BibleJSON), platformRun: &authority}
		if err := p.Run.loadCasts(); err != nil {
			return nil, err
		}
	}
	for _, action := range actions {
		if action.Mode != "regenerate" {
			p.View.Warnings = append(p.View.Warnings, DramaActionDependency{ObjectID: action.ObjectID, Reason: action.Mode, Message: "仅恢复原任务或处理原结果，原请求结算仍以平台为准"})
			continue
		}
		if action.Kind != model.DramaJobCastImage && action.Kind != model.DramaJobSegmentVideo {
			p.View.Pricing.IncludesText = true
			continue
		}
		mediaReq := DramaActionPreviewRequest{DispatchPolicy: DramaDispatchSelectedOnly, ExpectedProductionRevision: req.ExpectedProductionRevision}
		if action.Kind == model.DramaJobCastImage {
			cast, err := s.repo.DramaCast(projectID, action.ObjectID)
			if err != nil {
				return nil, err
			}
			mediaReq.Operation = "cast.regenerate"
			mediaReq.Target.CastID = cast.ID
			mediaReq.ExpectedRevision = &cast.Revision
		} else {
			segment, err := s.repo.DramaSegment(projectID, action.ObjectID)
			if err != nil {
				return nil, err
			}
			episode, err := s.repo.DramaEpisode(projectID, segment.EpisodeID)
			if err != nil {
				return nil, err
			}
			assetState, err := loadDramaEpisodeAssets(s.repo, projectID, segment.EpisodeID)
			if err != nil {
				return nil, err
			}
			if !assetState.Ready {
				dependency := DramaActionDependency{ObjectID: episode.ID, Reason: dramaEpisodeAssetsNotReady, Message: assetState.message()}
				if kind == "all" {
					p.View.Warnings = append(p.View.Warnings, dependency)
				} else {
					p.View.Dependencies = append(p.View.Dependencies, dependency)
					p.View.Allowed = false
				}
				continue
			}
			if !dramaPromptReady(*segment) {
				p.View.Warnings = append(p.View.Warnings, DramaActionDependency{ObjectID: segment.ID, Reason: "retry_dependency_pending", Message: "视频需等待原提示词或审阅依赖，当前不能确定完整报价"})
				continue
			}
			pendingReferences, err := s.dramaRetryPendingReferenceImages(*segment, actions, p.Run.casts)
			if err != nil {
				return nil, err
			}
			if pendingReferences {
				p.View.Warnings = append(p.View.Warnings, DramaActionDependency{ObjectID: segment.ID, Reason: "retry_reference_images_pending", Message: "等待本次恢复或重新生成的参考图，当前不能冻结视频请求报价"})
				continue
			}
			mediaReq.Operation = "segment.generate"
			mediaReq.Input.OnlySelected = true
			mediaReq.Target = DramaActionTarget{EpisodeID: segment.EpisodeID, Segments: []int{segment.SegmentIndex}}
			mediaReq.ExpectedEpisodeRevision = &episode.Revision
			mediaReq.ExpectedSegments = []DramaActionSegmentVersion{{ID: segment.ID, Index: segment.SegmentIndex, Revision: segment.Revision}}
		}
		media, err := s.prepareStudioDramaAction(ctx, session, scope, projectID, mediaReq)
		if err != nil {
			return nil, err
		}
		for _, dependency := range media.View.Dependencies {
			switch dependency.Reason {
			case "base_image_pending", "previous_tail_pending", "segment_not_ready", "prompt_needs_review":
				p.View.Warnings = append(p.View.Warnings, dependency)
			default:
				p.View.Dependencies = append(p.View.Dependencies, dependency)
				p.View.Allowed = false
			}
		}
		for id, binding := range media.Bindings {
			p.Bindings[id] = binding
		}
	}
	if newCount > 0 {
		p.View.Pricing.State, p.View.Pricing.Kind = "partial", "retry_generation"
		if len(p.Bindings) == newCount && !unknownSettlement {
			amount := new(big.Rat)
			for _, binding := range p.Bindings {
				value, _ := new(big.Rat).SetString(binding.QuotedPoints)
				amount.Add(amount, value)
			}
			value := strings.TrimRight(strings.TrimRight(amount.FloatString(18), "0"), ".")
			if value == "" {
				value = "0"
			}
			p.View.Pricing.QuotedPoints = &value
			p.View.Pricing.State = "available"
			remaining, ok := new(big.Rat).SetString(p.View.Budget.RemainingPoints)
			p.View.CanAdmitAllAtOnce = ok && remaining.Cmp(amount) >= 0
		} else {
			p.View.Warnings = append(p.View.Warnings, DramaActionDependency{Reason: "retry_quote_partial", Message: "部分重试含文字或未就绪依赖，不能把已知报价当成本次总额"})
		}
	}
	p.SourceHash, err = s.dramaRetrySnapshotHash(s.repo, scope.Owner, projectID, kind)
	if err != nil {
		return nil, err
	}
	if p.SourceHash != sourceHash {
		return nil, dramaPreviewStale()
	}
	p.Token = dramaActionPreviewToken{Version: 1, Owner: scope.Owner, Product: scope.Product, Workspace: scope.Workspace, ProjectID: projectID, BudgetID: budgetID, IntentHash: dramaPreviewHash(req), SnapshotHash: dramaPreviewHash(struct {
		Source   string
		Bindings map[string]dramaPreviewMediaBinding
	}{p.SourceHash, p.Bindings}), Expires: time.Now().Add(5 * time.Minute).Unix()}
	return p, nil
}

func (s *Service) dramaRetryPendingReferenceImages(segment model.DramaSegment, actions []dramaRetryAction, casts []model.DramaCast) (bool, error) {
	shots, err := s.repo.DramaShots(segment.EpisodeID)
	if err != nil {
		return false, err
	}
	references := map[string]bool{}
	collectDramaShotCasts(references, dramaSelectedReferenceShots(segment, shots), []int{segment.SegmentIndex})
	for _, action := range actions {
		if action.Kind == model.DramaJobCastImage && references[action.ObjectID] {
			return true, nil
		}
	}
	for _, cast := range casts {
		if references[cast.ID] && mediaBusyStatus(cast.ImageStatus) && !cast.Locked {
			return true, nil
		}
	}
	return false, nil
}

func (s *Service) validateDramaRetryPreview(scope dramaCommandScope, projectID, token string, req DramaActionPreviewRequest, p *dramaActionPrepared) error {
	var frozen dramaActionPreviewToken
	if len(token) > 32768 || s.decryptStudioValue(token, &frozen) != nil || frozen.Version != 1 || frozen.Expires < time.Now().Unix() || frozen.Owner != scope.Owner || frozen.Product != scope.Product || frozen.Workspace != scope.Workspace || frozen.ProjectID != projectID || frozen.BudgetID != p.Token.BudgetID || frozen.IntentHash != dramaPreviewHash(req) || frozen.SnapshotHash != p.Token.SnapshotHash || !p.View.Allowed {
		return dramaPreviewStale()
	}
	return nil
}
