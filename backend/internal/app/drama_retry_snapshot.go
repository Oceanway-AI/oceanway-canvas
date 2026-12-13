package app

import (
	"slices"
	"strings"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// Freeze the selected input graph, not worker clocks or unrelated output slots.
// Exact media bodies and authoritative prices are also bound by the preview.
func dramaRetrySourceHashes(repo *repository.Repository, p *model.DramaProduction, actions []dramaRetryAction) ([]string, error) {
	castIDs, episodeIDs, segmentIDs, chapterIDs := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	allCasts, allChapters, allEpisodes := false, false, false
	for _, action := range actions {
		if action.EpisodeID != "" {
			episodeIDs[action.EpisodeID] = true
		}
		switch action.Kind {
		case model.DramaJobCastImage:
			castIDs[action.ObjectID] = true
		case model.DramaJobSegmentPrompt, model.DramaJobSegmentVideo:
			segmentIDs[action.ObjectID] = true
		case model.DramaJobScript:
			allCasts = true
		case model.DramaJobBible, model.DramaJobPlan:
			allCasts, allChapters, allEpisodes = true, true, true
		}
	}
	casts, err := repo.DramaCasts(p.ProjectID)
	if err != nil {
		return nil, err
	}
	castByID := map[string]model.DramaCast{}
	for _, cast := range casts {
		castByID[cast.ID] = cast
	}
	episodes, err := repo.DramaEpisodes(p.ProjectID)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(episodes, func(a, b model.DramaEpisode) int { return strings.Compare(a.ID, b.ID) })
	hashes := []string{}
	settings := parseDramaSettings(p.SettingsJSON)
	for _, episode := range episodes {
		if !allEpisodes && !episodeIDs[episode.ID] {
			continue
		}
		for _, id := range decodeStringList(episode.ChapterIDsJSON) {
			chapterIDs[id] = true
		}
		episode.CreatedAt, episode.UpdatedAt = time.Time{}, time.Time{}
		episode.Error, episode.FinalResourceID, episode.SubtitleSRT = "", "", ""
		episode.FinalStale, episode.ShotCount, episode.DurationMs = false, 0, 0
		hashes = append(hashes, dramaPreviewHash(struct {
			Episode       model.DramaEpisode
			SourceWindows string
		}{episode, episode.SourceWindowsJSON}))
		shots, err := repo.DramaShots(episode.ID)
		if err != nil {
			return nil, err
		}
		for _, shot := range shots {
			shot.CreatedAt, shot.UpdatedAt = time.Time{}, time.Time{}
			hashes = append(hashes, dramaPreviewHash(shot))
		}
		segments, err := repo.DramaSegments(episode.ID)
		if err != nil {
			return nil, err
		}
		for i, segment := range segments {
			if !segmentIDs[segment.ID] {
				continue
			}
			selectedShots := []model.DramaShot{}
			for _, shot := range shots {
				if shot.SegmentIndex == segment.SegmentIndex {
					selectedShots = append(selectedShots, shot)
				}
			}
			collectDramaShotCasts(castIDs, dramaSelectedReferenceShots(segment, selectedShots), []int{segment.SegmentIndex})
			// Dialogue/voice dependencies remain relevant even with custom image references.
			collectDramaShotCasts(castIDs, selectedShots, nil)
			speakers, err := dramaSegmentAudioSpeakers(selectedShots, castByID, dramaSpeakerIndex(castByID), segment.AudioCastIDsJSON)
			if err != nil {
				return nil, err
			}
			for _, speaker := range speakers {
				castIDs[speaker.ID] = true
			}
			segment.CreatedAt, segment.UpdatedAt = time.Time{}, time.Time{}
			segment.PromptError, segment.VideoError = "", ""
			hashes = append(hashes, dramaPreviewHash(struct {
				Segment                 model.DramaSegment
				PromptContentDurationMs int64
			}{segment, segment.PromptContentDurationMs}))
			if i > 0 && !settings.parallelVideo() {
				previous := segments[i-1]
				hashes = append(hashes, dramaPreviewHash(struct {
					ID, Status, Tail string
					Revision         int64
					Index            int
				}{previous.ID, previous.VideoStatus, previous.TailFrameResourceID, previous.Revision, previous.SegmentIndex}))
			}
		}
	}
	// A look depends on its base character, including the ready base image.
	for id := range castIDs {
		seen := map[string]bool{}
		for cast := castByID[id]; cast.ParentID != "" && !seen[cast.ParentID]; cast = castByID[cast.ParentID] {
			seen[cast.ParentID], castIDs[cast.ParentID] = true, true
		}
	}
	slices.SortFunc(casts, func(a, b model.DramaCast) int { return strings.Compare(a.ID, b.ID) })
	for _, cast := range casts {
		if !allCasts && !castIDs[cast.ID] {
			continue
		}
		cast.CreatedAt, cast.UpdatedAt = time.Time{}, time.Time{}
		if !castIDs[cast.ID] {
			cast.ImageStatus, cast.ImageResourceID, cast.ImageVersion = "", "", 0
		}
		hashes = append(hashes, dramaPreviewHash(cast))
	}
	if allChapters || len(chapterIDs) > 0 {
		chapters, err := repo.DramaChapters(p.ProjectID)
		if err != nil {
			return nil, err
		}
		for _, chapter := range chapters {
			if !allChapters && !chapterIDs[chapter.ID] {
				continue
			}
			hashes = append(hashes, dramaPreviewHash(struct {
				ID, ProjectID, Title, Text string
				Position                   int
				Revision                   int64
			}{chapter.ID, chapter.ProjectID, chapter.Title, chapter.SourceText, chapter.Position, chapter.Revision}))
		}
	}
	return hashes, nil
}

func dramaRetryTaskHash(task *model.Task) string {
	var diagnostic *model.TaskExecutionDiagnostic
	if value := taskExecutionDiagnostic(task); value != nil {
		diagnostic = &model.TaskExecutionDiagnostic{Code: value.Code, Category: value.Category, Source: value.Source, Phase: value.Phase, TaskSubmitted: value.TaskSubmitted, SubmissionOutcome: value.SubmissionOutcome, RetryClass: value.RetryClass, RecoveryAction: value.RecoveryAction, RecoveryAvailability: value.RecoveryAvailability}
	}
	return dramaPreviewHash(struct {
		ID, UserID, ProjectID, Provider, Type, Model, Input, Result, RequestID, ProviderRequestID, Workspace, Recovery string
		Status                                                                                                         model.TaskStatus
		ProjectionPending                                                                                              bool
		Diagnostic                                                                                                     *model.TaskExecutionDiagnostic
	}{task.ID, task.UserID, task.ProjectID, task.Provider, task.Type, task.Model, task.InputJSON, task.ResultJSON, task.PlatformGenerationRequest, task.ProviderRequestID, task.PlatformWorkspaceID, task.MediaRecoveryJSON, task.Status, task.PlatformProjectionPending, diagnostic})
}
