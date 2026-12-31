package app

import (
	"testing"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/database"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func TestMaterialOriginFreeze(t *testing.T) {
	db := newPostgresTestDB(t)
	if err := database.MigrateStudioSchema(db); err != nil {
		t.Fatal(err)
	}
	s := &Service{repo: repository.NewStudio(db), dataDir: t.TempDir()}
	for _, row := range []any{
		&model.Project{ID: "work", UserID: "12", Type: "short-drama", HomeSite: "drama", Name: "同名"},
		&model.Project{ID: "other", UserID: "12", Type: "short-drama", HomeSite: "drama", Name: "同名"},
		&model.CanvasProject{ID: "main", UserID: "12", ProjectID: "work"},
		&model.CanvasProject{ID: "aux", UserID: "12", ProjectID: "work"},
		&model.CanvasProject{ID: "free", UserID: "12"},
		&model.CanvasProject{ID: "team", UserID: "12", PlatformWorkspaceID: "team_x"},
		&model.CanvasProject{ID: "foreign", UserID: "13"},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct{ id, app, ref, budget, want string }{
		{"work", "drama", "work", "work", "work"}, {"aux", "drama", "work", "work", "work"},
		{"main", "drama", "run", "", "work"}, {"free", "studio", "task", "", "free"}, {"", "studio", "opaque", "", ""},
		{"foreign", "studio", "task", "", "!"}, {"team", "studio", "task", "", "!"}, {"main", "drama", "other", "other", "!"},
		{"main", "studio", "run", "", "!"}, {"missing", "studio", "task", "", "!"},
	} {
		task := model.Task{UserID: "12", ProjectID: tc.id, PlatformProduct: tc.app}
		cmd := platformclient.MediaCommand{ProjectID: "forged", ProductTaskID: tc.ref}
		var sealed string
		err := s.repo.Transaction(func(r *repository.Repository) error {
			var err error
			sealed, err = s.freezeMediaOrigin(r, &task, tc.budget, &cmd)
			return err
		})
		if tc.want == "!" {
			if err == nil {
				t.Fatalf("accepted %+v", tc)
			}
			continue
		}
		if err != nil {
			t.Fatal(tc, err)
		}
		if tc.id == "aux" {
			if err = db.Model(&model.CanvasProject{}).Where("id=?", "aux").Update("project_id", "other").Error; err != nil {
				t.Fatal(err)
			}
		}
		var read platformclient.MediaCommand
		if err = s.decryptStudioValue(sealed, &read); err != nil || read.ProjectID != tc.want || read.ProductTaskID != tc.ref || task.ProjectID != tc.id {
			t.Fatalf("lost source %+v: %+v, %v", tc, read, err)
		}
	}
}
