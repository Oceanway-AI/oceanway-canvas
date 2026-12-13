package app

import (
	"testing"

	"yingce/backend/internal/model"
)

func TestDramaCastUpdateClearsCanceledQueuedDescendantPrompt(t *testing.T) {
	s, fake := newDramaTestService(t)
	project := createTestDramaWithMedia(t, s, DramaReviewEvery, DramaMediaManual).Project.ID
	runDramaTicks(t, s, project, 20)
	episodes, err := s.repo.DramaEpisodes(project)
	if err != nil || len(episodes) == 0 {
		t.Fatalf("episodes: %v", err)
	}
	segments, err := s.repo.DramaSegments(episodes[0].ID)
	if err != nil || len(segments) < 2 {
		t.Fatalf("segments: %+v %v", segments, err)
	}
	var cast model.DramaCast
	if err := fake.db.Where("project_id = ? AND name = ?", project, "纳兰嫣然").First(&cast).Error; err != nil {
		t.Fatal(err)
	}
	jobs := make([]model.DramaJob, 0, len(segments))
	for _, segment := range segments {
		if err := s.repo.UpdateDramaSegmentFields(segment.ID, map[string]any{"prompt_status": model.DramaMediaQueued}); err != nil {
			t.Fatal(err)
		}
		jobs = append(jobs, model.DramaJob{ID: newID(), ProjectID: project, EpisodeID: episodes[0].ID, ShotID: segment.ID, Kind: model.DramaJobSegmentPrompt, Status: model.DramaJobQueued})
	}
	if err := s.repo.CreateDramaJobs(jobs); err != nil {
		t.Fatal(err)
	}
	if err := s.repo.UpdateDramaCastFields(cast.ID, map[string]any{"appearance": "原文补全的白衣与发饰"}); err != nil {
		t.Fatal(err)
	}
	for _, job := range jobs {
		stored, err := s.repo.DramaJob(project, job.ID)
		if err != nil || stored.Status != model.DramaJobCanceled || stored.TaskID != "" {
			t.Fatalf("old unsubmitted input must be retired: %+v %v", stored, err)
		}
		segment, err := s.repo.DramaSegment(project, job.ShotID)
		if err != nil || segment.PromptStatus != "" {
			t.Fatalf("cancelled queue left the prompt permanently busy: %+v %v", segment, err)
		}
	}
	pending, err := s.repo.PendingDramaSegments(project)
	if err != nil || len(pending) < len(segments) {
		t.Fatalf("updated inputs were not returned to the native scheduler: %+v %v", pending, err)
	}
}
