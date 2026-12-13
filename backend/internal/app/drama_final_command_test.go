package app

import (
	"errors"
	"sync"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func finalCommandFixture(t *testing.T) (promptCandidateFixture, DramaFinalCommandRequest) {
	t.Helper()
	f := newPromptCandidateFixture(t, model.DramaStatusCompleted)
	resource := model.Resource{ID: "final-mp4", UserID: "1", Kind: "video", Status: model.ResourceStatusReady, MimeType: "video/mp4", DurationMs: 2000}
	if err := f.db.Create(&resource).Error; err != nil {
		t.Fatal(err)
	}
	episode, _ := f.s.repo.DramaEpisode(f.project, f.episode)
	return f, DramaFinalCommandRequest{CommandID: "final-original", SaveDramaFinalRequest: SaveDramaFinalRequest{ResourceID: resource.ID, Revision: &episode.Revision}}
}

func TestStudioDramaFinalCommandConcurrentReplayFreezesReceipt(t *testing.T) {
	f, req := finalCommandFixture(t)
	var group sync.WaitGroup
	results := make([]DramaEditCommandAccepted, 4)
	errs := make([]error, len(results))
	start := make(chan struct{})
	for i := range results {
		group.Add(1)
		go func() {
			defer group.Done()
			<-start
			results[i], errs[i] = f.s.SaveStudioDramaFinalCommand(t.Context(), f.session, "1", f.project, f.episode, req)
		}()
	}
	close(start)
	group.Wait()
	for i, result := range results {
		if errs[i] != nil || result.EpisodeRevision != *req.Revision+1 {
			t.Fatalf("request %d returned %+v %v", i, result, errs[i])
		}
	}
	var takes int64
	f.db.Model(&model.DramaTake{}).Where("kind = ? AND owner_id = ?", "final", f.episode).Count(&takes)
	if takes != 1 {
		t.Fatalf("final wrote %d takes", takes)
	}
	if err := f.db.Model(&model.DramaEpisode{}).Where("id = ?", f.episode).Updates(map[string]any{"revision": gorm.Expr("revision + 1"), "final_stale": true}).Error; err != nil {
		t.Fatal(err)
	}
	replay, err := f.s.SaveStudioDramaFinalCommand(t.Context(), f.session, "1", f.project, f.episode, req)
	if err != nil || !replay.Command.Replayed || replay.Revision != results[0].Revision {
		t.Fatalf("replay adopted a newer revision: %+v %v", replay, err)
	}
	current, _ := f.s.repo.DramaEpisode(f.project, f.episode)
	if !current.FinalStale || current.Revision != replay.Revision+1 {
		t.Fatal("replay overwrote newer episode")
	}
}

func TestStudioDramaFinalCommandLateRevisionRejectedDurably(t *testing.T) {
	f, req := finalCommandFixture(t)
	callback := "dwp02:race_before_final_apply"
	var once sync.Once
	if err := f.db.Callback().Create().Before("gorm:create").Register(callback, func(tx *gorm.DB) {
		if tx.Statement.Table == "drama_commands" {
			once.Do(func() {
				tx.AddError(f.db.Model(&model.DramaEpisode{}).Where("id = ?", f.episode).UpdateColumn("revision", gorm.Expr("revision + 1")).Error)
			})
		}
	}); err != nil {
		t.Fatal(err)
	}
	_, err := f.s.SaveStudioDramaFinalCommand(t.Context(), f.session, "1", f.project, f.episode, req)
	if err == nil || err.(*AppError).Details["admitted"] != false {
		t.Fatalf("late final CAS not durably rejected: %v", err)
	}
	if err := f.db.Callback().Create().Remove(callback); err != nil {
		t.Fatal(err)
	}
	read, err := f.s.GetStudioDramaCommand(t.Context(), f.session, "1", req.CommandID, f.project)
	if err != nil || read.State != model.DramaCommandRejected {
		t.Fatalf("final rejection=%+v %v", read, err)
	}
	var takes int64
	f.db.Model(&model.DramaTake{}).Where("kind = ? AND owner_id = ?", "final", f.episode).Count(&takes)
	if takes != 0 {
		t.Fatal("rejected final created take")
	}
}

func TestStudioDramaFinalCommandFailureRollsBackAndRecoversSameID(t *testing.T) {
	f, req := finalCommandFixture(t)
	callback := "dwp02:fail_final_take"
	if err := f.db.Callback().Create().Before("gorm:create").Register(callback, func(tx *gorm.DB) {
		if tx.Statement.Table == "drama_takes" {
			tx.AddError(errors.New("fixture rejects final take"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.SaveStudioDramaFinalCommand(t.Context(), f.session, "1", f.project, f.episode, req); err == nil {
		t.Fatal("expected take failure")
	}
	if err := f.db.Callback().Create().Remove(callback); err != nil {
		t.Fatal(err)
	}
	episode, _ := f.s.repo.DramaEpisode(f.project, f.episode)
	if episode.Revision != *req.Revision || episode.FinalResourceID != "" {
		t.Fatal("failed take did not roll back final registration")
	}
	result, err := f.s.SaveStudioDramaFinalCommand(t.Context(), f.session, "1", f.project, f.episode, req)
	if err != nil || result.EpisodeRevision != *req.Revision+1 {
		t.Fatalf("same command recovery=%+v %v", result, err)
	}
	if f.provider.textPosts.Load() != 0 || f.provider.issues.Load() != 0 {
		t.Fatal("final issued a model or new budget")
	}
}
