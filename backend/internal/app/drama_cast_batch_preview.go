package app

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type RegenerateDramaCastsCommandRequest struct {
	RegenerateDramaCastsRequest
	CommandID                  string `json:"commandId"`
	PreviewID                  string `json:"previewId"`
	ExpectedProductionRevision *int64 `json:"expectedProductionRevision"`
}
type dramaCastBatchPlan struct {
	Casts    []model.DramaCast
	Skipped  []DramaActionDependency
	Failed   []DramaActionDependency
	Affected []DramaActionSegmentVersion
}

func castBatchCommandPreviewRequest(req RegenerateDramaCastsCommandRequest) DramaActionPreviewRequest {
	input := req.RegenerateDramaCastsRequest
	return DramaActionPreviewRequest{Operation: "cast.regenerate_all", Input: DramaActionPreviewInput{RegenerateAll: &input}, ExpectedProductionRevision: req.ExpectedProductionRevision, DispatchPolicy: req.DispatchPolicy}
}

func prepareDramaCastBatch(repo *repository.Repository, p *model.DramaProduction, req RegenerateDramaCastsRequest) (*dramaCastBatchPlan, error) {
	if req.Kind != "character" && req.Kind != "prop" && req.Kind != "scene" {
		return nil, BadAuthRequest("请选择要重做的是角色、道具还是场景")
	}
	if req.DispatchPolicy != DramaDispatchSelectedOnly {
		return nil, BadAuthRequest("批量资产重做仅执行所选类别")
	}
	plan := &dramaCastBatchPlan{Casts: []model.DramaCast{}, Skipped: []DramaActionDependency{}, Failed: []DramaActionDependency{}, Affected: []DramaActionSegmentVersion{}}
	casts, err := repo.DramaCasts(p.ProjectID)
	if err != nil {
		return nil, err
	}
	byID := map[string]model.DramaCast{}
	eligible := map[string]bool{}
	for _, cast := range casts {
		byID[cast.ID] = cast
		if cast.Kind != req.Kind {
			continue
		}
		if cast.Locked || mediaBusyStatus(cast.ImageStatus) {
			plan.Skipped = append(plan.Skipped, DramaActionDependency{ObjectID: cast.ID, Reason: "cast_busy_or_locked", Message: "资产已锁定或已有生成请求"})
			continue
		}
		if !dramaCastHasImageBrief(cast) {
			plan.Failed = append(plan.Failed, DramaActionDependency{ObjectID: cast.ID, Reason: "cast_description_missing", Message: "缺少可生成的外观描述"})
			continue
		}
		eligible[cast.ID] = true
	}
	for _, cast := range casts {
		if !eligible[cast.ID] {
			continue
		}
		if cast.ParentID != "" {
			base, ok := byID[cast.ParentID]
			if !ok || !eligible[base.ID] && base.ImageStatus != model.DramaMediaQueued && base.ImageStatus != model.DramaMediaRunning && (base.ImageStatus != model.DramaMediaReady || base.ImageResourceID == "") {
				plan.Failed = append(plan.Failed, DramaActionDependency{ObjectID: cast.ID, Reason: "base_image_unavailable", Message: "角色基础图无法用于本次造型重做"})
				continue
			}
		}
		plan.Casts = append(plan.Casts, cast)
	}
	slices.SortStableFunc(plan.Casts, func(a, b model.DramaCast) int {
		if (a.ParentID == "") != (b.ParentID == "") {
			if a.ParentID == "" {
				return -1
			}
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
	if req.RestyleSegments {
		seen := map[string]bool{}
		settings := parseDramaSettings(p.SettingsJSON)
		for _, cast := range plan.Casts {
			shots, err := repo.DramaShotsReferencingCast(p.ProjectID, cast.ID)
			if err != nil {
				return nil, err
			}
			for _, shot := range shots {
				rows, err := repo.DramaSegments(shot.EpisodeID)
				if err != nil {
					return nil, err
				}
				for _, segment := range rows {
					if segment.SegmentIndex != shot.SegmentIndex {
						continue
					}
					if segment.VideoStatus != model.DramaMediaReady && segment.VideoStatus != model.DramaMediaRunning && !(segment.VideoStatus == model.DramaMediaQueued && segment.VideoResourceID != "") {
						continue
					}
					for _, affected := range rows {
						if affected.ID == segment.ID || !settings.parallelVideo() && affected.SegmentIndex > segment.SegmentIndex {
							if !seen[affected.ID] {
								seen[affected.ID] = true
								plan.Affected = append(plan.Affected, DramaActionSegmentVersion{ID: affected.ID, Index: affected.SegmentIndex, Revision: affected.Revision})
							}
						}
					}
				}
			}
		}
		slices.SortFunc(plan.Affected, func(a, b DramaActionSegmentVersion) int { return strings.Compare(a.ID, b.ID) })
	}
	return plan, nil
}

func (s *Service) prepareStudioDramaCastBatchPreview(ctx context.Context, session platformclient.SessionContext, scope dramaCommandScope, projectID string, req DramaActionPreviewRequest) (*dramaActionPrepared, error) {
	if req.Input.RegenerateAll == nil || req.Input.Release != nil || req.Input.Adopt != nil || req.Input.Rewrite != nil || req.Input.VideoModel != nil || req.Target.CastID != "" || req.Target.EpisodeID != "" || len(req.Target.Segments) > 0 {
		return nil, BadAuthRequest("请提供批量资产重做范围")
	}
	if err := dramaRequireEditVersion(req.ExpectedProductionRevision); err != nil {
		return nil, err
	}
	input := *req.Input.RegenerateAll
	if input.DispatchPolicy != req.DispatchPolicy {
		return nil, BadAuthRequest("批量资产派发范围不一致")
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
	plan, err := prepareDramaCastBatch(s.repo, p, input)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(plan.Casts))
	for _, cast := range plan.Casts {
		ids = append(ids, cast.ID)
	}
	prepared := &dramaActionPrepared{View: DramaActionPreview{Allowed: true, Operation: req.Operation, DispatchPolicy: DramaDispatchSelectedOnly, Scope: map[string]any{"kind": input.Kind, "castIds": ids}, Dependencies: []DramaActionDependency{}, Warnings: []DramaActionDependency{}, Effects: map[string]any{"resumesProject": false, "preservesCurrentUntilReady": true, "skipped": plan.Skipped, "failed": plan.Failed, "marksStale": plan.Affected}}, Bindings: map[string]dramaPreviewMediaBinding{}}
	prepared.Checks, err = dramaBatchRevisionChecks(s.repo, projectID)
	if err != nil {
		return nil, err
	}
	budgetID := ""
	pending := false
	if len(plan.Casts) > 0 {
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
		for _, cast := range plan.Casts {
			if cast.ParentID != "" && slices.Contains(ids, cast.ParentID) {
				media := authority.Media[prepared.Run.settings.Models.imageFor(cast.Kind).ModelKey]
				canReference := false
				for _, variant := range media.Variants {
					if !variant.GenerationV1 || variant.NativeRequest == nil {
						continue
					}
					for _, slot := range variant.NativeRequest.References {
						canReference = canReference || slot.Role == "reference_image" && (slot.MaxItems == nil || *slot.MaxItems > 0)
					}
				}
				if !canReference {
					prepared.addDependency(cast.ID, "look_reference_unsupported", "当前受管图片变体不支持造型所需的本体参考图")
					continue
				}
				pending = true
				prepared.View.Warnings = append(prepared.View.Warnings, DramaActionDependency{ObjectID: cast.ID, Reason: "base_image_quote_pending", Message: "本体参考图将重做，造型请求待新图就绪后才能完整报价"})
				continue
			}
			quoted, err := s.quoteDramaPlannedJob(ctx, session, prepared, model.DramaJob{ProjectID: projectID, Kind: model.DramaJobCastImage, CastID: cast.ID})
			if err != nil {
				return nil, err
			}
			pending = pending || !quoted
		}
	}
	finishDramaBatchPreviewPrice(prepared, pending, len(plan.Casts) == 0)
	prepared.SourceHash, err = s.dramaBatchSnapshotHash(s.repo, scope.Owner, projectID)
	if err != nil {
		return nil, err
	}
	snapshot := dramaPreviewHash(struct {
		Source string
		Quotes map[string]dramaPreviewMediaBinding
	}{prepared.SourceHash, prepared.Bindings})
	prepared.Token = dramaActionPreviewToken{Version: 1, Owner: scope.Owner, Product: scope.Product, Workspace: scope.Workspace, ProjectID: projectID, BudgetID: budgetID, IntentHash: dramaPreviewHash(req), SnapshotHash: snapshot, Expires: time.Now().Add(5 * time.Minute).Unix()}
	return prepared, nil
}

func (s *Service) RegenerateStudioDramaCastsCommand(ctx context.Context, session platformclient.SessionContext, owner, projectID string, req RegenerateDramaCastsCommandRequest) (DramaCommandReceipt, error) {
	var preview *dramaActionPrepared
	return s.applyStudioDramaProductionCommand(ctx, session, owner, projectID, req.CommandID, "cast.regenerate_all", projectID, req, req.ExpectedProductionRevision, func(repo *repository.Repository, p *model.DramaProduction, root *model.StudioExecution, scope dramaCommandScope) (dramaProductionCommandResult, error) {
		result := dramaProductionCommandResult{Target: req.Kind, DispatchPolicy: DramaDispatchSelectedOnly, JobIDs: []string{}, CastIDs: []string{}}
		if preview == nil {
			return result, dramaPreviewStale()
		}
		err := repo.WithDramaEditRevisions(projectID, preview.Checks, func(tx *repository.Repository) error {
			current, err := s.dramaBatchSnapshotHash(tx, scope.Owner, projectID)
			if err != nil {
				return err
			}
			if current != preview.SourceHash {
				return dramaPreviewStale()
			}
			plan, err := prepareDramaCastBatch(tx, p, req.RegenerateDramaCastsRequest)
			if err != nil {
				return err
			}
			result.Skipped, result.Failed, result.AffectedSegments = plan.Skipped, plan.Failed, plan.Affected
			if len(plan.Casts) == 0 {
				return nil
			}
			if err := s.requireDramaCommandBudget(root, scope, p); err != nil {
				return err
			}
			for _, cast := range plan.Casts {
				job, _, err := queueDramaSelectedCast(tx, projectID, cast.ID, req.RestyleSegments, true)
				if err != nil {
					return err
				}
				if binding, ok := preview.Bindings[cast.ID]; ok {
					payload, _ := json.Marshal(dramaRevisionPayload{Revision: cast.Revision + 1, PreviewBinding: &binding})
					job.PayloadJSON = string(payload)
					if err := tx.BindDramaJobTask(&job, model.DramaJobQueued, ""); err != nil {
						return err
					}
				}
				result.JobIDs = append(result.JobIDs, job.ID)
				result.CastIDs = append(result.CastIDs, cast.ID)
			}
			result.changed = true
			return nil
		})
		return result, err
	}, func(scope dramaCommandScope) error {
		request := castBatchCommandPreviewRequest(req)
		var err error
		preview, err = s.prepareStudioDramaCastBatchPreview(ctx, session, scope, projectID, request)
		if err != nil {
			return err
		}
		return s.validateDramaAdoptionPreview(scope, projectID, req.PreviewID, request, preview)
	})
}
