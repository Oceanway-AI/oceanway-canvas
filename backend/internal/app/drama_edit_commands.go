package app

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type DramaSegmentEditCommandRequest struct {
	UpdateDramaSegmentRequest
	CommandID string `json:"commandId"`
	PreviewID string `json:"previewId,omitempty"`
}
type DramaShotEditCommandRequest struct {
	UpdateDramaShotRequest
	CommandID string `json:"commandId"`
	PreviewID string `json:"previewId,omitempty"`
}
type DramaChapterEditCommandRequest struct {
	UpdateDramaChapterRequest
	CommandID string `json:"commandId"`
	PreviewID string `json:"previewId,omitempty"`
}
type DramaEpisodeEditCommandRequest struct {
	UpdateDramaEpisodeRequest
	CommandID string `json:"commandId"`
}
type DramaEditResult struct {
	Saved           bool   `json:"saved"`
	ObjectType      string `json:"objectType"`
	ObjectID        string `json:"objectId"`
	Revision        int64  `json:"revision"`
	EpisodeID       string `json:"episodeId,omitempty"`
	EpisodeRevision int64  `json:"episodeRevision,omitempty"`
	SegmentID       string `json:"segmentId,omitempty"`
	SegmentRevision int64  `json:"segmentRevision,omitempty"`
	ParentID        string `json:"parentId,omitempty"`
	ParentRevision  int64  `json:"parentRevision,omitempty"`
}
type DramaEditCommandAccepted struct {
	DramaEditResult
	Command DramaCommandReceipt `json:"command"`
}

func dramaEditCommandView(row *model.DramaCommand, replayed bool) (DramaEditCommandAccepted, error) {
	if err := readDramaCommandRejection(row); err != nil {
		return DramaEditCommandAccepted{}, err
	}
	var result DramaEditResult
	if json.Unmarshal([]byte(row.ResultJSON), &result) != nil || !result.Saved || result.ObjectID == "" {
		return DramaEditCommandAccepted{}, NewAppError(500, "编辑回执无法读取")
	}
	return DramaEditCommandAccepted{DramaEditResult: result, Command: dramaCommandView(row, replayed)}, nil
}
func dramaEditOutcome(projectID string, result DramaEditResult) (repository.DramaCommandOutcome, error) {
	result.Saved = true
	raw, err := json.Marshal(result)
	return repository.DramaCommandOutcome{ProjectID: projectID, State: model.DramaCommandApplied, ResultJSON: string(raw)}, err
}
func dramaRequireEditVersion(expected *int64) error {
	if expected == nil || *expected < 0 {
		err := NewAppError(http.StatusPreconditionRequired, "保存需要用户读取时的版本")
		err.Reason = "drama_precondition_required"
		return err
	}
	return nil
}
func (s *Service) beginDramaEditCommand(ctx context.Context, session platformclient.SessionContext, owner, projectID, target, commandID, operation string, input any) (model.DramaCommand, *model.DramaCommand, bool, error) {
	scope, err := s.studioDramaCommandScope(ctx, session, owner)
	if err != nil {
		return model.DramaCommand{}, nil, false, err
	}
	if _, _, err = s.dramaForUser(owner, projectID); err != nil {
		return model.DramaCommand{}, nil, false, err
	}
	intent, err := newDramaCommandIntent(scope, commandID, operation, target, input)
	if err != nil {
		return intent, nil, false, err
	}
	intent.ProjectID = projectID
	row, replayed, err := s.lookupDramaCommandIntent(ctx, intent)
	return intent, row, replayed, dramaCommandError(err)
}
func (s *Service) finishDramaEditCommand(intent model.DramaCommand, row *model.DramaCommand, replayed bool, err error) (DramaEditCommandAccepted, error) {
	if err != nil {
		// A concurrent identical request may have committed while this caller was preparing.
		if saved, lookup := s.repo.DramaCommand(intent.UserID, intent.Product, intent.CommandID); lookup == nil && saved.IntentHash == intent.IntentHash && saved.WorkspaceID == intent.WorkspaceID && saved.State == model.DramaCommandApplied {
			return dramaEditCommandView(saved, true)
		}
		err = dramaCommandError(dramaEditRevisionError(intent.ProjectID, err))
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if saved, replay, e := s.settleDramaCommandRejection(ctx, intent, err); e == nil {
			return dramaEditCommandView(saved, replay)
		} else {
			return DramaEditCommandAccepted{}, e
		}
	}
	return dramaEditCommandView(row, replayed)
}
func markDramaEditedLocally(repo *repository.Repository, projectID string, changed bool) error {
	if !changed {
		return nil
	}
	status, err := repo.DramaProductionStatusForUpdate(projectID)
	if err != nil {
		return err
	}
	if status == model.DramaStatusCompleted {
		return repo.UpdateDramaProduction(projectID, map[string]any{"status": model.DramaStatusWaiting, "stage": model.DramaStageProduce, "pause_reason": dramaLocalEditPauseReason})
	}
	return nil
}

