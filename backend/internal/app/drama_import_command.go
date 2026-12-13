package app

import (
	"context"
	"encoding/json"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type ImportDramaCastCommandRequest struct {
	ImportDramaCastRequest
	CommandID                  string `json:"commandId"`
	ExpectedProductionRevision *int64 `json:"expectedProductionRevision"`
}

func (s *Service) ImportStudioDramaCastCommand(ctx context.Context, session platformclient.SessionContext, owner, projectID string, req ImportDramaCastCommandRequest) (out DramaCommandReceipt, failure error) {
	scope, err := s.studioDramaCommandScope(ctx, session, owner)
	if err != nil {
		return out, err
	}
	if _, _, err := s.dramaForUser(owner, projectID); err != nil {
		return out, err
	}
	intent, err := newDramaCommandIntent(scope, req.CommandID, "cast.import", projectID, req)
	if err != nil {
		return out, err
	}
	intent.ProjectID = projectID
	enteredApply := false
	defer func() {
		if failure == nil || enteredApply {
			return
		}
		row, replayed, err := s.settleDramaCommandRejection(ctx, intent, failure)
		if err != nil {
			failure = err
			return
		}
		if err := readDramaCommandRejection(row); err != nil {
			failure = err
			return
		}
		out, failure = dramaCommandView(row, replayed), nil
	}()
	if row, replayed, err := s.lookupDramaCommandIntent(ctx, intent); err != nil {
		enteredApply = true
		return out, err
	} else if replayed {
		enteredApply = true
		return dramaCommandView(row, true), readDramaCommandRejection(row)
	}
	_, err = s.importDramaCast(owner, projectID, req.ImportDramaCastRequest, func(fn func(*repository.Repository) error, result *ImportDramaCastResult) error {
		enteredApply = true
		var callbackFailure error
		row, replayed, err := s.repo.WithContext(ctx).ApplyDramaCommand(intent, func(repo *repository.Repository) (outcome repository.DramaCommandOutcome, callbackErr error) {
			defer func() { callbackFailure = callbackErr }()
			if req.ExpectedProductionRevision == nil {
				return outcome, NewAppError(428, "请提供目标作品读取版本")
			}
			if err := repo.WithDramaEditRevisions(projectID, []repository.DramaRevisionCheck{{Kind: "production", ID: projectID, Expected: req.ExpectedProductionRevision}}, fn); err != nil {
				return outcome, dramaEditRevisionError(projectID, dramaLookupError(err))
			}
			ids := make([]string, 0, len(result.Cast))
			for _, cast := range result.Cast {
				ids = append(ids, cast.ID)
			}
			raw, err := json.Marshal(map[string]any{"castIds": ids, "imported": result.Imported, "skipped": result.Skipped, "sourceProjectId": req.SourceProjectID})
			return repository.DramaCommandOutcome{ProjectID: projectID, State: model.DramaCommandApplied, ResultJSON: string(raw)}, err
		})
		if err != nil && callbackFailure != nil {
			row, replayed, err = s.settleDramaCommandRejection(ctx, intent, callbackFailure)
		}
		if err != nil {
			return dramaCommandError(err)
		}
		if err := readDramaCommandRejection(row); err != nil {
			return err
		}
		out = dramaCommandView(row, replayed)
		return nil
	})
	return out, err
}
