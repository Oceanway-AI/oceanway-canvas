package app

import (
	"context"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type DramaInsertShotCommandRequest struct {
	InsertDramaShotRequest
	CommandID string `json:"commandId"`
}
type DramaDeleteShotCommandRequest struct {
	DramaDeleteEditRequest
	CommandID string `json:"commandId"`
}
type DramaDeleteLookCommandRequest struct {
	DramaDeleteEditRequest
	CommandID       string `json:"commandId"`
	ParentRevision  *int64 `json:"parentRevision"`
	RestyleSegments bool   `json:"restyleSegments"`
}

func dramaShotStructureResult(shot model.DramaShot, checks []repository.DramaRevisionCheck, deleted bool) DramaStructureResult {
	result := DramaStructureResult{ObjectType: "shot", ObjectID: shot.ID, Deleted: deleted, EpisodeID: shot.EpisodeID}
	for _, check := range checks {
		if check.Kind == "segment" {
			result.SegmentID = check.ID
		}
	}
	return result
}

func validateDramaShotCommandVersions(episode, segment *int64, segmentID string) error {
	if err := dramaRequireEditVersion(episode); err != nil {
		return err
	}
	if err := dramaRequireEditVersion(segment); err != nil {
		return err
	}
	if segmentID == "" {
		return BadAuthRequest("保存镜头需要原片段标识")
	}
	return nil
}

func (s *Service) InsertStudioDramaShotCommand(ctx context.Context, session platformclient.SessionContext, owner, projectID, shotID string, req DramaInsertShotCommandRequest) (DramaStructureCommandAccepted, error) {
	return s.runDramaStructureCommand(ctx, session, owner, projectID, shotID, req.CommandID, "shot.insert", req, func() error {
		return validateDramaShotCommandVersions(req.ExpectedEpisodeRevision, req.ExpectedSegmentRevision, req.ExpectedSegmentID)
	}, func(commit dramaStructureCommit) error {
		_, err := s.insertDramaShotWithCommit(owner, projectID, shotID, req.InsertDramaShotRequest, commit)
		return err
	})
}

func (s *Service) DeleteStudioDramaShotCommand(ctx context.Context, session platformclient.SessionContext, owner, projectID, shotID string, req DramaDeleteShotCommandRequest) (DramaStructureCommandAccepted, error) {
	return s.runDramaStructureCommand(ctx, session, owner, projectID, shotID, req.CommandID, "shot.delete", req, func() error {
		return validateDramaShotCommandVersions(req.ExpectedEpisodeRevision, req.ExpectedSegmentRevision, req.ExpectedSegmentID)
	}, func(commit dramaStructureCommit) error {
		return s.deleteDramaShotWithCommit(owner, projectID, shotID, req.DramaDeleteEditRequest, commit)
	})
}

func (s *Service) DeleteStudioDramaCastLookCommand(ctx context.Context, session platformclient.SessionContext, owner, projectID, lookID string, req DramaDeleteLookCommandRequest) (DramaStructureCommandAccepted, error) {
	return s.runDramaStructureCommand(ctx, session, owner, projectID, lookID, req.CommandID, "cast.look.delete", req, func() error {
		if err := dramaRequireEditVersion(req.ExpectedRevision); err != nil {
			return err
		}
		return dramaRequireEditVersion(req.ParentRevision)
	}, func(commit dramaStructureCommit) error {
		_, err := s.deleteDramaCastLookWithCommit(owner, projectID, lookID, req.RestyleSegments, req.DramaDeleteEditRequest, req.ParentRevision, commit)
		return err
	})
}
