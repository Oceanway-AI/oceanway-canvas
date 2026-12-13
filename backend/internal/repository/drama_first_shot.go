package repository

import "yingce/backend/internal/model"

// Caller holds the original production/episode edit revision locks and has
// checked that this is an unstarted empty episode. No scheduler work is added.
func (r *Repository) CreateDramaFirstShotRecords(shot *model.DramaShot, segment *model.DramaSegment) error {
	if err := r.db.Create(shot).Error; err != nil {
		return err
	}
	if err := r.db.Create(segment).Error; err != nil {
		return err
	}
	if err := r.UpdateDramaEpisodeUser(shot.EpisodeID, map[string]any{"shot_count": 1, "duration_ms": shot.DurationMs}); err != nil {
		return err
	}
	return r.UpdateDramaProduction(shot.ProjectID, map[string]any{})
}
