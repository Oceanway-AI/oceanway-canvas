package app

import (
	"encoding/json"
	"strings"
	"testing"

	"yingce/backend/internal/database"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func TestLibraryDisplayUsesVerifiedLinksAndCurrentImage(t *testing.T) {
	db := newPostgresTestDB(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(database.MigrateStudioSchema(db))
	s := &Service{repo: repository.NewStudio(db)}
	save := func(row any) { t.Helper(); must(db.Create(row).Error) }
	save(&model.Project{ID: "work", Name: "同名", UserID: "12", HomeSite: "drama"})
	save(&model.Project{ID: "private", Name: "其他用户", UserID: "13"})
	save(&model.Project{ID: "team", Name: "团队", UserID: "12", PlatformWorkspaceID: "team"})
	for _, id := range []string{"role", "scene", "prop", "missing", "roleForeign"} {
		category := model.AssetCategoryProp
		if id == "scene" {
			category = model.AssetCategoryEnvironment
		}
		if strings.HasPrefix(id, "role") {
			category = model.AssetCategoryCharacter
		}
		save(&model.Asset{ID: id, UserID: "12", Kind: "entity", Category: category, HomeSite: "drama", PrimaryVersionID: id + "-v2", PayloadJSON: `{"data":{"definition":{},"coverStorageKey":"resource:stale"},"metadata":{"projectName":"stale","projectIds":["private"]}}`})
		for _, p := range []string{"work", "private", "team"} {
			save(&model.ProjectAssetLink{ID: p + id, AssetID: id, ProjectID: p})
		}
		for i, v := range []string{id + "-v1", id + "-v2"} {
			owner := "12"
			if (id == "missing" || id == "roleForeign") && i == 1 {
				owner = "13"
			}
			save(&model.Resource{ID: v, UserID: owner, Kind: "image", Status: model.ResourceStatusReady})
			save(&model.AssetVersion{ID: v, AssetID: id, Version: i + 1, DefinitionJSON: "{}"})
			role := "primary"
			if strings.HasPrefix(id, "role") {
				role = "turnaround_sheet"
			}
			save(&model.AssetRepresentation{ID: v, TaskID: v, AssetVersionID: v, ResourceID: v, MediaType: "image", Role: role})
		}
	}
	page, err := s.UserAssetsPage("12", 1, 40, UserAssetPageFilter{HomeSite: "drama"})
	must(err)
	if page.Total != 5 || len(page.Assets) != 5 || page.KindCounts["entity"] != 5 {
		t.Fatal(page)
	}
	for _, id := range []string{"prop", "scene", "missing"} {
		asset, err := s.repo.AssetForUser("12", id)
		must(err)
		summary, err := s.projectAssetSummary("12", "work", asset)
		must(err)
		if summary.Visual == nil || summary.PrimaryVersionID != id+"-v2" {
			t.Fatal("missing current visual")
		}
		if id == "missing" {
			if summary.StorageKey != "" || summary.Visual.Status != "missing" {
				t.Fatal("leaked another owner image")
			}
		} else if summary.StorageKey != "resource:"+id+"-v2" || summary.Visual.Status != "ready" {
			t.Fatal("project visual disagrees with list")
		}
	}
	for _, id := range []string{"role", "roleForeign"} {
		a, err := s.repo.AssetForUser("12", id)
		must(err)
		summary, err := s.projectAssetSummary("12", "work", a)
		must(err)
		card := summary.Character
		if card == nil || card.VersionID != id+"-v2" {
			t.Fatal("invalid role version")
		}
		if id == "roleForeign" && (len(card.Representations) > 0 || card.VisualStatus == "ready") {
			t.Fatal("unauthorized character cover in project")
		}
		if id == "role" && (len(card.Representations) != 1 || card.Representations[0].ResourceID != "role-v2") {
			t.Fatal("missing current role image")
		}
	}
	for _, row := range page.Assets {
		var value struct {
			ID       string
			Metadata struct {
				ProjectName string
				ProjectIDs  []string
			}
			Data struct{ CoverStorageKey, VisualStatus string }
		}
		must(json.Unmarshal(row, &value))
		if value.Metadata.ProjectName != "同名" || strings.Join(value.Metadata.ProjectIDs, ",") != "work" {
			t.Errorf("unverified projects: %s", row)
		}
		if value.ID == "missing" || value.ID == "roleForeign" {
			if value.Data.CoverStorageKey != "" || value.Data.VisualStatus == "ready" {
				t.Errorf("foreign resource: %s", row)
			}
		} else if value.Data.CoverStorageKey != "resource:"+value.ID+"-v2" || value.Data.VisualStatus != "ready" {
			t.Errorf("wrong current cover: %s", row)
		}
	}
}

func TestLibraryDisplayManualReferencesKeepProjectAndVersion(t *testing.T) {
	db := newPostgresTestDB(t)
	if err := database.MigrateStudioSchema(db); err != nil {
		t.Fatal(err)
	}
	s := &Service{repo: repository.NewStudio(db)}
	for _, row := range []any{
		&model.Project{ID: "p", UserID: "12", HomeSite: "drama"},
		&model.Asset{ID: "file", UserID: "12", Kind: "image", PrimaryVersionID: "file-v2", Title: "同名", Status: model.AssetVersionStatusConfirmed},
		&model.Asset{ID: "cast", UserID: "12", Kind: "entity", PrimaryVersionID: "cast-v2", Title: "同名", Status: model.AssetVersionStatusConfirmed},
		&model.DramaCast{ID: "c", ProjectID: "p", AssetID: "cast"},
		&model.ProjectAssetLink{ID: "ref", ProjectID: "p", AssetID: "file"},
		&model.ProjectAssetLink{ID: "role", ProjectID: "p", AssetID: "cast"},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	refs, count, err := s.dramaAgentProjectReferences("12", "p")
	if err != nil || count != 1 || len(refs) != 1 || refs[0]["assetId"] != "file" || refs[0]["assetVersionId"] != "file-v2" {
		t.Fatalf("reference projection: %v %v %v", refs, count, err)
	}
	if _, count, err := s.dramaAgentProjectReferences("13", "p"); err != nil || count != 0 {
		t.Fatal("other user saw manual references")
	}
}
