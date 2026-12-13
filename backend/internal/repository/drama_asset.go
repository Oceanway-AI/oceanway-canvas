package repository

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func (r *Repository) DramaCastForAsset(userID, assetID string) (*model.DramaCast, error) {
	var cast model.DramaCast
	err := r.db.Where("asset_id = ? AND project_id IN (?)", assetID,
		r.db.Model(&model.Project{}).Select("id").Where("user_id = ?", userID)).First(&cast).Error
	if err != nil {
		return nil, err
	}
	if err := r.hydrateDramaCasts([]*model.DramaCast{&cast}); err != nil {
		return nil, err
	}
	return &cast, nil
}

func (r *Repository) hydrateDramaCastRows(casts []model.DramaCast) error {
	rows := make([]*model.DramaCast, len(casts))
	for i := range casts {
		rows[i] = &casts[i]
	}
	return r.hydrateDramaCasts(rows)
}

func (r *Repository) hydrateDramaCasts(casts []*model.DramaCast) error {
	if len(casts) == 0 {
		return nil
	}
	ids := make([]string, 0, len(casts))
	for _, cast := range casts {
		if cast.AssetID == "" {
			return fmt.Errorf("film asset %s has no native identity", cast.ID)
		}
		ids = append(ids, cast.AssetID)
	}
	var records []model.Asset
	if err := r.db.Where("id IN ?", ids).Find(&records).Error; err != nil {
		return err
	}
	byID, versions := map[string]model.Asset{}, []string{}
	for _, row := range records {
		byID[row.ID] = row
		versions = append(versions, row.PrimaryVersionID)
	}
	var revisionRows []model.AssetVersion
	if err := r.db.Where("id IN ?", versions).Find(&revisionRows).Error; err != nil {
		return err
	}
	byVersion := map[string]model.AssetVersion{}
	for _, row := range revisionRows {
		byVersion[row.ID] = row
	}
	var reps []model.AssetRepresentation
	if err := r.db.Where("asset_version_id IN ?", versions).Find(&reps).Error; err != nil {
		return err
	}
	byCast := map[string]*model.DramaCast{}
	for _, cast := range casts {
		asset, ok := byID[cast.AssetID]
		if !ok {
			return gorm.ErrRecordNotFound
		}
		if err := assets.HydrateDramaAsset(cast, asset, byVersion[asset.PrimaryVersionID], reps); err != nil {
			return err
		}
		byCast[cast.ID] = cast
	}
	for _, cast := range casts {
		if cast.ParentID == "" {
			continue
		}
		parent := byCast[cast.ParentID]
		if parent == nil {
			parent = &model.DramaCast{}
			if err := r.db.Where("id = ? AND project_id = ? AND parent_id = ''", cast.ParentID, cast.ProjectID).First(parent).Error; err != nil {
				return err
			}
			if err := r.hydrateDramaCasts([]*model.DramaCast{parent}); err != nil {
				return err
			}
		}
		if parent.ProjectID != cast.ProjectID || parent.ParentID != "" {
			return fmt.Errorf("invalid film appearance parent")
		}
		cast.Name, cast.AliasesJSON = parent.Name, parent.AliasesJSON
		cast.Role = parent.Role
		cast.VoiceInstructions, cast.VoiceProfileID, cast.VoiceSampleResourceID = parent.VoiceInstructions, parent.VoiceProfileID, parent.VoiceSampleResourceID
		for _, key := range []string{"name", "aliases", "role", "voiceTimbre", "voiceProfileId", "voiceSampleResourceId", "voiceLanguage", "voiceAge"} {
			cast.AssetDefinition[key] = parent.AssetDefinition[key]
		}
	}
	return nil
}

