package app

import (
	"context"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type DramaCastLookCommandRequest struct {
	DramaCastLookRequest
	CommandID string `json:"commandId"`
}
type DramaCastVoiceCommandRequest struct {
	SetDramaCastVoiceRequest
	CommandID string `json:"commandId"`
}
type DramaCastImageCommandRequest struct {
	SetDramaCastImageRequest
	CommandID string `json:"commandId"`
}

// The original preparation owns validation and the mutation. Commands only add
// atomic receipts around that repository write; no service is copied or rebound.
type dramaCastEditCommit func(model.DramaCast, []repository.DramaRevisionCheck, bool, func(*repository.Repository) error) error

func (s *Service) commitDramaCastEdit(projectID string, cast model.DramaCast, checks []repository.DramaRevisionCheck, changed bool, write func(*repository.Repository) error, commit dramaCastEditCommit) error {
	if commit != nil {
		return commit(cast, checks, changed, write)
	}
	return s.repo.WithDramaEditRevisions(projectID, checks, write)
}

func (s *Service) runDramaCastSaveCommand(ctx context.Context, session platformclient.SessionContext, owner, projectID, target, commandID, operation string, input any, version *int64, prepare func(dramaCastEditCommit) error) (out DramaEditCommandAccepted, failure error) {
	intent, row, replayed, err := s.beginDramaEditCommand(ctx, session, owner, projectID, projectID+"/"+target, commandID, operation, input)
	if err != nil {
		return out, err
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
	if err := dramaRequireEditVersion(version); err != nil {
		return out, err
	}
	err = prepare(func(before model.DramaCast, checks []repository.DramaRevisionCheck, changed bool, write func(*repository.Repository) error) error {
		enteredApply = true
		row, replayed, err = s.repo.WithContext(ctx).ApplyDramaCommand(intent, func(repo *repository.Repository) (repository.DramaCommandOutcome, error) {
			var result DramaEditResult
			err := repo.WithDramaEditRevisions(projectID, checks, func(tx *repository.Repository) error {
				if err := write(tx); err != nil {
					return err
				}
				current, err := tx.DramaCast(projectID, before.ID)
				if err != nil {
					return err
				}
				if err := markDramaEditedLocally(tx, projectID, changed || current.Revision != before.Revision); err != nil {
					return err
				}
				result = DramaEditResult{ObjectType: "cast", ObjectID: current.ID, Revision: current.Revision}
				if current.ParentID != "" {
					parent, err := tx.DramaCast(projectID, current.ParentID)
					if err != nil {
						return err
					}
					result.ParentID, result.ParentRevision = parent.ID, parent.Revision
				}
				return nil
			})
			if err != nil {
				return repository.DramaCommandOutcome{}, err
			}
			return dramaEditOutcome(projectID, result)
		})
		return err
	})
	return s.finishDramaEditCommand(intent, row, replayed, err)
}

func (s *Service) AddStudioDramaCastLookCommand(ctx context.Context, session platformclient.SessionContext, owner, projectID, castID string, req DramaCastLookCommandRequest) (DramaEditCommandAccepted, error) {
	return s.runDramaCastSaveCommand(ctx, session, owner, projectID, castID, req.CommandID, "cast.look.create", req, req.ParentRevision, func(commit dramaCastEditCommit) error {
		_, err := s.addDramaCastLookWithCommit(owner, projectID, castID, req.DramaCastLookRequest, commit)
		return err
	})
}

func (s *Service) UpdateStudioDramaCastLookCommand(ctx context.Context, session platformclient.SessionContext, owner, projectID, lookID string, req DramaCastLookCommandRequest) (DramaEditCommandAccepted, error) {
	return s.runDramaCastSaveCommand(ctx, session, owner, projectID, lookID, req.CommandID, "cast.look.edit", req, req.ExpectedRevision, func(commit dramaCastEditCommit) error {
		_, err := s.updateDramaCastLookWithCommit(owner, projectID, lookID, req.DramaCastLookRequest, commit)
		return err
	})
}

func (s *Service) SetStudioDramaCastVoiceCommand(ctx context.Context, session platformclient.SessionContext, owner, projectID, castID string, req DramaCastVoiceCommandRequest, clear bool) (DramaEditCommandAccepted, error) {
	operation := "cast.voice.set"
	if clear {
		operation = "cast.voice.clear"
	}
	return s.runDramaCastSaveCommand(ctx, session, owner, projectID, castID, req.CommandID, operation, req, req.ExpectedRevision, func(commit dramaCastEditCommit) error {
		_, err := s.setDramaCastVoiceWithCommit(owner, projectID, castID, req.SetDramaCastVoiceRequest, clear, commit)
		return err
	})
}

func (s *Service) SetStudioDramaCastImageCommand(ctx context.Context, session platformclient.SessionContext, owner, projectID, castID string, req DramaCastImageCommandRequest) (DramaEditCommandAccepted, error) {
	return s.runDramaCastSaveCommand(ctx, session, owner, projectID, castID, req.CommandID, "cast.image.set", req, req.ExpectedRevision, func(commit dramaCastEditCommit) error {
		_, err := s.setDramaCastImageWithCommit(owner, projectID, castID, req.SetDramaCastImageRequest, commit)
		return err
	})
}
