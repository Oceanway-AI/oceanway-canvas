package repository

import (
	"errors"
	"yingce/backend/internal/model"
)

// Reorder only this segment's existing shots. No object is copied or deleted;
// media remains readable and only this segment's derived output becomes stale.
func (r *Repository) ReorderDramaSegmentShots(projectID, episodeID, segmentID string, ids []string) (*model.DramaSegment, error) {
	segment, err := r.DramaSegment(projectID, segmentID)
	if err != nil {
		return nil, err
	}
	if segment.EpisodeID != episodeID {
		return nil, ErrDramaSegmentChanged
	}
	var shots []model.DramaShot
	if err := r.db.Where("episode_id = ? AND segment_index = ?", episodeID, segment.SegmentIndex).Order("position").Find(&shots).Error; err != nil {
		return nil, err
	}
	if len(shots) == 0 || len(shots) != len(ids) {
		return nil, errors.New("镜头顺序必须包含本片段的全部现有镜头")
	}
	available := map[string]bool{}
	for _, shot := range shots {
		available[shot.ID] = true
	}
	changed := false
	for i, id := range ids {
		if !available[id] {
			return nil, errors.New("镜头顺序含重复或不属于本片段的镜头")
		}
		delete(available, id)
		changed = changed || id != shots[i].ID
	}
	if !changed {
		return segment, nil
	}
	for i, id := range ids {
		if err := r.db.Model(&model.DramaShot{}).Where("id = ?", id).Update("position", -i-1).Error; err != nil {
			return nil, err
		}
	}
	for i, id := range ids {
		if err := r.db.Model(&model.DramaShot{}).Where("id = ?", id).Update("position", shots[i].Position).Error; err != nil {
			return nil, err
		}
	}
	if err := invalidateDramaSegment(r.db, *segment, map[string]any{"prompt_status": model.DramaMediaStale}, true, true); err != nil {
		return nil, err
	}
	return r.DramaSegment(projectID, segmentID)
}