func createDramaAsset(tx *gorm.DB, cast *model.DramaCast) error {
	var project model.Project
	if err := tx.Select("id", "user_id").First(&project, "id = ?", cast.ProjectID).Error; err != nil {
		return err
	}
	bundle, err := assets.BuildDramaAsset(*cast, project.UserID, nil)
	if err != nil {
		return err
	}
	for _, row := range []any{&bundle.Asset, &bundle.Link, &bundle.Versions} {
		if err := tx.Create(row).Error; err != nil {
			return err
		}
	}
	if len(bundle.Representations) > 0 {
		if err := tx.Create(&bundle.Representations).Error; err != nil {
			return err
		}
	}
	if len(bundle.Voices) > 0 {
		if err := tx.Create(&bundle.Voices).Error; err != nil {
			return err
		}
	}
	cast.AssetID, cast.AssetVersionID = bundle.Asset.ID, bundle.Asset.PrimaryVersionID
	return nil
}

var dramaAssetColumns = map[string]string{
	"role": "role", "description": "description", "appearance": "appearance",
	"image_prompt": "multiViewPrompt", "voice_instructions": "voiceTimbre",
	"voice_profile_id": "voiceProfileId", "voice_sample_resource_id": "voiceSampleResourceId",
}

// Called inside the existing film edit/worker transaction. Only native asset
// versions receive definitions/media; remaining columns describe film usage.
func updateDramaAsset(tx *gorm.DB, cast model.DramaCast, input map[string]any) (map[string]any, error) {
	usage, values := map[string]any{}, map[string]any{}
	for key, value := range input {
		if key == "native_asset_changed" {
			continue
		}
		_, mapped := dramaAssetColumns[key]
		if mapped || key == "name" || key == "aliases_json" || key == "image_resource_id" || key == "asset_definition" {
			values[key] = value
		} else {
			usage[key] = value
		}
	}
	if len(values) == 0 {
		return usage, nil
	}
	if cast.AssetID == "" {
		return nil, fmt.Errorf("film asset identity missing")
	}
	var asset model.Asset
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&asset, "id = ?", cast.AssetID).Error; err != nil {
		return nil, err
	}
	var current model.AssetVersion
	if err := tx.First(&current, "id = ? AND asset_id = ?", asset.PrimaryVersionID, asset.ID).Error; err != nil {
		return nil, err
	}
	var definition map[string]any
	if err := json.Unmarshal([]byte(current.DefinitionJSON), &definition); err != nil {
		return nil, err
	}
	if replacement, ok := values["asset_definition"].(map[string]any); ok {
		for key, value := range replacement {
			definition[key] = value
		}
	}
	for column, key := range dramaAssetColumns {
		if value, ok := values[column]; ok {
			definition[key] = value
		}
	}
	if value, ok := values["aliases_json"].(string); ok {
		var aliases []string
		if err := json.Unmarshal([]byte(value), &aliases); err != nil {
			return nil, err
		}
		definition["aliases"] = aliases
	}
	if name, ok := values["name"].(string); ok {
		asset.Title, definition["name"] = name, name
	}
	var oldReps []model.AssetRepresentation
	if err := tx.Where("asset_version_id = ?", current.ID).Find(&oldReps).Error; err != nil {
		return nil, err
	}
	imageID := ""
	for _, rep := range oldReps {
		if rep.Role == "primary" {
			imageID = rep.ResourceID
		}
	}
	if value, ok := values["image_resource_id"].(string); ok {
		imageID = value
	}
	encoded, err := json.Marshal(definition)
	if err != nil {
		return nil, err
	}
	now, versionID := time.Now(), kernel.NewID()
	var number int
	if err := tx.Model(&model.AssetVersion{}).Where("asset_id = ?", asset.ID).Select("COALESCE(MAX(version), 0)").Scan(&number).Error; err != nil {
		return nil, err
	}
	prompt, _ := definition["multiViewPrompt"].(string)
	version := model.AssetVersion{ID: versionID, AssetID: asset.ID, Version: number + 1, Status: model.AssetVersionStatusConfirmed, DefinitionJSON: string(encoded), Prompt: prompt, CreatedAt: now, UpdatedAt: now}
	asset.PrimaryVersionID, asset.UpdatedAt = versionID, now
	asset.PayloadJSON, err = assets.DramaAssetPayload(asset, cast, definition, imageID)
	if err != nil {
		return nil, err
	}
	if err := tx.Create(&version).Error; err != nil {
		return nil, err
	}
	voiceID, _ := definition["voiceProfileId"].(string)
	sampleID, _ := definition["voiceSampleResourceId"].(string)
	reps := assets.DramaAssetRepresentations(versionID, "", imageID, sampleID, now)
	for _, old := range oldReps {
		if old.Role == "primary" || old.Role == "turnaround_sheet" || old.Role == "voice_sample" {
			continue
		}
		old.ID, old.AssetVersionID, old.TaskID, old.CreatedAt = kernel.NewID(), versionID, versionID, now
		reps = append(reps, old)
	}
	if len(reps) > 0 {
		if err := tx.Create(&reps).Error; err != nil {
			return nil, err
		}
	}
	if voiceID != "" {
		instructions, _ := definition["voiceTimbre"].(string)
		voice := model.CharacterVoiceBinding{ID: kernel.NewID(), AssetVersionID: versionID, VoiceProfileID: voiceID, Instructions: instructions, CreatedAt: now, UpdatedAt: now}
		if err := tx.Create(&voice).Error; err != nil {
			return nil, err
		}
	}
	if err := tx.Model(&asset).Updates(map[string]any{"title": asset.Title, "primary_version_id": versionID, "payload_json": asset.PayloadJSON, "updated_at": now}).Error; err != nil {
		return nil, err
	}
	if _, ok := usage["revision"]; !ok {
		usage["revision"] = gorm.Expr("revision + 1")
	}
	return usage, nil
}

