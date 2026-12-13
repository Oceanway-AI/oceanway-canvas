package database

import (
	"testing"
	"yingce/backend/internal/model"
)

func TestStudioSchema105AllowsDuplicateDramaNamesAfterUpgrade(t *testing.T) {
	db := studioSchemaDB(t)
	if err := MigrateStudioSchema(db); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("DROP INDEX idx_projects_unique_name").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE UNIQUE INDEX idx_projects_user_name ON projects(user_id,name)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Where("version >= ?", 106).Delete(&schemaMigration{}).Error; err != nil {
		t.Fatal(err)
	}
	original := model.Project{ID: "original-drama", UserID: "1", Type: model.ProjectTypeShortDrama, Name: "shared title", Revision: 7}
	if err := db.Create(&original).Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := MigrateStudioSchema(db); err != nil {
			t.Fatal(err)
		}
	}
	if db.Migrator().HasIndex(&model.Project{}, "idx_projects_user_name") || !db.Migrator().HasIndex(&model.Project{}, "idx_projects_unique_name") {
		t.Fatal("wrong project name index")
	}
	if err := db.Create(&model.Project{ID: "second-drama", UserID: "1", Type: model.ProjectTypeShortDrama, Name: original.Name}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.First(&original, "id = ?", original.ID).Error; err != nil || original.Revision != 7 {
		t.Fatal("migration changed existing project")
	}
	for i, id := range []string{"video1", "video2"} {
		err := db.Create(&model.Project{ID: id, UserID: "1", Type: "video", Name: "unique video"}).Error
		if (i == 1) != (err != nil) {
			t.Fatalf("other project uniqueness index=%d error=%v", i, err)
		}
	}
	if err := RequireStudioSchemaVersion(db); err != nil {
		t.Fatal(err)
	}
}
