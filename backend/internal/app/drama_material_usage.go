package app

import (
	"cmp"
	"slices"
	"yingce/backend/internal/model"
)

// Reuse native cast resolution and the original take input. An image added
// only to the project is never added to a shot or a preparation checklist.
func (s *Service) dramaMaterialLocations(user, asset, resource string, use *MaterialProjectUse) error {
	id := use.Project.ID
	casts, err := s.repo.DramaCasts(id)
	if err != nil {
		return err
	}
	byID := map[string]model.DramaCast{}
	matched := map[string]model.DramaCast{}
	for _, cast := range casts {
		byID[cast.ID] = cast
		if cast.AssetID != asset && (resource == "" || cast.ImageResourceID != resource && cast.VoiceSampleResourceID != resource) {
			continue
		}
		matched[cast.ID] = cast
		name := cast.Name
		if cast.LookName != "" {
			name += " · " + cast.LookName
		}
		use.Locations = append(use.Locations, MaterialUseLocation{Kind: "cast", CastID: cast.ID, Name: name, AssetVersionID: cast.AssetVersionID})
	}
	if len(matched) == 0 && resource == "" {
		return nil
	}
	rows, err := s.repo.DramaMaterialUsage(id)
	if err != nil {
		return err
	}
	episodes := map[string]int{}
	for _, ep := range rows.Episodes {
		episodes[ep.ID] = ep.Number
	}
	type segmentKey struct {
		episode string
		index   int
	}
	shots := map[segmentKey][]model.DramaShot{}
	for _, shot := range rows.Shots {
		key := segmentKey{shot.EpisodeID, shot.SegmentIndex}
		shots[key] = append(shots[key], shot)
	}
	lookup := func(id string) (model.DramaCast, bool) { cast, ok := byID[id]; return cast, ok }
	segments := map[string]MaterialUseLocation{}
	for _, seg := range rows.Segments {
		n, ok := episodes[seg.EpisodeID]
		if !ok {
			use.Incomplete = true
			continue
		}
		loc := MaterialUseLocation{EpisodeID: seg.EpisodeID, EpisodeNumber: n, SegmentID: seg.ID, SegmentIndex: seg.SegmentIndex}
		segments[seg.ID] = loc
		for _, shot := range shots[segmentKey{seg.EpisodeID, seg.SegmentIndex}] {
			for _, ref := range dramaEpisodeAssetReferences([]model.DramaShot{shot}, nil, lookup) {
				if ref.Status != "" {
					use.Incomplete = true
					continue
				}
				if cast, ok := matched[ref.CastID]; ok {
					row := loc
					row.Kind, row.ShotID, row.CastID, row.AssetVersionID, row.Position = "shot", shot.ID, cast.ID, cast.AssetVersionID, shot.Position
					use.Locations = append(use.Locations, row)
				}
			}
		}
		for _, ref := range dramaEpisodeAssetReferences(nil, []model.DramaSegment{seg}, lookup) {
			if ref.Status != "" {
				use.Incomplete = true
				continue
			}
			cast, ok := matched[ref.CastID]
			if !ok && (resource == "" || ref.ResourceID != resource) {
				continue
			}
			row := loc
			row.Kind, row.CastID, row.AssetVersionID = "segment", cast.ID, cast.AssetVersionID
			use.Locations = append(use.Locations, row)
		}
	}
	taskIDs := make([]string, 0, len(rows.Takes))
	for _, take := range rows.Takes {
		if take.TaskID != "" {
			taskIDs = append(taskIDs, take.TaskID)
		}
	}
	tasks, err := s.repo.DramaTakeTasks(user, taskIDs, true)
	if err != nil {
		return err
	}
	legacy, err := s.legacyDramaTakeImages(user, tasks)
	if err != nil {
		return err
	}
	for _, take := range rows.Takes {
		loc, ok := segments[take.OwnerID]
		if !ok {
			continue
		}
		loc.TakeID, loc.Version = take.ID, take.Version
		task, hasTask := tasks[take.TaskID]
		if resource != "" && take.ResourceID == resource {
			loc.Kind = "output"
			if hasTask && task.ProjectID == id {
				loc.Kind = "source"
			}
			use.Locations = append(use.Locations, loc)
		}
		if take.TaskID == "" {
			continue
		}
		images, unordered := takeInputImages(task, legacy)
		if images == nil {
			use.Incomplete = true
			continue
		}
		for i, image := range *images {
			// Match a file by immutable ID, and a native card only by its recorded cast identity.
			if (resource == "" || image.ResourceID != resource) && (image.CastID == "" || byID[image.CastID].AssetID != asset) {
				continue
			}
			loc.Kind, loc.ResourceID, loc.Name = "history", image.ResourceID, image.Label
			if _, valid := byID[image.CastID]; valid {
				loc.CastID = image.CastID
			} else {
				loc.CastID = ""
			}
			if !unordered {
				loc.Position = i + 1
			}
			use.Locations = append(use.Locations, loc)
		}
	}
	slices.SortStableFunc(use.Locations, func(a, b MaterialUseLocation) int {
		return cmp.Or(cmp.Compare(a.EpisodeNumber, b.EpisodeNumber), cmp.Compare(a.SegmentIndex, b.SegmentIndex))
	})
	return nil
}
