package app

import (
	"testing"
	"yingce/backend/internal/model"
)

func TestDramaNativeAssetSharedEditingDoesNotDispatch(t *testing.T) {
	f := newPromptCandidateFixture(t, model.DramaStatusWaiting)
	casts := []model.DramaCast{{ID: "native-cast", ProjectID: f.project, Kind: "character", Name: "甲", Appearance: "黑衣", AliasesJSON: "[]", Revision: 2, ImageResourceID: "kept-image", ImageStatus: model.DramaMediaReady}}
	if err := f.s.repo.CreateDramaCasts(casts); err != nil {
		t.Fatal(err)
	}
	cast := casts[0]
	name := "乙"
	updated, err := f.s.UpdateDramaCast("1", f.project, cast.ID, UpdateDramaCastRequest{Name: &name, ExpectedRevision: &cast.Revision})
	if err != nil {
		t.Fatal(err)
	}
	native, err := f.s.Character("1", cast.AssetID)
	if err != nil {
		t.Fatal(err)
	}
	if native.Asset.Title != name || native.Character.VersionID != updated.AssetVersionID {
		t.Fatal("native editor did not read film edit")
	}
	native.Character.Definition["appearance"] = "白衣"
	native.Character.Definition["multiViewPrompt"] = "新的形象提示词"
	if _, err := f.s.UpdateCharacter("1", cast.AssetID, UpdateProjectCharacterRequest{Name: name, Definition: native.Character.Definition}); err != nil {
		t.Fatal(err)
	}
	current, err := f.s.repo.DramaCast(f.project, cast.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Appearance != "白衣" || current.ImagePrompt != "新的形象提示词" || current.ImageResourceID != "kept-image" || current.Revision <= updated.Revision {
		t.Fatalf("native edit not shared: %+v", current)
	}
	if _, err := f.s.UpdateDramaCast("1", f.project, cast.ID, UpdateDramaCastRequest{Name: &name, ExpectedRevision: &cast.Revision}); err == nil {
		t.Fatal("stale film write accepted")
	}
	if _, err := f.s.Character("another-user", cast.AssetID); err == nil {
		t.Fatal("foreign asset readable")
	}
	resolved, err := cloudAgentResolveCharacter(f.s.repo, "1", f.project, map[string]any{"type": "text", "metadata": map[string]any{"workflowKind": "character", "characterAssetId": cast.AssetID}})
	if err != nil || resolved.Card.Definition["appearance"] != current.Appearance || resolved.Card.VersionID != current.AssetVersionID {
		t.Fatalf("Agent reads a different asset: %v", err)
	}
	look := []model.DramaCast{{ID: "native-look", ProjectID: f.project, ParentID: cast.ID, Kind: "character", Name: name, LookName: "夜装", Appearance: "蓝衣", AliasesJSON: "[]"}}
	if err := f.s.repo.CreateDramaCasts(look); err != nil {
		t.Fatal(err)
	}
	if look[0].AssetID == cast.AssetID {
		t.Fatal("look merged with character identity")
	}
	if _, err := f.s.UpdateDramaCast("1", f.project, cast.ID, UpdateDramaCastRequest{AssetDefinition: map[string]any{"role": "主角", "voiceLanguage": "中文"}}); err != nil {
		t.Fatal(err)
	}
	lookCard, err := f.s.Character("1", look[0].AssetID)
	if err != nil || lookCard.Character.Definition["role"] != "主角" || lookCard.Character.Definition["voiceLanguage"] != "中文" || lookCard.Character.Definition["appearance"] != "蓝衣" {
		t.Fatalf("look identity inheritance lost: %v", err)
	}
	if _, err := f.s.UnbindCharacterVoice("1", look[0].AssetID); err == nil {
		t.Fatal("native editor bypassed look voice inheritance")
	}
	if applied, err := f.s.repo.UpdateDramaCastIf(cast.ID, []string{model.DramaMediaReady}, map[string]any{"image_resource_id": "new-image", "image_status": model.DramaMediaReady}); err != nil || !applied {
		t.Fatalf("media completion: %v", err)
	}
	if err := f.s.repo.CreateDramaTake(&model.DramaTake{ID: "native-take", Kind: "cast", ProjectID: f.project, OwnerID: cast.ID, ResourceID: "new-image", Version: 2}); err != nil {
		t.Fatal(err)
	}
	current, err = f.s.repo.DramaCast(f.project, cast.ID)
	if err != nil || current.ImageResourceID != "new-image" {
		t.Fatal("media result not written to asset")
	}
	var take model.DramaTake
	if err := f.db.First(&take, "id = ?", "native-take").Error; err != nil || take.AssetVersionID != current.AssetVersionID {
		t.Fatalf("history not linked to same version: %v", err)
	}
	for _, entity := range []any{&model.Task{}, &model.DramaJob{}} {
		var count int64
		if err := f.db.Model(entity).Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Fatalf("edit dispatched %T", entity)
		}
	}
}
