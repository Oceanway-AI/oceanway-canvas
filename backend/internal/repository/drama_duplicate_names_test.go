package repository

import (
	"fmt"
	"sync"
	"testing"
	"yingce/backend/internal/model"
	"yingce/backend/internal/testdb"
)

func TestDramaDuplicateNamesAreConcurrentIndependentIDs(t *testing.T) {
	db, err := testdb.Open(t)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Project{}); err != nil {
		t.Fatal(err)
	}
	repo := New(db)
	var wg sync.WaitGroup
	failures := make(chan error, 8)
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			failures <- repo.CreateProject(&model.Project{ID: fmt.Sprintf("work-%d", i), UserID: "owner", Type: model.ProjectTypeShortDrama, Name: "same title"})
		}()
	}
	wg.Wait()
	close(failures)
	for err := range failures {
		if err != nil {
			t.Fatal(err)
		}
	}
	var count int64
	if err := db.Model(&model.Project{}).Where("user_id = ? AND name = ?", "owner", "same title").Count(&count).Error; err != nil || count != 8 {
		t.Fatalf("count=%d error=%v", count, err)
	}
	if _, err := repo.ProjectForUser("another", "work-0"); err == nil {
		t.Fatal("same name bypassed ownership")
	}
	if err := repo.CreateProject(&model.Project{ID: "work-0", UserID: "owner", Type: model.ProjectTypeShortDrama, Name: "other title"}); err == nil {
		t.Fatal("duplicate ID accepted")
	}
	if err := repo.CreateProject(&model.Project{ID: "non-drama", UserID: "owner", Type: "video", Name: "same title"}); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateProject(&model.Project{ID: "non-drama-duplicate", UserID: "owner", Type: "video", Name: "same title"}); err != ErrProjectNameConflict {
		t.Fatalf("non-drama conflict=%v", err)
	}
}
