package repository

import (
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/testdb"
)

func TestStudioDramaCanvasChildrenHoldParentUntilTerminal(t *testing.T) {
	db, err := testdb.Open(t, &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&model.StudioExecution{}, &model.DramaProduction{}, &model.DramaJob{}, &model.Task{}); err != nil {
		t.Fatal(err)
	}
	repo := NewStudio(db)
	for _, row := range []any{
		&model.StudioExecution{TaskID: "drama", UserID: "1", CommandID: "root", State: "drama"},
		&model.DramaProduction{ProjectID: "drama", UserID: "1", Status: model.DramaStatusCompleted},
		&model.StudioExecution{TaskID: "child", UserID: "1", CommandID: "child", State: "generation_v1", DramaProjectID: "drama", Released: true},
		&model.Task{ID: "child", UserID: "1", ProjectID: "canvas", Status: model.TaskStatusRunning},
	} {
		if err = db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err = repo.CompleteInactiveStudioDramas(); err != nil {
		t.Fatal(err)
	}
	root, err := repo.StudioExecution("1", "drama")
	if err != nil || root.State != "drama" {
		t.Fatalf("active canvas media released parent: %+v %v", root, err)
	}
	if err = db.Model(&model.Task{}).Where("id='child'").Update("status", model.TaskStatusSucceeded).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Model(&model.StudioExecution{}).Where("task_id='child'").Update("state", "agent").Error; err != nil {
		t.Fatal(err)
	}
	if err = repo.CompleteInactiveStudioDramas(); err != nil {
		t.Fatal(err)
	}
	root, _ = repo.StudioExecution("1", "drama")
	if root.State != "drama" {
		t.Fatal("agent between steps lost parent budget")
	}
	if err = db.Model(&model.StudioExecution{}).Where("task_id='child'").Update("state", "completed").Error; err != nil {
		t.Fatal(err)
	}
	if err = repo.CompleteInactiveStudioDramas(); err != nil {
		t.Fatal(err)
	}
	root, _ = repo.StudioExecution("1", "drama")
	if root.State != "completed" {
		t.Fatal("all-terminal work did not finish")
	}
}
