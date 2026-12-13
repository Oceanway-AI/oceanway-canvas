package app

import (
	"context"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/repository"
)

type DramaFinalCommandRequest struct {
	SaveDramaFinalRequest
	CommandID string `json:"commandId"`
}

func (s *Service) SaveStudioDramaFinalCommand(ctx context.Context, session platformclient.SessionContext, owner, projectID, episodeID string, req DramaFinalCommandRequest) (DramaEditCommandAccepted, error) {
	intent, row, replayed, err := s.beginDramaEditCommand(ctx, session, owner, projectID, projectID+"/"+episodeID, req.CommandID, "episode.final", req)
	if err != nil {
		return DramaEditCommandAccepted{}, err
	}
	if replayed {
		return dramaEditCommandView(row, true)
	}
	if _, _, err := prepareDramaFinal(s.repo, owner, projectID, episodeID, req.SaveDramaFinalRequest); err != nil {
		return s.finishDramaEditCommand(intent, row, false, err)
	}
	row, replayed, err = s.repo.WithContext(ctx).ApplyDramaCommand(intent, func(repo *repository.Repository) (repository.DramaCommandOutcome, error) {
		if _, err := repo.DramaProductionStatusForUpdate(projectID); err != nil {
			return repository.DramaCommandOutcome{}, err
		}
		saved, err := saveDramaFinalTransaction(repo, owner, projectID, episodeID, req.SaveDramaFinalRequest)
		if err != nil {
			return repository.DramaCommandOutcome{}, err
		}
		return dramaEditOutcome(projectID, DramaEditResult{ObjectType: "episode", ObjectID: saved.ID, Revision: saved.Revision, EpisodeID: saved.ID, EpisodeRevision: saved.Revision})
	})
	if err == nil {
		s.wakeDramaScheduler()
	}
	return s.finishDramaEditCommand(intent, row, replayed, err)
}