func (s *Service) UpdateStudioDramaSegmentCommand(ctx context.Context, session platformclient.SessionContext, owner, projectID, episodeID string, index int, req DramaSegmentEditCommandRequest) (out DramaEditCommandAccepted, failure error) {
	intent, row, replayed, err := s.beginDramaEditCommand(ctx, session, owner, projectID, projectID+"/"+episodeID+"/"+strconv.Itoa(index), req.CommandID, "segment.edit", req)
	if err != nil {
		return DramaEditCommandAccepted{}, err
	}
	if replayed {
		return dramaEditCommandView(row, true)
	}
	enteredApply := false
	defer func() {
		if failure != nil && !enteredApply {
			if saved, replay, e := s.settleDramaCommandRejection(ctx, intent, failure); e == nil {
				out, failure = dramaEditCommandView(saved, replay)
			} else {
				failure = e
			}
		}
	}()
	preview, err := s.bindDramaSavePreview(intent, req.PreviewID, saveActionRequest("segment.edit", DramaActionTarget{EpisodeID: episodeID, Segments: []int{index}}, DramaSavePreviewInput{Segment: &req.UpdateDramaSegmentRequest}))
	if err != nil {
		return out, err
	}
	if err = dramaRequireEditVersion(req.ExpectedRevision); err != nil {
		return DramaEditCommandAccepted{}, err
	}
	if req.ExpectedSegmentID == "" {
		return DramaEditCommandAccepted{}, BadAuthRequest("保存需要原片段标识")
	}
	commit := func(segment model.DramaSegment, fields map[string]any, guard func(*repository.Repository) error) error {
		enteredApply = true
		row, replayed, err = s.repo.WithContext(ctx).ApplyDramaCommand(intent, func(repo *repository.Repository) (repository.DramaCommandOutcome, error) {
			return s.applyDramaSavePreview(repo, projectID, preview, func(repo *repository.Repository) (repository.DramaCommandOutcome, error) {
				if err := repo.SaveDramaSegmentEdits(segment, fields, guard); err != nil {
					return repository.DramaCommandOutcome{}, err
				}
				updated, err := repo.DramaSegment(projectID, segment.ID)
				if err != nil {
					return repository.DramaCommandOutcome{}, err
				}
				if err := markDramaEditedLocally(repo, projectID, updated.Revision != segment.Revision); err != nil {
					return repository.DramaCommandOutcome{}, err
				}
				episode, err := repo.DramaEpisode(projectID, episodeID)
				if err != nil {
					return repository.DramaCommandOutcome{}, err
				}
				return dramaEditOutcome(projectID, DramaEditResult{ObjectType: "segment", ObjectID: updated.ID, Revision: updated.Revision, EpisodeID: episode.ID, EpisodeRevision: episode.Revision, SegmentID: updated.ID, SegmentRevision: updated.Revision})
			})
		})
		return err
	}
	if req.CandidateJobID != "" {
		err = s.adoptDramaPromptCandidate(owner, projectID, episodeID, index, req.UpdateDramaSegmentRequest, commit)
	} else {
		err = s.updateDramaSegmentWithCommit(owner, projectID, episodeID, index, req.UpdateDramaSegmentRequest, nil, commit)
	}
	return s.finishDramaEditCommand(intent, row, replayed, err)
}

