package app

import (
	"context"
	"encoding/json"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type DramaAddEpisodeCommandRequest struct {
	AddDramaEpisodeRequest
	CommandID string `json:"commandId"`
}
type DramaDeleteEpisodeCommandRequest struct {
	DramaDeleteEditRequest
	CommandID string `json:"commandId"`
	Confirm   string `json:"confirm"`
}
type DramaProduceChaptersCommandRequest struct {
	ProduceDramaChaptersRequest
	CommandID string `json:"commandId"`
}

type DramaStructureResult struct {
	Saved              bool     `json:"saved"`
	ObjectType         string   `json:"objectType"`
	ObjectID           string   `json:"objectId"`
	Deleted            bool     `json:"deleted,omitempty"`
	ProductionRevision int64    `json:"productionRevision"`
	EpisodeIDs         []string `json:"episodeIds,omitempty"`
	ChapterIDs         []string `json:"chapterIds,omitempty"`
	EpisodeID          string   `json:"episodeId,omitempty"`
	EpisodeRevision    int64    `json:"episodeRevision,omitempty"`
	SegmentID          string   `json:"segmentId,omitempty"`
	SegmentRevision    int64    `json:"segmentRevision,omitempty"`
	ParentID           string   `json:"parentId,omitempty"`
	ParentRevision     int64    `json:"parentRevision,omitempty"`
}
type DramaStructureCommandAccepted struct {
	DramaStructureResult
	Command DramaCommandReceipt `json:"command"`
}

type dramaStructureCommit func(DramaStructureResult, []repository.DramaRevisionCheck, func(*repository.Repository) error) error

func (s *Service) commitDramaStructure(projectID string, result DramaStructureResult, checks []repository.DramaRevisionCheck, write func(*repository.Repository) error, commit dramaStructureCommit) error {
	if commit != nil {
		return commit(result, checks, write)
	}
	return write(s.repo)
}

func dramaStructureCommandView(row *model.DramaCommand, replayed bool) (DramaStructureCommandAccepted, error) {
	if err := readDramaCommandRejection(row); err != nil {
		return DramaStructureCommandAccepted{}, err
	}
	var result DramaStructureResult
	if json.Unmarshal([]byte(row.ResultJSON), &result) != nil || !result.Saved || result.ObjectID == "" {
		return DramaStructureCommandAccepted{}, NewAppError(500, "结构编辑回执无法读取")
	}
	return DramaStructureCommandAccepted{DramaStructureResult: result, Command: dramaCommandView(row, replayed)}, nil
}

func (s *Service) checkDramaStructureReadVersions(projectID string, checks []repository.DramaRevisionCheck) error {
	for _, check := range checks {
		var version int64
		switch check.Kind {
		case "production":
			row, err := s.repo.DramaProduction(projectID)
			if err != nil {
				return dramaLookupError(err)
			}
			version = row.Revision
		case "chapter":
			row, err := s.repo.ProjectUnit(projectID, check.ID)
			if err != nil {
				return dramaLookupError(err)
			}
			version = row.Revision
		case "episode":
			row, err := s.repo.DramaEpisode(projectID, check.ID)
			if err != nil {
				return dramaLookupError(err)
			}
			version = row.Revision
		case "segment":
			row, err := s.repo.DramaSegment(projectID, check.ID)
			if err != nil {
				return dramaLookupError(err)
			}
			version = row.Revision
		case "cast":
			row, err := s.repo.DramaCast(projectID, check.ID)
			if err != nil {
				return dramaLookupError(err)
			}
			version = row.Revision
		default:
			return BadAuthRequest("结构编辑版本类型无效")
		}
		if err := checkDramaReadRevision(projectID, check.Kind, check.ID, check.Expected, version); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) runDramaStructureCommand(ctx context.Context, session platformclient.SessionContext, owner, projectID, target, commandID, operation string, input any, validate func() error, prepare func(dramaStructureCommit) error) (out DramaStructureCommandAccepted, failure error) {
	intent, row, replayed, err := s.beginDramaEditCommand(ctx, session, owner, projectID, projectID+"/"+target, commandID, operation, input)
	if err != nil {
		return out, err
	}
	if replayed {
		return dramaStructureCommandView(row, true)
	}
	enteredApply := false
	defer func() {
		if failure != nil && !enteredApply {
			if saved, replay, e := s.settleDramaCommandRejection(ctx, intent, failure); e == nil {
				out, failure = dramaStructureCommandView(saved, replay)
			} else {
				failure = e
			}
		}
	}()
	if err := validate(); err != nil {
		return out, err
	}
	err = prepare(func(result DramaStructureResult, checks []repository.DramaRevisionCheck, write func(*repository.Repository) error) error {
		if err := s.checkDramaStructureReadVersions(projectID, checks); err != nil {
			return err
		}
		enteredApply = true
		row, replayed, err = s.repo.WithContext(ctx).ApplyDramaCommand(intent, func(repo *repository.Repository) (repository.DramaCommandOutcome, error) {
			if err := write(repo); err != nil {
				return repository.DramaCommandOutcome{}, err
			}
			if err := markDramaEditedLocally(repo, projectID, true); err != nil {
				return repository.DramaCommandOutcome{}, err
			}
			production, err := repo.DramaProduction(projectID)
			if err != nil {
				return repository.DramaCommandOutcome{}, err
			}
			result.Saved, result.ProductionRevision = true, production.Revision
			if result.EpisodeID != "" {
				episode, err := repo.DramaEpisode(projectID, result.EpisodeID)
				if err != nil {
					return repository.DramaCommandOutcome{}, err
				}
				result.EpisodeRevision = episode.Revision
			}
			if result.SegmentID != "" {
				segment, err := repo.DramaSegment(projectID, result.SegmentID)
				if err != nil {
					return repository.DramaCommandOutcome{}, err
				}
				result.SegmentRevision = segment.Revision
			}
			if result.ParentID != "" {
				parent, err := repo.DramaCast(projectID, result.ParentID)
				if err != nil {
					return repository.DramaCommandOutcome{}, err
				}
				result.ParentRevision = parent.Revision
			}
			raw, err := json.Marshal(result)
			return repository.DramaCommandOutcome{ProjectID: projectID, State: model.DramaCommandApplied, ResultJSON: string(raw)}, err
		})
		return err
	})
	if err != nil {
		if saved, lookup := s.repo.DramaCommand(intent.UserID, intent.Product, intent.CommandID); lookup == nil && saved.IntentHash == intent.IntentHash && saved.WorkspaceID == intent.WorkspaceID && saved.State == model.DramaCommandApplied {
			return dramaStructureCommandView(saved, true)
		}
		err = dramaCommandError(dramaEditRevisionError(projectID, err))
		if enteredApply {
			// Apply rolled back a deterministic business rejection. Completing the
			// original command still yields any concurrent winner before rejecting.
			if saved, replay, e := s.settleDramaCommandRejection(ctx, intent, err); e == nil {
				return dramaStructureCommandView(saved, replay)
			} else {
				return out, e
			}
		}
		return out, err
	}
	return dramaStructureCommandView(row, replayed)
}

func (s *Service) AddStudioDramaEpisodeCommand(ctx context.Context, session platformclient.SessionContext, owner, projectID string, req DramaAddEpisodeCommandRequest) (DramaStructureCommandAccepted, error) {
	return s.runDramaStructureCommand(ctx, session, owner, projectID, projectID, req.CommandID, "episode.create", req, func() error {
		if err := dramaRequireEditVersion(req.ExpectedProductionRevision); err != nil {
			return err
		}
		if req.AnchorEpisodeID != "" {
			return dramaRequireEditVersion(req.AnchorEpisodeRevision)
		}
		return nil
	}, func(commit dramaStructureCommit) error {
		_, err := s.addDramaEpisodeWithCommit(owner, projectID, req.AddDramaEpisodeRequest, commit)
		return err
	})
}

func (s *Service) DeleteStudioDramaEpisodeCommand(ctx context.Context, session platformclient.SessionContext, owner, projectID, episodeID string, req DramaDeleteEpisodeCommandRequest) (DramaStructureCommandAccepted, error) {
	return s.runDramaStructureCommand(ctx, session, owner, projectID, episodeID, req.CommandID, "episode.delete", req, func() error {
		if err := dramaRequireEditVersion(req.ExpectedProductionRevision); err != nil {
			return err
		}
		return dramaRequireEditVersion(req.ExpectedRevision)
	}, func(commit dramaStructureCommit) error {
		return s.deleteDramaEpisodeWithCommit(owner, projectID, episodeID, req.Confirm, req.DramaDeleteEditRequest, commit)
	})
}

func (s *Service) ProduceStudioDramaChaptersCommand(ctx context.Context, session platformclient.SessionContext, owner, projectID string, req DramaProduceChaptersCommandRequest) (DramaStructureCommandAccepted, error) {
	return s.runDramaStructureCommand(ctx, session, owner, projectID, projectID, req.CommandID, "chapters.produce", req, func() error {
		if err := dramaRequireEditVersion(req.ExpectedProductionRevision); err != nil {
			return err
		}
		if len(req.ExpectedChapters) == 0 {
			return BadAuthRequest("请提供所有已选章节的版本")
		}
		return nil
	}, func(commit dramaStructureCommit) error {
		_, err := s.produceDramaChaptersWithCommit(owner, projectID, req.ProduceDramaChaptersRequest, commit)
		return err
	})
}
