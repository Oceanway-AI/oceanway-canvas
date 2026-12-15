package app

import (
	"testing"

	"yingce/backend/internal/database"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// Only the current native version and the one actually pinned to the canvas
// belong to this work. Neither an unused version nor text in a transcript does.
func TestMaterialProjectNativePins(t *testing.T) {
	db := newPostgresTestDB(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(database.MigrateStudioSchema(db))
	save := func(m any) { t.Helper(); must(db.Create(m).Error) }
	save(&model.Project{ID: "work", UserID: "12", Name: "剧本", Type: "short-drama", HomeSite: "drama"})
	save(&model.Asset{ID: "role", UserID: "12", PrimaryVersionID: "current"})
	save(&model.ProjectAssetLink{ID: "link", ProjectID: "work", AssetID: "role"})
	for i, v := range []string{"current", "old", "unused", "sample", "session"} {
		save(&model.Resource{ID: v, UserID: "12", Provider: "platform", Status: model.ResourceStatusReady})
		save(&model.StudioMaterialReference{UserID: "12", OwnerID: "12", Product: "studio", ResourceID: v, AssetID: "item-" + v, VersionID: v, FileID: "file-" + v, BindingID: "pin-" + v})
		if i < 3 {
			save(&model.AssetVersion{ID: v, Version: i + 1, AssetID: "role"})
			save(&model.AssetRepresentation{ID: "repr-" + v, TaskID: "task-" + v, AssetVersionID: v, ResourceID: v, Role: "main"})
		}
	}
	save(&model.VoiceProfile{ID: "voice", UserID: "12", SampleResourceID: "sample"})
	save(&model.CharacterVoiceBinding{ID: "bound", AssetVersionID: "old", VoiceProfileID: "voice"})
	save(&model.CanvasProject{ID: "aux", UserID: "12", ProjectID: "work", PayloadJSON: `{"nodes":[{"id":"a","metadata":{"assetId":"role","assetVersionId":"old"}}]}`})
	save(&model.CloudAgentExecution{ID: "run", UserID: "12", CanvasID: "aux"})
	save(&model.CloudAgentPiSession{UserID: "12", RunID: "run", SessionJSONL: `{"text":"unused"}
{"storageKey":"resource:session"}
`})
	key := model.StudioMaterialProject{UserID: "12", Product: "drama", ProjectID: "work"}
	r := repository.NewStudio(db)
	snap, err := buildMaterialProjectSnapshot(r, key)
	must(err)
	want := []string{"current", "old", "sample", "session"}
	if len(snap.Members) != len(want) {
		t.Fatal(snap.Members)
	}
	for i, id := range want {
		if snap.Members[i].VersionID != id {
			t.Fatal(snap.Members)
		}
	}
	must(db.Model(&model.VoiceProfile{}).Where("id=?", "voice").Update("user_id", "13").Error)
	if _, err := buildMaterialProjectSnapshot(r, key); err == nil {
		t.Fatal("incomplete voice replaced the project")
	}
	must(db.Model(&model.VoiceProfile{}).Where("id=?", "voice").Update("user_id", "12").Error)
	must(db.Model(&model.CloudAgentPiSession{}).Where("run_id=?", "run").Update("session_jsonl", "{").Error)
	if _, err := buildMaterialProjectSnapshot(r, key); err == nil {
		t.Fatal("malformed retained session replaced the project")
	}
}