func (s *Service) UpdateStudioDramaShotCommand(ctx context.Context, session platformclient.SessionContext, owner, projectID, shotID string, req DramaShotEditCommandRequest) (out DramaEditCommandAccepted, failure error) {
	intent, row, replayed, err := s.beginDramaEditCommand(ctx, session, owner, projectID, projectID+"/"+shotID, req.CommandID, "shot.edit", req)
	if err != nil {
		return DramaEditCommandAccepted{}, err
	}
	if replayed {
		return dramaEditCommandView(row, true)
	}
	enteredApply := false
	defer func() {
		if failure != nil && !enteredApply {
			if saved, replay, e := s.settleDramaCommandRejection(ctx, intent, failure); e == nil {
				out, failure = dramaEditCommandView(saved, replay)
			} else {
				failure = e
			}
		}
	}()
	preview, err := s.bindDramaSavePreview(intent, req.PreviewID, saveActionRequest("shot.edit", DramaActionTarget{ShotID: shotID}, DramaSavePreviewInput{Shot: &req.UpdateDramaShotRequest}))
	if err != nil {
		return out, err
	}
	if err = dramaRequireEditVersion(req.ExpectedEpisodeRevision); err != nil {
		return DramaEditCommandAccepted{}, err
	}
	if err = dramaRequireEditVersion(req.ExpectedSegmentRevision); err != nil {
		return DramaEditCommandAccepted{}, err
	}
	if req.ExpectedSegmentID == "" {
		return DramaEditCommandAccepted{}, BadAuthRequest("保存镜头需要原片段标识")
	}
	_, err = s.updateDramaShotWithCommit(owner, projectID, shotID, req.UpdateDramaShotRequest, func(plan *dramaShotUpdatePlan, segment model.DramaSegment, fields map[string]any, checks []repository.DramaRevisionCheck) error {
		enteredApply = true
		row, replayed, err = s.repo.WithContext(ctx).ApplyDramaCommand(intent, func(repo *repository.Repository) (repository.DramaCommandOutcome, error) {
			return s.applyDramaSavePreview(repo, projectID, preview, func(repo *repository.Repository) (repository.DramaCommandOutcome, error) {
				if err := repo.WithDramaEditRevisions(projectID, checks, func(tx *repository.Repository) error { return commitDramaShotPlan(tx, plan, segment, fields) }); err != nil {
					return repository.DramaCommandOutcome{}, err
				}
				if err := markDramaEditedLocally(repo, projectID, len(plan.Fields) > 0); err != nil {
					return repository.DramaCommandOutcome{}, err
				}
				updated, err := repo.DramaSegment(projectID, segment.ID)
				if err != nil {
					return repository.DramaCommandOutcome{}, err
				}
				episode, err := repo.DramaEpisode(projectID, segment.EpisodeID)
				if err != nil {
					return repository.DramaCommandOutcome{}, err
				}
				return dramaEditOutcome(projectID, DramaEditResult{ObjectType: "shot", ObjectID: shotID, Revision: updated.Revision, EpisodeID: episode.ID, EpisodeRevision: episode.Revision, SegmentID: updated.ID, SegmentRevision: updated.Revision})
			})
		})
		return err
	})
	return s.finishDramaEditCommand(intent, row, replayed, err)
}

func (s *Service) UpdateStudioDramaChapterCommand(ctx context.Context, session platformclient.SessionContext, owner, projectID, chapterID string, req DramaChapterEditCommandRequest) (out DramaEditCommandAccepted, failure error) {
	intent, row, replayed, err := s.beginDramaEditCommand(ctx, session, owner, projectID, projectID+"/"+chapterID, req.CommandID, "chapter.edit", req)
	if err != nil {
		return DramaEditCommandAccepted{}, err
	}
	if replayed {
		return dramaEditCommandView(row, true)
	}
	enteredApply := false
	defer func() {
		if failure != nil && !enteredApply {
			if saved, replay, e := s.settleDramaCommandRejection(ctx, intent, failure); e == nil {
				out, failure = dramaEditCommandView(saved, replay)
			} else {
				failure = e
			}
		}
	}()
	preview, err := s.bindDramaSavePreview(intent, req.PreviewID, saveActionRequest("chapter.edit", DramaActionTarget{ChapterID: chapterID}, DramaSavePreviewInput{Chapter: &req.UpdateDramaChapterRequest}))
	if err != nil {
		return out, err
	}
	if err = dramaRequireEditVersion(req.ExpectedRevision); err != nil {
		return DramaEditCommandAccepted{}, err
	}
	chapter, err := s.repo.ProjectUnit(projectID, chapterID)
	if err != nil {
		return out, err
	}
	if chapter.Kind != model.ProjectUnitKindChapter {
		return out, BadAuthRequest("只能修改原文章节")
	}
	if err = checkDramaReadRevision(projectID, "chapter", chapterID, req.ExpectedRevision, chapter.Revision); err != nil {
		return out, err
	}
	if _, err = prepareDramaChapterFields(*chapter, req.UpdateDramaChapterRequest); err != nil {
		return out, err
	}
	enteredApply = true
	row, replayed, err = s.repo.WithContext(ctx).ApplyDramaCommand(intent, func(repo *repository.Repository) (repository.DramaCommandOutcome, error) {
		return s.applyDramaSavePreview(repo, projectID, preview, func(repo *repository.Repository) (repository.DramaCommandOutcome, error) {
			var result DramaEditResult
			err := repo.WithDramaEditRevisions(projectID, []repository.DramaRevisionCheck{{Kind: "chapter", ID: chapterID, Expected: req.ExpectedRevision}}, func(tx *repository.Repository) error {
				chapter, err := tx.ProjectUnit(projectID, chapterID)
				if err != nil {
					return err
				}
				if chapter.Kind != model.ProjectUnitKindChapter {
					return BadAuthRequest("只能修改原文章节")
				}
				fields, err := prepareDramaChapterFields(*chapter, req.UpdateDramaChapterRequest)
				if err != nil {
					return err
				}
				if err = tx.UpdateDramaChapterSource(projectID, chapterID, fields, req.ExpectedRevision); err != nil {
					return err
				}
				updated, err := tx.ProjectUnit(projectID, chapterID)
				if err != nil {
					return err
				}
				result = DramaEditResult{ObjectType: "chapter", ObjectID: chapterID, Revision: updated.Revision}
				return nil
			})
			if err != nil {
				return repository.DramaCommandOutcome{}, err
			}
			return dramaEditOutcome(projectID, result)
		})
	})
	return s.finishDramaEditCommand(intent, row, replayed, err)
}