// Native editors and film commands acquire the same production/cast/asset locks.
// No execution is scheduled here: an edit only invalidates dependent inputs.
func lockNativeDramaAsset(tx *gorm.DB, assetID string) (*model.DramaCast, error) {
	var cast model.DramaCast
	if err := tx.Where("asset_id = ?", assetID).First(&cast).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	if _, err := (&Repository{db: tx}).DramaProductionStatusForUpdate(cast.ProjectID); err != nil {
		return nil, err
	}
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&cast, "id = ?", cast.ID).Error; err != nil {
		return nil, err
	}
	if err := (&Repository{db: tx}).hydrateDramaCasts([]*model.DramaCast{&cast}); err != nil {
		return nil, err
	}
	return &cast, nil
}

func finishNativeDramaAsset(tx *gorm.DB, cast *model.DramaCast, version model.AssetVersion, reps []model.AssetRepresentation) error {
	if cast == nil {
		return nil
	}
	fields := map[string]any{"native_asset_changed": true}
	imageID := ""
	for _, rep := range reps {
		if rep.Role == "primary" {
			imageID = rep.ResourceID
		}
	}
	if imageID != cast.ImageResourceID {
		fields["image_status"] = model.DramaMediaReady
		if imageID == "" {
			fields["image_status"] = ""
		}
		fields["image_version"] = gorm.Expr("image_version + 1")
		if imageID != "" {
			take := model.DramaTake{ID: kernel.NewID(), ProjectID: cast.ProjectID, Kind: "cast", OwnerID: cast.ID,
				ResourceID: imageID, AssetVersionID: version.ID, Version: cast.ImageVersion + 1, Prompt: version.Prompt, CreatedAt: version.CreatedAt}
			if err := tx.Create(&take).Error; err != nil {
				return err
			}
		}
	}
	return (&Repository{db: tx}).UpdateDramaCastFields(cast.ID, fields)
}

