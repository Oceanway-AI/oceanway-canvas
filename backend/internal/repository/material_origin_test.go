package repository

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/testdb"
)

// Hold the project as reference removal does. Wait for PostgreSQL to confirm
// admission is queued behind that exact transaction before locking its canvas.
func TestMaterialOriginProjectLockOrder(t *testing.T) {
	for _, tc := range []struct {
		name   string
		detach bool
		drama  bool
	}{
		{name: "remove-reference"},
		{name: "detach-canvas", detach: true},
		{name: "drama-detach", detach: true, drama: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, err := testdb.Open(t)
			if err != nil {
				t.Fatal(err)
			}
			project := model.Project{ID: "work", UserID: "101", Type: model.ProjectTypeGeneral, HomeSite: model.ProjectHomeStudio}
			canvas := model.CanvasProject{ID: "canvas", UserID: project.UserID, ProjectID: project.ID}
			rows := []any{&project, &canvas}
			if tc.drama {
				project.Type, project.HomeSite = model.ProjectTypeShortDrama, model.ProjectHomeDrama
				rows = append(rows,
					&model.StudioExecution{UserID: project.UserID, TaskID: project.ID, State: "drama"},
					&model.DramaProduction{UserID: project.UserID, ProjectID: project.ID, Status: model.DramaStatusCompleted})
			}
			if err := db.AutoMigrate(append(rows, &model.CanvasUnitLink{})...); err != nil {
				t.Fatal(err)
			}
			for _, row := range rows {
				if err := db.Create(row).Error; err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			repo := NewStudio(db.WithContext(ctx))
			origin := make(chan error, 1)
			editErr := repo.Transaction(func(edit *Repository) error {
				if _, err := edit.LockProjectForUser(project.UserID, project.ID); err != nil {
					return err
				}
				ready := make(chan int, 1)
				go func() {
					origin <- admitMaterialOriginForTest(repo, canvas, tc.drama, ready)
					close(ready)
				}()
				pid, ok := <-ready
				if !ok {
					return <-origin
				}
				for {
					var waiting bool
					if err := edit.db.Raw("SELECT pg_backend_pid() = ANY(pg_blocking_pids(?))", pid).Scan(&waiting).Error; err != nil {
						return err
					}
					if waiting {
						break
					}
					select {
					case early := <-origin:
						return fmt.Errorf("admission finished before waiting for the editor: %v", early)
					case <-time.After(5 * time.Millisecond):
					}
				}
				if tc.detach {
					return edit.UnassignCanvasFromProject(project.UserID, project.ID, canvas.ID, "{}", time.Now(), canvas.Revision)
				}
				rows, err := edit.LockProjectCanvasDocuments(project.UserID, project.ID)
				if err != nil {
					return err
				}
				if len(rows) != 1 || rows[0].ID != canvas.ID {
					return errors.New("editor did not lock the expected canvas")
				}
				return nil
			})
			if editErr != nil {
				t.Fatal(editErr)
			}
			err = <-origin
			var want error
			if tc.detach {
				want = ErrTaskStateConflict
			}
			if !errors.Is(err, want) {
				t.Fatalf("admission after edit: got %v, want %v", err, want)
			}
		})
	}
}

func admitMaterialOriginForTest(repo *Repository, canvas model.CanvasProject, drama bool, ready chan<- int) error {
	freeze := func(r *Repository) error {
		p, c, err := r.LockMaterialOrigin(canvas.UserID, canvas.ID)
		if err == nil && (p.ID != canvas.ProjectID || c.ID != canvas.ID || c.ProjectID != p.ID) {
			return errors.New("invalid lock result")
		}
		return err
	}
	return repo.Transaction(func(admit *Repository) error {
		var pid int
		if err := admit.db.Raw("SELECT pg_backend_pid()").Scan(&pid).Error; err != nil {
			return err
		}
		ready <- pid
		if drama {
			return admit.WithStudioDramaCanvasBudget(canvas.UserID, canvas.ID, canvas.ProjectID, freeze)
		}
		return freeze(admit)
	})
}
