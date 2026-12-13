package app

import (
	"context"
	"encoding/json"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type CreateDramaCastCommandRequest struct {
	CreateDramaCastRequest
	CommandID string `json:"commandId"`
}

type DramaCommandCast struct {
	model.DramaCast
	Command DramaCommandReceipt `json:"command"`
}

func (s *Service) CreateStudioDramaCastCommand(ctx context.Context, session platformclient.SessionContext, owner, projectID string, req CreateDramaCastCommandRequest) (DramaCommandCast, error) {
	scope, err := s.studioDramaCommandScope(ctx, session, owner)
	if err != nil {
		return DramaCommandCast{}, err
	}
	if _, _, err = s.dramaForUser(owner, projectID); err != nil {
		return DramaCommandCast{}, err
	}
	intent, err := newDramaCommandIntent(scope, req.CommandID, "cast.create", projectID, req)
	if err != nil {
		return DramaCommandCast{}, err
	}
	row, replayed, err := s.repo.WithContext(ctx).ApplyDramaCommand(intent, func(repo *repository.Repository) (repository.DramaCommandOutcome, error) {
		id := studioTaskID(owner, scope.Product+":cast:"+req.CommandID)
		cast, e := prepareDramaCast(projectID, id, req.CreateDramaCastRequest)
		if e != nil {
			return repository.DramaCommandOutcome{}, e
		}
		if e = repo.CreateDramaCommandCast(owner, &cast); e != nil {
			return repository.DramaCommandOutcome{}, dramaLookupError(e)
		}
		result, e := json.Marshal(struct {
			CastID   string `json:"castId"`
			Revision int64  `json:"revision"`
		}{cast.ID, cast.Revision})
		return repository.DramaCommandOutcome{ProjectID: projectID, State: model.DramaCommandApplied, ResultJSON: string(result)}, e
	})
	if err != nil {
		return DramaCommandCast{}, dramaCommandError(err)
	}
	var result struct {
		CastID string `json:"castId"`
	}
	if err = json.Unmarshal([]byte(row.ResultJSON), &result); err != nil || result.CastID == "" {
		return DramaCommandCast{}, NewAppError(500, "原资产操作回执无法读取")
	}
	cast, err := s.repo.DramaCast(projectID, result.CastID)
	if err != nil {
		return DramaCommandCast{}, dramaLookupError(err)
	}
	return DramaCommandCast{DramaCast: *cast, Command: dramaCommandView(row, replayed)}, nil
}
