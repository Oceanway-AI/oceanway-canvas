package app

import (
	"context"
	"encoding/json"
	"reflect"
	"sync"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/testdb"
)

func segmentEditCommandInput(f promptCandidateFixture, command, text string) DramaSegmentEditCommandRequest {
	revision := f.segment.Revision
	return DramaSegmentEditCommandRequest{CommandID: command, UpdateDramaSegmentRequest: UpdateDramaSegmentRequest{ExpectedRevision: &revision, ExpectedSegmentID: f.segment.ID, VideoPromptOverride: &text}}
}
func TestStudioDramaSegmentEditCommandUnknownReplayAndConflict(t *testing.T) {
	f := newPromptCandidateFixture(t, model.DramaStatusCompleted)
	req := segmentEditCommandInput(f, "edit-original", "甲慢慢推开门，说：今天出发。")
	accepted, err := f.s.UpdateStudioDramaSegmentCommand(t.Context(), f.session, "1", f.project, f.episode, 0, req)
	if err != nil {
		t.Fatal(err)
	}
	if !accepted.Saved || accepted.Revision != f.segment.Revision+1 || accepted.Command.State != model.DramaCommandApplied {
		t.Fatalf("accepted=%+v", accepted)
	}
	replayed, err := f.s.UpdateStudioDramaSegmentCommand(t.Context(), f.session, "1", f.project, f.episode, 0, req)
	if err != nil || !replayed.Command.Replayed || accepted.DramaEditResult != replayed.DramaEditResult {
		t.Fatalf("replay=%+v %v", replayed, err)
	}
	read, err := f.s.GetStudioDramaCommand(t.Context(), f.session, "1", req.CommandID, f.project)
	if err != nil || read.State != model.DramaCommandApplied {
		t.Fatalf("read=%+v %v", read, err)
	}
	if string(read.Result) == "" || containsPrivateEditText(read.Result, *req.VideoPromptOverride) {
		t.Fatal("receipt should retain IDs and revisions rather than full user text")
	}
	changed := req
	other := "另一个编辑"
	changed.VideoPromptOverride = &other
	_, err = f.s.UpdateStudioDramaSegmentCommand(t.Context(), f.session, "1", f.project, f.episode, 0, changed)
	assertDramaCommandReason(t, err, "drama_command_intent_conflict")
	changed.CommandID = "new-stale-edit"
	_, err = f.s.UpdateStudioDramaSegmentCommand(t.Context(), f.session, "1", f.project, f.episode, 0, changed)
	assertDramaCommandReason(t, err, "drama_revision_conflict")
	segment, _ := f.s.repo.DramaSegment(f.project, f.segment.ID)
	if segment.VideoPromptOverride != *req.VideoPromptOverride || segment.VideoResourceID != f.segment.VideoResourceID {
		t.Fatal("stale save overwrote content")
	}
	p, _ := f.s.repo.DramaProduction(f.project)
	if p.Status != model.DramaStatusWaiting || p.PauseReason != dramaLocalEditPauseReason {
		t.Fatal("local edit resumed completed project")
	}
	var jobs int64
	f.db.Model(&model.DramaJob{}).Where("project_id = ?", f.project).Count(&jobs)
	if jobs != 0 || f.provider.textPosts.Load() != 0 || f.provider.issues.Load() != 0 {
		t.Fatal("save generated models")
	}
}
func containsPrivateEditText(raw json.RawMessage, text string) bool {
	var value map[string]any
	_ = json.Unmarshal(raw, &value)
	for _, v := range value {
		if v == text {
			return true
		}
	}
	return false
}

