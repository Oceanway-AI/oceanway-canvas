package app

import (
	"context"
	"errors"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type DeleteDramaCommandRequest struct {
	CommandID                  string `json:"commandId"`
	ExpectedProductionRevision *int64 `json:"expectedProductionRevision"`
}

func (s *Service) DeleteStudioDramaCommand(ctx context.Context, session platformclient.SessionContext, owner, projectID string, req DeleteDramaCommandRequest) (out DramaCommandReceipt, failure error) {
	scope, err := s.studioDramaCommandScope(ctx, session, owner)
	if err != nil {
		return out, err
	}
	intent, err := newDramaCommandIntent(scope, req.CommandID, "project.delete", projectID, req)
	if err != nil {
		return out, err
	}
	intent.ProjectID = projectID
	if row, replayed, err := s.lookupDramaCommandIntent(ctx, intent); err != nil {
		return out, err
	} else if replayed {
		return dramaCommandView(row, true), readDramaCommandRejection(row)
	}
	if _, _, err := s.dramaForUser(owner, projectID); err != nil {
		return out, err
	}
	enteredApply := false
	defer func() {
		if failure != nil && !enteredApply {
			if row, replayed, err := s.settleDramaCommandRejection(ctx, intent, failure); err == nil {
				out, failure = dramaCommandView(row, replayed), readDramaCommandRejection(row)
			} else {
				failure = err
			}
		}
	}()
	if err := dramaRequireEditVersion(req.ExpectedProductionRevision); err != nil {
		return out, err
	}
	release, err := s.lockDramaSchedule(projectID)
	if err != nil {
		return out, err
	}
	defer release()
	canvases, err := s.prepareProjectDeletion(owner, projectID)
	if err != nil {
		return out, err
	}
	enteredApply = true
	var callbackFailure error
	row, replayed, err := s.repo.WithContext(ctx).ApplyDramaCommand(intent, func(repo *repository.Repository) (outcome repository.DramaCommandOutcome, callbackErr error) {
		defer func() { callbackFailure = callbackErr }()
		if _, err := repo.LockDramaCommandBudgetRoot(owner, projectID); err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return outcome, err
		}
		err := repo.WithDramaEditRevisions(projectID, []repository.DramaRevisionCheck{{Kind: "production", ID: projectID, Expected: req.ExpectedProductionRevision}}, func(tx *repository.Repository) error {
			children, err := tx.ActiveStudioDramaCanvasChildren(projectID)
			if err != nil {
				return err
			}
			jobs, err := tx.DramaJobsByStatus(projectID, model.DramaJobRunning)
			if err != nil {
				return err
			}
			if children > 0 || len(jobs) > 0 {
				return BadAuthRequest("作品仍有在途任务或待回填结果，请完成后再删除")
			}
			if err := tx.DeleteProject(owner, projectID, canvases); err != nil {
				if errors.Is(err, repository.ErrProjectHasActiveTasks) {
					return BadAuthRequest("项目仍有进行中的生成任务，请等待任务完成或取消后再删除")
				}
				return err
			}
			return tx.DeleteDramaProductionData(projectID)
		})
		if err != nil {
			return outcome, dramaEditRevisionError(projectID, err)
		}
		return repository.DramaCommandOutcome{ProjectID: projectID, State: model.DramaCommandApplied, ResultJSON: `{"deleted":true}`}, nil
	})
	if err != nil && callbackFailure != nil {
		row, replayed, err = s.settleDramaCommandRejection(ctx, intent, callbackFailure)
	}
	if err != nil {
		return out, dramaCommandError(err)
	}
	return dramaCommandView(row, replayed), readDramaCommandRejection(row)
}
