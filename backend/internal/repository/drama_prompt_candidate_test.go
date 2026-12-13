package repository

import (
	"testing"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/testdb"
)

func TestStudioDramaRootWaitsForCandidateApplication(t *testing.T) {
	db, err := testdb.Open(t, &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&model.StudioExecution{}, &model.DramaProduction{}, &model.DramaJob{}, &model.Task{}); err != nil {
		t.Fatal(err)
	}
	repo := NewStudio(db)
	for _, row := range []any{
		&model.StudioExecution{TaskID: "work", UserID: "1", CommandID: "root", State: "drama"},
		&model.DramaProduction{ProjectID: "work", UserID: "1", Status: model.DramaStatusCompleted},
		&model.DramaJob{ID: "candidate", ProjectID: "work", Kind: model.DramaJobPromptCandidate, Status: model.DramaJobQueued, RunWhilePaused: true},
	} {
		if err = db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, state := range []string{model.DramaJobQueued, model.DramaJobRunning} {
		if err = db.Model(&model.DramaJob{}).Where("id='candidate'").Update("status", state).Error; err != nil {
			t.Fatal(err)
		}
		if err = repo.CompleteInactiveStudioDramas(); err != nil {
			t.Fatal(err)
		}
		root, e := repo.StudioExecution("1", "work")
		if e != nil || root.State != "drama" {
			t.Fatalf("released with %s job: %+v %v", state, root, e)
		}
	}
	if err = db.Model(&model.DramaJob{}).Where("id='candidate'").Update("status", model.DramaJobSucceeded).Error; err != nil {
		t.Fatal(err)
	}
	if err = repo.CompleteInactiveStudioDramas(); err != nil {
		t.Fatal(err)
	}
	root, err := repo.StudioExecution("1", "work")
	if err != nil || root.State != "completed" {
		t.Fatalf("terminal work did not close: %+v %v", root, err)
	}
}

func TestStudioDramaRootCleanupSerializesWithCandidateAdmission(t *testing.T) {
	db, err := testdb.Open(t, &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&model.StudioExecution{}, &model.DramaProduction{}, &model.DramaJob{}, &model.Task{}); err != nil {
		t.Fatal(err)
	}
	other, err := testdb.Reopen(t, db, &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	repo, cleanup := NewStudio(db), NewStudio(other)
	if err = db.Create(&model.StudioExecution{TaskID: "work", UserID: "1", CommandID: "root", State: "drama"}).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Create(&model.DramaProduction{ProjectID: "work", UserID: "1", Status: model.DramaStatusCompleted}).Error; err != nil {
		t.Fatal(err)
	}
	locked, commit := make(chan struct{}), make(chan struct{})
	admitted := make(chan error, 1)
	go func() {
		admitted <- repo.Transaction(func(tx *Repository) error {
			if e := tx.LockStudioDramaBudget("1", "work"); e != nil {
				return e
			}
			close(locked)
			<-commit
			return tx.CreateDramaJobs([]model.DramaJob{{ID: "new-candidate", ProjectID: "work", Kind: model.DramaJobPromptCandidate, Status: model.DramaJobQueued, RunWhilePaused: true}})
		})
	}()
	<-locked
	cleaned := make(chan error, 1)
	go func() { cleaned <- cleanup.CompleteInactiveStudioDramas() }()
	select {
	case e := <-cleaned:
		close(commit)
		<-admitted
		t.Fatalf("cleanup ignored admission root lock: %v", e)
	case <-time.After(75 * time.Millisecond):
	}
	close(commit)
	if e := <-admitted; e != nil {
		t.Fatal(e)
	}
	if e := <-cleaned; e != nil {
		t.Fatal(e)
	}
	root, err := repo.StudioExecution("1", "work")
	if err != nil || root.State != "drama" {
		t.Fatalf("root closed over committed candidate: %+v %v", root, err)
	}
}