func prepareNativeDramaVersion(tx *gorm.DB, cast *model.DramaCast, asset *model.Asset, version *model.AssetVersion, reps []model.AssetRepresentation, voice *model.CharacterVoiceBinding) error {
	if cast == nil {
		return nil
	}
	var current model.Asset
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&current, "id = ?", asset.ID).Error; err != nil {
		return err
	}
	var maximum int
	if err := tx.Model(&model.AssetVersion{}).Where("asset_id = ?", asset.ID).Select("COALESCE(MAX(version), 0)").Scan(&maximum).Error; err != nil {
		return err
	}
	if version.Version != maximum+1 {
		return ErrProjectAssetVersionChanged
	}
	var definition map[string]any
	if err := json.Unmarshal([]byte(version.DefinitionJSON), &definition); err != nil {
		return err
	}
	if cast.ParentID != "" {
		asset.Title = cast.Name
		for _, key := range []string{"name", "aliases", "role", "voiceTimbre", "voiceProfileId", "voiceSampleResourceId", "voiceLanguage", "voiceAge"} {
			definition[key] = cast.AssetDefinition[key]
		}
	} else {
		definition["name"] = asset.Title
		definition["voiceProfileId"], definition["voiceSampleResourceId"] = "", ""
		if voice != nil {
			var profile model.VoiceProfile
			if err := tx.First(&profile, "id = ?", voice.VoiceProfileID).Error; err != nil {
				return err
			}
			definition["voiceProfileId"], definition["voiceSampleResourceId"] = voice.VoiceProfileID, profile.SampleResourceID
			definition["voiceTimbre"] = voice.Instructions
		}
	}
	version.Prompt, _ = definition["multiViewPrompt"].(string)
	encoded, err := json.Marshal(definition)
	if err != nil {
		return err
	}
	version.DefinitionJSON = string(encoded)
	imageID := ""
	for _, rep := range reps {
		if rep.Role == "primary" {
			imageID = rep.ResourceID
		}
	}
	asset.PayloadJSON, err = assets.DramaAssetPayload(*asset, *cast, definition, imageID)
	return err
}

func (r *Repository) updateDramaCastMatching(id string, allowed []string, revision *int64, fields map[string]any) (bool, error) {
	applied := false
	err := r.db.Transaction(func(tx *gorm.DB) error {
		query := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id)
		if len(allowed) > 0 {
			query = query.Where("image_status IN ?", allowed)
		}
		if revision != nil {
			query = query.Where("revision = ?", *revision)
		}
		var cast model.DramaCast
		if err := query.First(&cast).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		usage, err := updateDramaAsset(tx, cast, fields)
		if err != nil {
			return err
		}
		usage["updated_at"] = time.Now()
		if err := tx.Model(&model.DramaCast{}).Where("id = ?", id).Updates(usage).Error; err != nil {
			return err
		}
		applied = true
		return nil
	})
	return applied, err
}

func bindDramaTakeVersion(tx *gorm.DB, take *model.DramaTake) error {
	if take.Kind != "cast" {
		return nil
	}
	var cast model.DramaCast
	if err := tx.First(&cast, "id = ? AND project_id = ?", take.OwnerID, take.ProjectID).Error; err != nil {
		return err
	}
	var asset model.Asset
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&asset, "id = ?", cast.AssetID).Error; err != nil {
		return err
	}
	var rep model.AssetRepresentation
	err := tx.Where("asset_version_id = ? AND role = ? AND resource_id = ?", asset.PrimaryVersionID, "primary", take.ResourceID).First(&rep).Error
	if err == nil {
		take.AssetVersionID = asset.PrimaryVersionID
		return nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	var current model.AssetVersion
	if err := tx.First(&current, "id = ?", asset.PrimaryVersionID).Error; err != nil {
		return err
	}
	var number int
	if err := tx.Model(&model.AssetVersion{}).Where("asset_id = ?", asset.ID).Select("COALESCE(MAX(version), 0)").Scan(&number).Error; err != nil {
		return err
	}
	current.ID, current.Version, current.Prompt, current.Note = assets.DramaAssetRecordID("take", take.ID), number+1, take.Prompt, "影视产物历史"
	current.CreatedAt, current.UpdatedAt = take.CreatedAt, take.CreatedAt
	if err := tx.Create(&current).Error; err != nil {
		return err
	}
	reps := assets.DramaAssetRepresentations(current.ID, take.TaskID, take.ResourceID, "", take.CreatedAt)
	if len(reps) > 0 {
		if err := tx.Create(&reps).Error; err != nil {
			return err
		}
	}
	take.AssetVersionID = current.ID
	return nil
}