func TestStudioDramaShotEditCommandConcurrentConnections(t *testing.T) {
	f := newPromptCandidateFixture(t, model.DramaStatusCompleted)
	episode, _ := f.s.repo.DramaEpisode(f.project, f.episode)
	text := "甲向门外迈出一步。"
	revision := f.segment.Revision
	req := DramaShotEditCommandRequest{CommandID: "shot-original", UpdateDramaShotRequest: UpdateDramaShotRequest{ExpectedEpisodeRevision: &episode.Revision, ExpectedSegmentRevision: &revision, ExpectedSegmentID: f.segment.ID, Action: &text}}
	otherDB, err := testdb.Reopen(t, f.db, &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	other := &Service{repo: repository.New(otherDB), dataDir: f.s.dataDir, studioPlatform: f.s.studioPlatform}
	start := make(chan struct{})
	results := make(chan DramaEditCommandAccepted, 2)
	errs := make(chan error, 2)
	var group sync.WaitGroup
	for _, svc := range []*Service{f.s, other} {
		group.Add(1)
		go func(s *Service) {
			defer group.Done()
			<-start
			result, err := s.UpdateStudioDramaShotCommand(context.Background(), f.session, "1", f.project, "candidate-shot", req)
			results <- result
			errs <- err
		}(svc)
	}
	close(start)
	group.Wait()
	close(results)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	var first *DramaEditResult
	replays := 0
	for result := range results {
		if first == nil {
			copy := result.DramaEditResult
			first = &copy
		} else if *first != result.DramaEditResult {
			t.Fatal("duplicate mutation")
		}
		if result.Command.Replayed {
			replays++
		}
	}
	if replays != 1 {
		t.Fatalf("replays=%d", replays)
	}
	segment, _ := f.s.repo.DramaSegment(f.project, f.segment.ID)
	if segment.Revision != f.segment.Revision+1 || segment.VideoResourceID != f.segment.VideoResourceID {
		t.Fatal("shot command did not apply once")
	}
	p, _ := f.s.repo.DramaProduction(f.project)
	if p.Status != model.DramaStatusWaiting {
		t.Fatal("shot edit resumed whole work")
	}
}

func TestStudioDramaSourceCommandsKeepPartialWritesIndependentlyRecoverable(t *testing.T) {
	f := newPromptCandidateFixture(t, model.DramaStatusWaiting)
	chapters, err := f.s.repo.DramaChapters(f.project)
	if err != nil || len(chapters) == 0 {
		t.Fatalf("chapters=%+v %v", chapters, err)
	}
	chapter := chapters[0]
	text := "甲：先保存这份原文。"
	chapterReq := DramaChapterEditCommandRequest{CommandID: "source-original", UpdateDramaChapterRequest: UpdateDramaChapterRequest{ExpectedRevision: &chapter.Revision, Text: &text}}
	saved, err := f.s.UpdateStudioDramaChapterCommand(t.Context(), f.session, "1", f.project, chapter.ID, chapterReq)
	if err != nil {
		t.Fatal(err)
	}
	episode, _ := f.s.repo.DramaEpisode(f.project, f.episode)
	bad := "bad-format"
	formatReq := DramaEpisodeEditCommandRequest{CommandID: "format-invalid", UpdateDramaEpisodeRequest: UpdateDramaEpisodeRequest{ExpectedRevision: &episode.Revision, SourceFormat: &bad}}
	if _, err := f.s.UpdateStudioDramaEpisodeCommand(t.Context(), f.session, "1", f.project, f.episode, formatReq); err == nil {
		t.Fatal("invalid format accepted")
	}
	current, _ := f.s.repo.ProjectUnit(f.project, chapter.ID)
	if current.SourceText != text || current.Revision != saved.Revision {
		t.Fatal("format failure rolled back successful source edit")
	}
	read, err := f.s.UpdateStudioDramaChapterCommand(t.Context(), f.session, "1", f.project, chapter.ID, chapterReq)
	if err != nil || !read.Command.Replayed || read.Revision != saved.Revision {
		t.Fatal("source unknown response not recovered")
	}
	good := "storyboard"
	formatReq.CommandID = "format-corrected"
	formatReq.SourceFormat = &good
	formatSaved, err := f.s.UpdateStudioDramaEpisodeCommand(t.Context(), f.session, "1", f.project, f.episode, formatReq)
	if err != nil {
		t.Fatal(err)
	}
	formatReplay, err := f.s.UpdateStudioDramaEpisodeCommand(t.Context(), f.session, "1", f.project, f.episode, formatReq)
	if err != nil || !formatReplay.Command.Replayed || formatSaved.Revision != formatReplay.Revision {
		t.Fatal("format unknown response not recovered")
	}
	var jobs int64
	f.db.Model(&model.DramaJob{}).Where("project_id = ?", f.project).Count(&jobs)
	if jobs != 0 {
		t.Fatal("source save triggered rewrite")
	}
}

func TestStudioDramaEditCommandNoopAndScopeIsolation(t *testing.T) {
	f := newPromptCandidateFixture(t, model.DramaStatusCompleted)
	req := segmentEditCommandInput(f, "same-prompt", f.segment.VideoPromptOverride)
	before, _ := f.s.repo.DramaProduction(f.project)
	_, err := f.s.UpdateStudioDramaSegmentCommand(t.Context(), f.session, "1", f.project, f.episode, 0, req)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := f.s.repo.DramaProduction(f.project)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("no-op changed project state")
	}
	f.provider.workspace.Store("other-personal")
	_, err = f.s.UpdateStudioDramaSegmentCommand(t.Context(), f.session, "1", f.project, f.episode, 0, req)
	assertDramaCommandReason(t, err, "drama_command_intent_conflict")
	if _, err = f.s.UpdateStudioDramaSegmentCommand(t.Context(), f.session, "2", f.project, f.episode, 0, req); err == nil {
		t.Fatal("other owner replayed edit")
	}
}

