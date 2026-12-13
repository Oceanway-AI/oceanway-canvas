package app

import (
	"errors"
	"net/http"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// DramaDeleteEditRequest carries the read baseline for existing DELETE routes.
type DramaDeleteEditRequest struct {
	ExpectedRevision           *int64 `json:"expectedRevision,omitempty"`
	ExpectedProductionRevision *int64 `json:"expectedProductionRevision,omitempty"`
	ExpectedEpisodeRevision    *int64 `json:"expectedEpisodeRevision,omitempty"`
	ExpectedSegmentRevision    *int64 `json:"expectedSegmentRevision,omitempty"`
	ExpectedSegmentID          string `json:"expectedSegmentId,omitempty"`
}

func dramaEditRevisionError(projectID string, err error) error {
	if errors.Is(err, repository.ErrDramaDraftHasShots) {
		return NewAppError(http.StatusConflict, "作品已有手工镜头，请在分镜工作台编辑，不能整体替换草稿")
	}
	if errors.Is(err, repository.ErrInvalidDramaRevision) {
		return BadAuthRequest("编辑版本无效，请重新读取后再提交")
	}
	var conflict *repository.DramaRevisionConflict
	if !errors.As(err, &conflict) {
		return err
	}
	result := NewAppError(http.StatusConflict, "内容已变化，请比较当前版本后重新保存")
	result.Reason = "drama_revision_conflict"
	result.Details = map[string]any{
		"objectType": conflict.Kind, "objectId": conflict.ID,
		"expectedRevision": conflict.Expected, "currentRevision": conflict.Current,
		"reloadPath": "/dramas/" + projectID,
	}
	return result
}

func checkDramaReadRevision(projectID, kind, id string, expected *int64, current int64) error {
	if expected == nil {
		return nil
	}
	if *expected < 0 {
		return dramaEditRevisionError(projectID, repository.ErrInvalidDramaRevision)
	}
	if *expected != current {
		return dramaEditRevisionError(projectID, &repository.DramaRevisionConflict{Kind: kind, ID: id, Expected: *expected, Current: current})
	}
	return nil
}

func checkDramaSegmentIdentity(projectID, expected, actual string) error {
	if expected == "" || expected == actual {
		return nil
	}
	err := NewAppError(http.StatusConflict, "原片段已重新拆分，请重新定位；未保存内容仍可保留")
	err.Reason = "drama_segment_identity_conflict"
	err.Details = map[string]any{"objectType": "segment", "expectedSegmentId": expected, "currentSegmentId": actual, "reloadPath": "/dramas/" + projectID}
	return err
}

func removeUnchangedDramaCastFields(before model.DramaCast, fields map[string]any) {
	values := map[string]any{
		"category": before.Category, "name": before.Name, "aliases_json": before.AliasesJSON,
		"appearance": before.Appearance, "description": before.Description, "voice_instructions": before.VoiceInstructions,
		"image_prompt": before.ImagePrompt, "image_style_id": before.ImageStyleID,
		"image_style_name": before.ImageStyleName, "image_style_prompt": before.ImageStylePrompt,
		"look_name": before.LookName, "look_from_chapter": before.LookFromChapter, "look_to_chapter": before.LookToChapter,
		"voice_profile_id": before.VoiceProfileID, "voice_sample_resource_id": before.VoiceSampleResourceID,
		"locked": before.Locked,
	}
	for key, value := range fields {
		if previous, ok := values[key]; ok && previous == value {
			delete(fields, key)
		}
	}
}

func (s *Service) dramaShotRevisionChecks(projectID string, shot model.DramaShot, episodeRevision, segmentRevision *int64, segmentID string) ([]repository.DramaRevisionCheck, error) {
	checks := []repository.DramaRevisionCheck{{Kind: "episode", ID: shot.EpisodeID, Expected: episodeRevision}}
	if segmentRevision == nil && segmentID == "" {
		return checks, nil
	}
	rows, err := s.repo.DramaSegments(shot.EpisodeID)
	if err != nil {
		return nil, err
	}
	for _, segment := range rows {
		if segment.SegmentIndex == shot.SegmentIndex {
			if err := checkDramaSegmentIdentity(projectID, segmentID, segment.ID); err != nil {
				return nil, err
			}
			return append(checks, repository.DramaRevisionCheck{Kind: "segment", ID: segment.ID, Expected: segmentRevision}), nil
		}
	}
	return nil, dramaSegmentChangedError()
}