func (s *Service) UpdateStudioDramaEpisodeCommand(ctx context.Context, session platformclient.SessionContext, owner, projectID, episodeID string, req DramaEpisodeEditCommandRequest) (out DramaEditCommandAccepted, failure error) {
	intent, row, replayed, err := s.beginDramaEditCommand(ctx, session, owner, projectID, projectID+"/"+episodeID, req.CommandID, "episode.edit", req)
	if err != nil {
		return DramaEditCommandAccepted{}, err
	}
	if replayed {
		return dramaEditCommandView(row, true)
	}
	enteredApply := false
	defer func() {
		if failure != nil && !enteredApply {
			if saved, replay, e := s.settleDramaCommandRejection(ctx, intent, failure); e == nil {
				out, failure = dramaEditCommandView(saved, replay)
			} else {
				failure = e
			}
		}
	}()
	if err = dramaRequireEditVersion(req.ExpectedRevision); err != nil {
		return DramaEditCommandAccepted{}, err
	}
	episode, err := s.repo.DramaEpisode(projectID, episodeID)
	if err != nil {
		return out, err
	}
	if err = checkDramaReadRevision(projectID, "episode", episodeID, req.ExpectedRevision, episode.Revision); err != nil {
		return out, err
	}
	if _, err = prepareDramaEpisodeFields(*episode, req.UpdateDramaEpisodeRequest); err != nil {
		return out, err
	}
	checks := []repository.DramaRevisionCheck{{Kind: "episode", ID: episodeID, Expected: req.ExpectedRevision}}
	if req.ShotOrder != nil {
		if req.ShotOrder.SegmentID == "" || len(req.ShotOrder.IDs) == 0 || len(req.ShotOrder.IDs) > 500 {
			return out, BadAuthRequest("缺少片段与镜头顺序")
		}
		if err = dramaRequireEditVersion(req.ShotOrder.ExpectedSegmentRevision); err != nil {
			return out, err
		}
		checks = append(checks, repository.DramaRevisionCheck{Kind: "segment", ID: req.ShotOrder.SegmentID, Expected: req.ShotOrder.ExpectedSegmentRevision})
	}
	enteredApply = true
	row, replayed, err = s.repo.WithContext(ctx).ApplyDramaCommand(intent, func(repo *repository.Repository) (repository.DramaCommandOutcome, error) {
		var result DramaEditResult
		err := repo.WithDramaEditRevisions(projectID, checks, func(tx *repository.Repository) error {
			episode, err := tx.DramaEpisode(projectID, episodeID)
			if err != nil {
				return err
			}
			fields, err := prepareDramaEpisodeFields(*episode, req.UpdateDramaEpisodeRequest)
			if err != nil {
				return err
			}
			if len(fields) > 0 {
				if err = tx.UpdateDramaEpisodeMeta(episodeID, fields); err != nil {
					return err
				}
			}
			var ordered *model.DramaSegment
			if req.ShotOrder != nil {
				ordered, err = tx.ReorderDramaSegmentShots(projectID, episodeID, req.ShotOrder.SegmentID, req.ShotOrder.IDs)
				if err != nil {
					return err
				}
			}
			updated, err := tx.DramaEpisode(projectID, episodeID)
			if err != nil {
				return err
			}
			result = DramaEditResult{ObjectType: "episode", ObjectID: episodeID, Revision: updated.Revision, EpisodeID: episodeID, EpisodeRevision: updated.Revision}
			if ordered != nil {
				result.SegmentID, result.SegmentRevision = ordered.ID, ordered.Revision
			}
			return nil
		})
		if err != nil {
			return repository.DramaCommandOutcome{}, err
		}
		return dramaEditOutcome(projectID, result)
	})
	return s.finishDramaEditCommand(intent, row, replayed, err)
}