func TestStudioDramaCandidateAdoptionEditCommandKeepsGuardAndReplays(t *testing.T) {
	f := newPromptCandidateFixture(t, model.DramaStatusWaiting)
	candidate, err := f.s.RequestStudioDramaPromptCandidate(t.Context(), f.session, "1", f.project, f.episode, 0, f.request())
	if err != nil {
		t.Fatal(err)
	}
	run := f.run(t)
	if err = run.dispatch(false); err != nil {
		t.Fatal(err)
	}
	job, err := f.s.repo.DramaJob(f.project, candidate.JobID)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.s.ProcessNextTask(); err != nil {
		t.Fatal(err)
	}
	if err = run.syncRunningJob(job); err != nil {
		t.Fatal(err)
	}
	detail, err := f.s.DramaJobDetail("1", f.project, job.ID)
	if err != nil || detail.Candidate == nil {
		t.Fatalf("candidate=%+v %v", detail.Candidate, err)
	}
	req := segmentEditCommandInput(f, "adopt-original", detail.Candidate.CandidateText)
	req.CandidateJobID = job.ID
	preview, err := f.s.PreviewStudioDramaAction(t.Context(), f.session, "1", f.project, saveActionRequest("segment.edit", DramaActionTarget{EpisodeID: f.episode, Segments: []int{0}}, DramaSavePreviewInput{Segment: &req.UpdateDramaSegmentRequest}))
	if err != nil || !preview.Allowed {
		t.Fatalf("candidate save preview=%+v %v", preview, err)
	}
	req.PreviewID = preview.PreviewID
	accepted, err := f.s.UpdateStudioDramaSegmentCommand(t.Context(), f.session, "1", f.project, f.episode, 0, req)
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := f.s.UpdateStudioDramaSegmentCommand(t.Context(), f.session, "1", f.project, f.episode, 0, req)
	if err != nil || !replayed.Command.Replayed || accepted.Revision != replayed.Revision {
		t.Fatalf("candidate replay=%+v %v", replayed, err)
	}
	current, _ := f.s.repo.DramaSegment(f.project, f.segment.ID)
	if current.VideoPromptOverride != detail.Candidate.CandidateText {
		t.Fatal("candidate not adopted")
	}
	if f.provider.textPosts.Load() != 1 {
		t.Fatal("adoption generated text")
	}
}
