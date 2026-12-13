package repository

import (
	"sync"
	"testing"

	"yingce/backend/internal/database"
	"yingce/backend/internal/model"
	"yingce/backend/internal/testdb"
)

func TestPlatformProductBindingSurvivesReopen(t *testing.T) {
	for _, product := range []string{"studio", "drama", "commerce"} {
		t.Run(product, func(t *testing.T) {
			db, err := testdb.Open(t)
			if err != nil {
				t.Fatal(err)
			}
			if err := database.MigrateStudioSchema(db); err != nil {
				t.Fatal(err)
			}
			if err := NewStudio(db).BindPlatformProduct(product); err != nil {
				t.Fatal(err)
			}
			reopened, err := testdb.Reopen(t, db)
			if err != nil {
				t.Fatal(err)
			}
			if err := NewStudio(reopened).BindPlatformProduct(product); err != nil {
				t.Fatal(err)
			}
			for _, other := range []string{"studio", "drama", "commerce", ""} {
				if other != product && NewStudio(reopened).BindPlatformProduct(other) == nil {
					t.Fatalf("existing %s schema accepted %s", product, other)
				}
			}
		})
	}
}

func TestPlatformProductRejectsLegacyDataRebinding(t *testing.T) {
	db, err := testdb.Open(t)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.SystemSetting{}, &model.Project{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Project{ID: "existing", UserID: "101", Name: "Original work"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := NewStudio(db).BindPlatformProduct("drama"); err == nil {
		t.Fatal("existing Studio data acquired another product identity")
	}
	if err := NewStudio(db).BindPlatformProduct("studio"); err != nil {
		t.Fatal(err)
	}
	var project model.Project
	if err := db.First(&project, "id = ?", "existing").Error; err != nil || project.UserID != "101" {
		t.Fatalf("legacy data changed: %+v %v", project, err)
	}
}

func TestPlatformProductConcurrentFirstStart(t *testing.T) {
	db, err := testdb.Open(t)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.SystemSetting{}); err != nil {
		t.Fatal(err)
	}
	other, err := testdb.Reopen(t, db)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for index, repo := range []*Repository{NewStudio(db), NewStudio(other)} {
		product := []string{"drama", "commerce"}[index]
		wg.Add(1)
		go func() {
			defer wg.Done()
			results <- repo.BindPlatformProduct(product)
		}()
	}
	wg.Wait()
	close(results)
	successes := 0
	for err := range results {
		if err == nil {
			successes++
		}
	}
	if successes != 1 {
		t.Fatalf("expected one immutable schema identity, got %d", successes)
	}
}
