package app

import (
	"errors"
	"slices"
	"strings"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type DramaSavePreviewInput struct {
	Segment  *UpdateDramaSegmentRequest  `json:"segment,omitempty"`
	Shot     *UpdateDramaShotRequest     `json:"shot,omitempty"`
	Chapter  *UpdateDramaChapterRequest  `json:"chapter,omitempty"`
	Cast     *UpdateDramaCastRequest     `json:"cast,omitempty"`
	Settings *UpdateDramaSettingsRequest `json:"settings,omitempty"`
}
type DramaSaveImpactItem struct {
	EpisodeID       string `json:"episodeId"`
	EpisodeRevision int64  `json:"episodeRevision"`
	SegmentID       string `json:"segmentId,omitempty"`
	Index           int    `json:"index,omitempty"`
	Revision        int64  `json:"revision"`
	Effect          string `json:"effect"`
}

var errDramaSavePreviewCaptured = errors.New("drama save preview captured without applying")

func saveActionRequest(operation string, target DramaActionTarget, input DramaSavePreviewInput) DramaActionPreviewRequest {
	return DramaActionPreviewRequest{Operation: operation, Target: target, Input: DramaActionPreviewInput{Edit: &input}, DispatchPolicy: DramaDispatchSelectedOnly}
}

func (s *Service) prepareStudioDramaSavePreview(scope dramaCommandScope, projectID string, req DramaActionPreviewRequest) (*dramaActionPrepared, error) {
	edit := req.Input.Edit
	if edit == nil || req.DispatchPolicy != DramaDispatchSelectedOnly || req.Input.Release != nil || req.Input.RegenerateAll != nil || req.Input.Adopt != nil || req.Input.Rewrite != nil || req.Input.VideoModel != nil {
		return nil, BadAuthRequest("请提供当前保存操作的字段")
	}
	count := 0
	for _, yes := range []bool{edit.Segment != nil, edit.Shot != nil, edit.Chapter != nil, edit.Cast != nil, edit.Settings != nil} {
		if yes {
			count++
		}
	}
	if count != 1 {
		return nil, BadAuthRequest("影响预览每次只检查一种保存操作")
	}
	_, p, err := s.dramaForUser(scope.Owner, projectID)
	if err != nil {
		return nil, err
	}
	fields := map[string]any{}
	changed := false
	objectID := ""
	selectedSegments := []model.DramaSegment{}
	affectedEpisodes := []model.DramaEpisode{}
	switch req.Operation {
	case "segment.edit":
		if edit.Segment == nil || req.Target.EpisodeID == "" || len(req.Target.Segments) != 1 {
			return nil, BadAuthRequest("缺少片段保存目标")
		}
		if err := dramaRequireEditVersion(edit.Segment.ExpectedRevision); err != nil {
			return nil, err
		}
		if edit.Segment.ExpectedSegmentID == "" {
			return nil, BadAuthRequest("保存需要原片段标识")
		}
		capture := func(segment model.DramaSegment, next map[string]any, guard func(*repository.Repository) error) error {
			if guard != nil {
				if err := guard(s.repo); err != nil {
					return err
				}
			}
			objectID = segment.ID
			fields = map[string]any{}
			for key, value := range next {
				if different, _ := repository.DramaSegmentEditChanges(segment, map[string]any{key: value}); different {
					fields[key] = value
				}
			}
			changed, _ = repository.DramaSegmentEditChanges(segment, next)
			if changed {
				selectedSegments = append(selectedSegments, segment)
			}
			return errDramaSavePreviewCaptured
		}
		if edit.Segment.CandidateJobID != "" {
			err = s.adoptDramaPromptCandidate(scope.Owner, projectID, req.Target.EpisodeID, req.Target.Segments[0], *edit.Segment, capture)
		} else {
			err = s.updateDramaSegmentWithCommit(scope.Owner, projectID, req.Target.EpisodeID, req.Target.Segments[0], *edit.Segment, nil, capture)
		}
		if !errors.Is(err, errDramaSavePreviewCaptured) {
			return nil, err
		}
	case "shot.edit":
		if edit.Shot == nil || req.Target.ShotID == "" {
			return nil, BadAuthRequest("缺少镜头保存目标")
		}
		if err := validateDramaShotCommandVersions(edit.Shot.ExpectedEpisodeRevision, edit.Shot.ExpectedSegmentRevision, edit.Shot.ExpectedSegmentID); err != nil {
			return nil, err
		}
		_, err = s.updateDramaShotWithCommit(scope.Owner, projectID, req.Target.ShotID, *edit.Shot, func(plan *dramaShotUpdatePlan, segment model.DramaSegment, _ map[string]any, checks []repository.DramaRevisionCheck) error {
			if err := s.checkDramaStructureReadVersions(projectID, checks); err != nil {
				return err
			}
			objectID, fields, changed = plan.Shot.ID, plan.Fields, len(plan.Fields) > 0
			if changed {
				selectedSegments = append(selectedSegments, segment)
			}
			return errDramaSavePreviewCaptured
		})
		if !errors.Is(err, errDramaSavePreviewCaptured) {
			return nil, err
		}
	case "chapter.edit":
		if edit.Chapter == nil || req.Target.ChapterID == "" {
			return nil, BadAuthRequest("缺少章节保存目标")
		}
		if err := dramaRequireEditVersion(edit.Chapter.ExpectedRevision); err != nil {
			return nil, err
		}
		chapter, err := s.repo.ProjectUnit(projectID, req.Target.ChapterID)
		if err != nil {
			return nil, dramaLookupError(err)
		}
		if chapter.Kind != model.ProjectUnitKindChapter {
			return nil, BadAuthRequest("只能修改原文章节")
		}
		if err := checkDramaReadRevision(projectID, "chapter", chapter.ID, edit.Chapter.ExpectedRevision, chapter.Revision); err != nil {
			return nil, err
		}
		fields, err = prepareDramaChapterFields(*chapter, *edit.Chapter)
		if err != nil {
			return nil, err
		}
		objectID, changed = chapter.ID, len(fields) > 0
		if _, sourceChanged := fields["source_text"]; sourceChanged {
			episodes, err := s.repo.DramaEpisodes(projectID)
			if err != nil {
				return nil, err
			}
			for _, episode := range episodes {
				if slices.Contains(decodeStringList(episode.ChapterIDsJSON), chapter.ID) {
					affectedEpisodes = append(affectedEpisodes, episode)
				}
			}
		}
	case "cast.edit":
		if edit.Cast == nil || req.Target.CastID == "" {
			return nil, BadAuthRequest("缺少资产保存目标")
		}
		if err := dramaRequireEditVersion(edit.Cast.ExpectedRevision); err != nil {
			return nil, err
		}
		cast, err := s.repo.DramaCast(projectID, req.Target.CastID)
		if err != nil {
			return nil, dramaLookupError(err)
		}
		if err := checkDramaReadRevision(projectID, "cast", cast.ID, edit.Cast.ExpectedRevision, cast.Revision); err != nil {
			return nil, err
		}
		fields, err = prepareDramaCastFields(*cast, *edit.Cast)
		if err != nil {
			return nil, err
		}
		objectID, changed = cast.ID, len(fields) > 0
		textChanged := false
		for _, key := range []string{"name", "appearance", "description", "voice_instructions", "aliases_json"} {
			_, ok := fields[key]
			textChanged = textChanged || ok
		}
		if textChanged {
			shots, err := s.repo.DramaShotsReferencingCast(projectID, cast.ID)
			if err != nil {
				return nil, err
			}
			seen := map[string]bool{}
			for _, shot := range shots {
				rows, err := s.repo.DramaSegments(shot.EpisodeID)
				if err != nil {
					return nil, err
				}
				for _, segment := range rows {
					if segment.SegmentIndex == shot.SegmentIndex && !seen[segment.ID] {
						seen[segment.ID] = true
						selectedSegments = append(selectedSegments, segment)
					}
				}
			}
		}
	case "settings.edit":
		if edit.Settings == nil {
			return nil, BadAuthRequest("缺少设置保存字段")
		}
		if err := dramaRequireEditVersion(edit.Settings.ExpectedRevision); err != nil {
			return nil, err
		}
		if err := checkDramaReadRevision(projectID, "production", projectID, edit.Settings.ExpectedRevision, p.Revision); err != nil {
			return nil, err
		}
		if edit.Settings.BudgetMicrocredits != nil {
			return nil, BadAuthRequest("本次整剧总额由 Platform 原预算管理，当前合同不支持修改总额")
		}
		if edit.Settings.Settings != nil {
			next, err := s.prepareDramaSettingsWithPlatformValidation(scope.Owner, p, *edit.Settings.Settings, func(next DramaSettings) error {
				cached, err := s.readStudioDramaCachedAuthority(scope.Owner, projectID)
				if err != nil {
					return err
				}
				if err := s.validateStudioDramaSettingsAuthority(next, cached); err == nil {
					return nil
				}
				choices := next.Models
				_, authority, _, err := s.readStudioDramaModelExpansion(scope.Owner, projectID, map[string][]DramaModelChoice{"text": {choices.Text, choices.textFor(DramaStepBible), choices.textFor(DramaStepScript), choices.textFor(DramaStepPrompt)}, "image": {choices.imageFor("character"), choices.imageFor("prop"), choices.imageFor("scene")}, "video": {choices.Video}})
				if err != nil {
					return err
				}
				return s.validateStudioDramaSettingsAuthority(next, authority)
			})
			if err != nil {
				return nil, err
			}
			encoded := encodeDramaSettings(next)
			if encoded != p.SettingsJSON {
				fields["settings_json"] = encoded
			}
		}
		objectID, changed = projectID, len(fields) > 0
	default:
		return nil, NewAppError(422, "此保存操作尚未支持影响预览")
	}
	items, canceled, err := s.dramaSaveAffectedItems(p, selectedSegments, affectedEpisodes)
	if err != nil {
		return nil, err
	}
	fieldNames := make([]string, 0, len(fields))
	for name := range fields {
		fieldNames = append(fieldNames, name)
	}
	slices.Sort(fieldNames)
	complete := len(items) <= 100
	countItems := len(items)
	if !complete {
		items = items[:100]
	}
	zero := "0"
	prepared := &dramaActionPrepared{View: DramaActionPreview{Allowed: true, Operation: req.Operation, DispatchPolicy: DramaDispatchSelectedOnly, Scope: map[string]any{"objectId": objectID}, Dependencies: []DramaActionDependency{}, Warnings: []DramaActionDependency{}, Effects: map[string]any{"noOp": !changed, "changedFields": fieldNames, "items": items, "complete": complete, "total": countItems, "cancelsQueuedJobIds": canceled, "resumesProject": false, "preservesExistingResults": true, "preservesManualPrompt": true, "futureSettingsOnly": req.Operation == "settings.edit", "sourceRequiresExplicitRewrite": req.Operation == "chapter.edit"}}, Checks: []repository.DramaRevisionCheck{}}
	prepared.View.Pricing.State, prepared.View.Pricing.Kind, prepared.View.Pricing.QuotedPoints = "available", "no_generation", &zero
	prepared.View.CanAdmitAllAtOnce = true
	prepared.Checks, err = dramaBatchRevisionChecks(s.repo, projectID)
	if err != nil {
		return nil, err
	}
	chapters, err := s.repo.DramaChapterOutline(projectID)
	if err != nil {
		return nil, err
	}
	for _, chapter := range chapters {
		version := chapter.Revision
		prepared.Checks = append(prepared.Checks, repository.DramaRevisionCheck{Kind: "chapter", ID: chapter.ID, Expected: &version})
	}
	prepared.SourceHash, err = dramaSaveSnapshotHash(s.repo, projectID)
	if err != nil {
		return nil, err
	}
	prepared.Token = dramaActionPreviewToken{Version: 1, Owner: scope.Owner, Product: scope.Product, Workspace: scope.Workspace, ProjectID: projectID, IntentHash: dramaPreviewHash(req), SnapshotHash: prepared.SourceHash, Expires: time.Now().Add(5 * time.Minute).Unix()}
	return prepared, nil
}

func (s *Service) dramaSaveAffectedItems(p *model.DramaProduction, selected []model.DramaSegment, sourceEpisodes []model.DramaEpisode) ([]DramaSaveImpactItem, []string, error) {
	items := []DramaSaveImpactItem{}
	canceled := []string{}
	wanted := map[string]bool{}
	direct := map[string]bool{}
	episodeMap := map[string]model.DramaEpisode{}
	settings := parseDramaSettings(p.SettingsJSON)
	for _, segment := range selected {
		direct[segment.ID] = true
		episode, err := s.repo.DramaEpisode(p.ProjectID, segment.EpisodeID)
		if err != nil {
			return nil, nil, err
		}
		episodeMap[episode.ID] = *episode
		rows, err := s.repo.DramaSegments(episode.ID)
		if err != nil {
			return nil, nil, err
		}
		for _, row := range rows {
			if row.ID != segment.ID && (settings.parallelVideo() || row.SegmentIndex <= segment.SegmentIndex) {
				continue
			}
			if wanted[row.ID] {
				continue
			}
			wanted[row.ID] = true
			effect := "input_changed_review_required"
			if row.ID != segment.ID {
				effect = "tail_dependency_stale"
			}
			items = append(items, DramaSaveImpactItem{EpisodeID: episode.ID, EpisodeRevision: episode.Revision, SegmentID: row.ID, Index: row.SegmentIndex, Revision: row.Revision, Effect: effect})
		}
	}
	for _, episode := range sourceEpisodes {
		items = append(items, DramaSaveImpactItem{EpisodeID: episode.ID, EpisodeRevision: episode.Revision, Revision: episode.Revision, Effect: "source_changed_explicit_rewrite_required"})
	}
	jobs, err := s.repo.DramaJobsByStatus(p.ProjectID, model.DramaJobQueued)
	if err != nil {
		return nil, nil, err
	}
	for _, job := range jobs {
		if _, ok := episodeMap[job.EpisodeID]; !ok {
			continue
		}
		if job.Kind != model.DramaJobSegmentPrompt && job.Kind != model.DramaJobSegmentVideo && job.Kind != model.DramaJobRender && job.Kind != model.DramaJobCompose {
			continue
		}
		if p.Status != model.DramaStatusWaiting && !settings.parallelVideo() || direct[job.ShotID] || job.Kind == model.DramaJobRender || job.Kind == model.DramaJobCompose {
			canceled = append(canceled, job.ID)
		}
	}
	slices.Sort(canceled)
	slices.SortFunc(items, func(a, b DramaSaveImpactItem) int {
		if a.EpisodeID != b.EpisodeID {
			return strings.Compare(a.EpisodeID, b.EpisodeID)
		}
		return a.Index - b.Index
	})
	return items, canceled, nil
}

func dramaSaveSnapshotHash(repo *repository.Repository, projectID string) (string, error) {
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
	chapters, err := repo.DramaChapterOutline(projectID)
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
	jobs, err := repo.DramaJobsByStatus(projectID, model.DramaJobQueued, model.DramaJobRunning)
	if err != nil {
		return "", err
	}
	slices.SortFunc(jobs, func(a, b model.DramaJob) int { return strings.Compare(a.ID, b.ID) })
	return dramaPreviewHash(struct {
		Settings string
		Status   string
		Stage    string
		Episodes []model.DramaEpisode
		Casts    []model.DramaCast
		Chapters []model.ProjectUnit
		Segments []model.DramaSegment
		Shots    []model.DramaShot
		Jobs     []model.DramaJob
	}{p.SettingsJSON, p.Status, p.Stage, episodes, casts, chapters, segments, shots, jobs}), nil
}

func (s *Service) bindDramaSavePreview(intent model.DramaCommand, token string, req DramaActionPreviewRequest) (*dramaActionPrepared, error) {
	if token == "" {
		return nil, nil
	}
	scope := dramaCommandScope{Owner: intent.UserID, Product: intent.Product, Workspace: intent.WorkspaceID}
	preview, err := s.prepareStudioDramaSavePreview(scope, intent.ProjectID, req)
	if err != nil {
		return nil, err
	}
	if err := s.validateDramaAdoptionPreview(scope, intent.ProjectID, token, req, preview); err != nil {
		return nil, err
	}
	return preview, nil
}

func (s *Service) applyDramaSavePreview(repo *repository.Repository, projectID string, preview *dramaActionPrepared, apply func(*repository.Repository) (repository.DramaCommandOutcome, error)) (repository.DramaCommandOutcome, error) {
	if preview == nil {
		return apply(repo)
	}
	var result repository.DramaCommandOutcome
	err := repo.WithDramaEditRevisions(projectID, preview.Checks, func(tx *repository.Repository) error {
		hash, err := dramaSaveSnapshotHash(tx, projectID)
		if err != nil {
			return err
		}
		if hash != preview.SourceHash {
			return dramaPreviewStale()
		}
		result, err = apply(tx)
		return err
	})
	return result, err
}
