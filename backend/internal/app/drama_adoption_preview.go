package app

import (
	"context"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func adoptionCommandPreviewRequest(episodeID string, index int, req DramaAdoptVideoCommandRequest) DramaActionPreviewRequest {
	adopt := req.AdoptDramaSegmentVideoRequest
	return DramaActionPreviewRequest{Operation: "segment.adopt", Target: DramaActionTarget{EpisodeID: episodeID, Segments: []int{index}}, Input: DramaActionPreviewInput{OnlySelected: true, Adopt: &adopt}, ExpectedProductionRevision: req.ExpectedProductionRevision, ExpectedEpisodeRevision: req.ExpectedEpisodeRevision, DispatchPolicy: req.DispatchPolicy}
}

func (s *Service) dramaAdoptionCascadeScope(repo *repository.Repository, plan *dramaSegmentAdoption) ([]DramaActionSegmentVersion, error) {
	result := []DramaActionSegmentVersion{}
	if plan.unchanged() || plan.cascadeThrough <= plan.segment.SegmentIndex {
		return result, nil
	}
	rows, err := repo.DramaSegments(plan.episode.ID)
	if err != nil {
		return nil, err
	}
	for _, segment := range rows {
		if segment.SegmentIndex > plan.segment.SegmentIndex && segment.SegmentIndex <= plan.cascadeThrough && segment.VideoResourceID != "" {
			result = append(result, DramaActionSegmentVersion{ID: segment.ID, Index: segment.SegmentIndex, Revision: segment.Revision})
		}
	}
	return result, nil
}

func (s *Service) prepareStudioDramaAdoptionPreview(ctx context.Context, scope dramaCommandScope, projectID string, req DramaActionPreviewRequest) (*dramaActionPrepared, error) {
	if req.DispatchPolicy != DramaDispatchSelectedOnly || !req.Input.OnlySelected || req.Target.EpisodeID == "" || req.Target.CastID != "" || len(req.Target.Segments) != 1 || req.Input.Adopt == nil || req.Input.Rewrite != nil || req.Input.Retry != nil || req.Input.VideoModel != nil || req.Input.RestyleSegments || len(req.ExpectedSegments) > 0 {
		return nil, BadAuthRequest("请提供单个视频采用目标与原采用设置")
	}
	if err := dramaRequireEditVersion(req.ExpectedProductionRevision); err != nil {
		return nil, err
	}
	if err := dramaRequireEditVersion(req.ExpectedEpisodeRevision); err != nil {
		return nil, err
	}
	if err := dramaRequireEditVersion(req.Input.Adopt.ExpectedRevision); err != nil {
		return nil, err
	}
	if req.Input.Adopt.ExpectedSegmentID == "" || req.Target.Segments[0] < 0 {
		return nil, BadAuthRequest("采用视频需要原片段标识")
	}
	plan, err := s.prepareDramaSegmentAdoption(scope.Owner, projectID, req.Target.EpisodeID, req.Target.Segments[0], *req.Input.Adopt)
	if err != nil {
		return nil, err
	}
	checks := []repository.DramaRevisionCheck{{Kind: "production", ID: projectID, Expected: req.ExpectedProductionRevision}, {Kind: "episode", ID: plan.episode.ID, Expected: req.ExpectedEpisodeRevision}, {Kind: "segment", ID: plan.segment.ID, Expected: req.Input.Adopt.ExpectedRevision}}
	if err := s.checkDramaStructureReadVersions(projectID, checks); err != nil {
		return nil, err
	}
	cascade, err := s.dramaAdoptionCascadeScope(s.repo, plan)
	if err != nil {
		return nil, err
	}
	for _, target := range cascade {
		revision := target.Revision
		checks = append(checks, repository.DramaRevisionCheck{Kind: "segment", ID: target.ID, Expected: &revision})
	}
	casts, err := s.repo.DramaCasts(projectID)
	if err != nil {
		return nil, err
	}
	for _, cast := range casts {
		revision := cast.Revision
		checks = append(checks, repository.DramaRevisionCheck{Kind: "cast", ID: cast.ID, Expected: &revision})
	}
	p := &dramaActionPrepared{Episode: plan.episode, Segments: []model.DramaSegment{plan.segment}, Checks: checks, View: DramaActionPreview{Allowed: true, Operation: req.Operation, DispatchPolicy: DramaDispatchSelectedOnly, Dependencies: []DramaActionDependency{}, Warnings: []DramaActionDependency{}, Scope: map[string]any{"episodeId": plan.episode.ID, "segmentId": plan.segment.ID, "segmentIndex": plan.segment.SegmentIndex}, Effects: map[string]any{"resumesProject": false, "preservesOldResults": true, "replacesCurrent": !plan.unchanged(), "affectedSegments": cascade, "cascadeThrough": plan.cascadeThrough, "resourceId": plan.resource.ID}}}
	ids := make([]string, 0, len(cascade))
	for _, target := range cascade {
		ids = append(ids, target.ID)
	}
	p.View.Scope["generatedSegmentIds"] = ids
	budgetID := ""
	if len(cascade) > 0 {
		if _, err := s.prepareDramaTextCommand(ctx, scope, projectID); err != nil {
			return nil, err
		}
		if err := s.validateDramaAdoptionCascade(s.repo, scope, plan, cascade); err != nil {
			return nil, err
		}
		authority, err := s.readStudioDramaAuthority(scope.Owner, projectID)
		if err != nil {
			return nil, err
		}
		budgetID = authority.BudgetID
		p.View.Budget, err = s.StudioDramaBudget(ctx, scope.Owner, projectID)
		if err != nil {
			return nil, err
		}
		p.View.Pricing.State, p.View.Pricing.Kind = "partial", "dependent_media"
		p.View.Warnings = append(p.View.Warnings, DramaActionDependency{ObjectID: plan.segment.ID, Reason: "cascade_tail_quote_pending", Message: "后续段使用新生成的尾帧，完整媒体请求尚不能报价；实际生成仍受原整剧预算限制"})
		p.View.Effects["quotePendingSegmentIds"] = ids
	} else {
		zero := "0"
		p.View.Pricing.State, p.View.Pricing.Kind, p.View.Pricing.QuotedPoints = "available", "no_generation", &zero
		p.View.CanAdmitAllAtOnce = true
	}
	hash, err := s.dramaAdoptionSnapshotHash(s.repo, scope.Owner, plan, cascade)
	if err != nil {
		return nil, err
	}
	p.Token = dramaActionPreviewToken{Version: 1, Owner: scope.Owner, Product: scope.Product, Workspace: scope.Workspace, ProjectID: projectID, BudgetID: budgetID, IntentHash: dramaPreviewHash(req), SnapshotHash: hash, Expires: time.Now().Add(5 * time.Minute).Unix()}
	return p, nil
}

func (s *Service) validateDramaAdoptionPreview(scope dramaCommandScope, projectID, token string, req DramaActionPreviewRequest, prepared *dramaActionPrepared) error {
	var frozen dramaActionPreviewToken
	if len(token) > 32768 || s.decryptStudioValue(token, &frozen) != nil || frozen.Version != 1 || frozen.Expires < time.Now().Unix() || frozen.Owner != scope.Owner || frozen.Product != scope.Product || frozen.Workspace != scope.Workspace || frozen.ProjectID != projectID || frozen.BudgetID != prepared.Token.BudgetID || frozen.IntentHash != prepared.Token.IntentHash || frozen.IntentHash != dramaPreviewHash(req) || frozen.SnapshotHash != prepared.Token.SnapshotHash || !prepared.View.Allowed {
		return dramaPreviewStale()
	}
	return nil
}

func (s *Service) dramaAdoptionSnapshotHash(repo *repository.Repository, owner string, plan *dramaSegmentAdoption, cascade []DramaActionSegmentVersion) (string, error) {
	p, err := repo.DramaProduction(plan.project.ID)
	if err != nil {
		return "", err
	}
	episode, err := repo.DramaEpisode(plan.project.ID, plan.episode.ID)
	if err != nil {
		return "", err
	}
	segments, err := repo.DramaSegments(episode.ID)
	if err != nil {
		return "", err
	}
	shots, err := repo.DramaShots(episode.ID)
	if err != nil {
		return "", err
	}
	casts, err := repo.DramaCasts(plan.project.ID)
	if err != nil {
		return "", err
	}
	resource, err := repo.ResourceForUser(owner, plan.resource.ID)
	if err != nil {
		return "", err
	}
	media := map[string]studioDramaMediaModel{}
	if len(cascade) > 0 {
		root, err := repo.StudioExecution(owner, plan.project.ID)
		if err != nil {
			return "", err
		}
		var authority studioDramaAuthority
		if s.decryptStudioValue(root.EnvelopeEncrypted, &authority) != nil {
			return "", Forbidden("原作品预算授权无法读取")
		}
		settings := parseDramaSettings(p.SettingsJSON)
		for _, target := range cascade {
			for _, segment := range segments {
				if segment.ID == target.ID {
					name := segmentVideoChoice(segment, settings.Models.Video).ModelKey
					media[name] = authority.Media[name]
				}
			}
		}
	}
	return dramaPreviewHash(struct {
		Settings    string
		Status      string
		PauseReason string
		Episode     *model.DramaEpisode
		Segments    []model.DramaSegment
		Shots       []model.DramaShot
		Casts       []model.DramaCast
		Resource    *model.Resource
		Media       map[string]studioDramaMediaModel
		Through     int
	}{p.SettingsJSON, p.Status, p.PauseReason, episode, segments, shots, casts, resource, media, plan.cascadeThrough}), nil
}
