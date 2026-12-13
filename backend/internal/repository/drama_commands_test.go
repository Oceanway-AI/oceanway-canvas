package repository

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/testdb"
)

func commandTestRepo(t *testing.T) (*Repository, *gorm.DB) {
	t.Helper()
	db, err := testdb.Open(t, &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&model.DramaCommand{}, &model.Project{}); err != nil {
		t.Fatal(err)
	}
	return NewStudio(db), db
}

func commandFixture() model.DramaCommand {
	return model.DramaCommand{ID: "receipt", UserID: "1", Product: "studio", CommandID: "create-draft", WorkspaceID: "personal-1", Operation: "draft.create", IntentHash: "input-hash", State: model.DramaCommandAdmitting}
}

func TestDramaCommandAtomicMutationAndReplay(t *testing.T) {
	repo, db := commandTestRepo(t)
	intent := commandFixture()
	failure := errors.New("fail after business mutation")
	_, _, err := repo.ApplyDramaCommand(intent, func(tx *Repository) (DramaCommandOutcome, error) {
		if err := tx.db.Create(&model.Project{ID: "draft", UserID: "1", Name: "atomic"}).Error; err != nil {
			return DramaCommandOutcome{}, err
		}
		return DramaCommandOutcome{}, failure
	})
	if !errors.Is(err, failure) {
		t.Fatalf("failure = %v", err)
	}
	for _, entity := range []any{&model.Project{}, &model.DramaCommand{}} {
		var count int64
		if err := db.Model(entity).Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("partial transaction survived: %T count=%d error=%v", entity, count, err)
		}
	}
	row, replayed, err := repo.ApplyDramaCommand(intent, func(tx *Repository) (DramaCommandOutcome, error) {
		err := tx.db.Create(&model.Project{ID: "draft", UserID: "1", Name: "atomic"}).Error
		return DramaCommandOutcome{ProjectID: "draft", State: model.DramaCommandApplied, ResultJSON: `{"projectId":"draft"}`}, err
	})
	if err != nil || replayed || row.ProjectID != "draft" {
		t.Fatalf("first application: %+v %v %v", row, replayed, err)
	}
	// The original input remains recoverable even after its former preconditions
	// have changed. Replaying never calls validation/mutation a second time.
	row, replayed, err = repo.ApplyDramaCommand(intent, func(*Repository) (DramaCommandOutcome, error) {
		t.Fatal("accepted replay performed a second business action")
		return DramaCommandOutcome{}, failure
	})
	if err != nil || !replayed || row.State != model.DramaCommandApplied {
		t.Fatalf("replay: %+v %v %v", row, replayed, err)
	}
}

func TestDramaCommandConcurrentConnectionsOnlyApplyOnce(t *testing.T) {
	repo, db := commandTestRepo(t)
	other, err := testdb.Reopen(t, db, &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	var applications atomic.Int64
	var ready sync.WaitGroup
	start := make(chan struct{})
	errorsOut := make(chan error, 2)
	for _, current := range []*Repository{repo, NewStudio(other)} {
		ready.Add(1)
		go func(r *Repository) {
			defer ready.Done()
			<-start
			_, _, e := r.ApplyDramaCommand(commandFixture(), func(tx *Repository) (DramaCommandOutcome, error) {
				applications.Add(1)
				e := tx.db.Create(&model.Project{ID: "concurrent-draft", UserID: "1", Name: "concurrent"}).Error
				return DramaCommandOutcome{ProjectID: "concurrent-draft", State: model.DramaCommandApplied, ResultJSON: `{"projectId":"concurrent-draft"}`}, e
			})
			errorsOut <- e
		}(current)
	}
	close(start)
	ready.Wait()
	close(errorsOut)
	for err := range errorsOut {
		if err != nil {
			t.Fatal(err)
		}
	}
	if applications.Load() != 1 {
		t.Fatalf("business applications = %d", applications.Load())
	}
}

func TestDramaCommandIntentAndActorIsolation(t *testing.T) {
	repo, _ := commandTestRepo(t)
	original := commandFixture()
	if _, _, err := repo.BeginDramaCommand(original); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*model.DramaCommand){
		func(v *model.DramaCommand) { v.IntentHash = "changed" },
		func(v *model.DramaCommand) { v.WorkspaceID = "other-space" },
		func(v *model.DramaCommand) { v.Operation = "asset.create" },
		func(v *model.DramaCommand) { v.TargetID = "another-work" },
	} {
		candidate := original
		change(&candidate)
		if _, _, err := repo.BeginDramaCommand(candidate); !errors.Is(err, ErrDramaCommandIntentConflict) {
			t.Fatalf("changed intent admitted: %+v %v", candidate, err)
		}
	}
	for _, query := range [][2]string{{"2", "studio"}, {"1", "drama"}} {
		if _, err := repo.DramaCommand(query[0], query[1], original.CommandID); !errors.Is(err, gorm.ErrRecordNotFound) {
			t.Fatalf("foreign receipt leaked: %v", err)
		}
	}
	otherProduct := original
	otherProduct.ID, otherProduct.Product = "other-product-receipt", "drama"
	if _, _, err := repo.BeginDramaCommand(otherProduct); err != nil {
		t.Fatalf("product-scoped command collided: %v", err)
	}
}

func TestDramaCommandRejectedBeforeExternalPrepareCannotIssue(t *testing.T) {
	repo, db := commandTestRepo(t)
	if err := db.AutoMigrate(&model.StudioExecution{}); err != nil {
		t.Fatal(err)
	}
	intent := commandFixture()
	if _, _, err := repo.CompleteDramaCommand(intent, DramaCommandOutcome{State: model.DramaCommandRejected, ResultJSON: `{"status":409,"reason":"invalid"}`}); err != nil {
		t.Fatal(err)
	}
	row, replayed, err := repo.PrepareDramaCommand(intent, func(tx *Repository) error {
		return tx.db.Create(&model.StudioExecution{TaskID: "should-not-exist", UserID: "1", CommandID: "root", State: "drama_admitting"}).Error
	})
	if err != nil || !replayed || row.State != model.DramaCommandRejected {
		t.Fatalf("rejected root preparation=%+v %v", row, err)
	}
	var count int64
	if err = db.Model(&model.StudioExecution{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("rejected command prepared external authority: %d %v", count, err)
	}
}
