package assets

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"yingce/backend/internal/model"
)

// DramaAssetBundle uses the native asset records. Cast IDs remain film usage IDs.
// This pure conversion is shared by the one-time upgrade and new cast creation.
type DramaAssetBundle struct {
	Asset           model.Asset
	Link            model.ProjectAssetLink
	Versions        []model.AssetVersion
	Representations []model.AssetRepresentation
	Voices          []model.CharacterVoiceBinding
	TakeVersions    map[string]string
}

func DramaAssetRecordID(kind, id string) string {
	digest := sha256.Sum256([]byte("drama-asset/" + kind + "/" + id))
	return hex.EncodeToString(digest[:16])
}

func DramaAssetCategory(kind string) model.AssetCategory {
	switch kind {
	case "character":
		return model.AssetCategoryCharacter
	case "scene":
		return model.AssetCategoryEnvironment
	default:
		return model.AssetCategoryProp
	}
}

func DramaAssetDefinition(cast model.DramaCast) (map[string]any, error) {
	aliases := []string{}
	if cast.AliasesJSON != "" {
		if err := json.Unmarshal([]byte(cast.AliasesJSON), &aliases); err != nil {
			return nil, err
		}
	}
	definition := map[string]any{}
	for key, value := range cast.AssetDefinition {
		definition[key] = value
	}
	for key, value := range map[string]any{
		"name": cast.Name, "aliases": aliases, "role": cast.Role,
		"description": cast.Description, "appearance": cast.Appearance,
		"multiViewPrompt": cast.ImagePrompt, "voiceTimbre": cast.VoiceInstructions,
		"voiceProfileId": cast.VoiceProfileID, "voiceSampleResourceId": cast.VoiceSampleResourceID,
	} {
		definition[key] = value
	}
	return definition, nil
}

func DramaAssetPayload(asset model.Asset, cast model.DramaCast, definition map[string]any, imageID string) (string, error) {
	cover := ""
	if imageID != "" {
		cover = "/api/resources/" + imageID + "/file"
	}
	encoded, err := json.Marshal(map[string]any{
		"id": asset.ID, "kind": "entity", "title": asset.Title, "category": asset.Category,
		"status": asset.Status, "primaryVersionId": asset.PrimaryVersionID,
		"coverUrl": cover, "tags": []string{}, "data": map[string]any{"definition": definition},
		"metadata":  map[string]any{"dramaAsset": map[string]string{"projectId": cast.ProjectID, "castId": cast.ID, "parentId": cast.ParentID}},
		"createdAt": asset.CreatedAt.Format(time.RFC3339Nano), "updatedAt": asset.UpdatedAt.Format(time.RFC3339Nano),
	})
	return string(encoded), err
}

func DramaAssetRepresentations(versionID, operationID, imageID, voiceSampleID string, at time.Time) []model.AssetRepresentation {
	metadata, _ := json.Marshal(map[string]string{"sourceTaskId": operationID})
	var out []model.AssetRepresentation
	for _, item := range []struct{ role, kind, resource string }{{"primary", "image", imageID}, {"voice_sample", "audio", voiceSampleID}} {
		if item.resource == "" {
			continue
		}
		out = append(out, model.AssetRepresentation{ID: DramaAssetRecordID(item.role, versionID), AssetVersionID: versionID,
			TaskID: versionID, ResourceID: item.resource, MediaType: item.kind, Role: item.role, MetadataJSON: string(metadata), CreatedAt: at})
	}
	return out
}

func BuildDramaAsset(cast model.DramaCast, owner string, takes []model.DramaTake) (DramaAssetBundle, error) {
	var out DramaAssetBundle
	if owner == "" || cast.ID == "" || cast.ProjectID == "" {
		return out, fmt.Errorf("missing film asset identity")
	}
	definition, err := DramaAssetDefinition(cast)
	if err != nil {
		return out, err
	}
	encoded, err := json.Marshal(definition)
	if err != nil {
		return out, err
	}
	at := cast.UpdatedAt
	if at.IsZero() {
		at = time.Now()
	}
	created := cast.CreatedAt
	if created.IsZero() {
		created = at
	}
	out.Asset = model.Asset{ID: DramaAssetRecordID("asset", cast.ID), HomeSite: "drama", UserID: owner, Kind: "entity", Category: DramaAssetCategory(cast.Kind),
		Status: model.AssetVersionStatusConfirmed, Title: cast.Name, CreatedAt: created, UpdatedAt: at}
	out.Link = model.ProjectAssetLink{ID: DramaAssetRecordID("link", cast.ID), ProjectID: cast.ProjectID, AssetID: out.Asset.ID, Position: cast.Position, CreatedAt: created}
	out.TakeVersions = map[string]string{}
	for _, take := range takes {
		if take.Kind != "cast" || take.OwnerID != cast.ID || take.ProjectID != cast.ProjectID {
			return out, fmt.Errorf("foreign film asset history")
		}
		version := model.AssetVersion{ID: DramaAssetRecordID("take", take.ID), AssetID: out.Asset.ID, Version: len(out.Versions) + 1,
			Status: model.AssetVersionStatusConfirmed, DefinitionJSON: string(encoded), Prompt: take.Prompt,
			Note: "原影视产物历史；设定为接入时资料，原请求见任务记录", CreatedAt: take.CreatedAt, UpdatedAt: take.CreatedAt}
		out.Versions = append(out.Versions, version)
		out.Representations = append(out.Representations, DramaAssetRepresentations(version.ID, take.TaskID, take.ResourceID, "", take.CreatedAt)...)
		out.TakeVersions[take.ID] = version.ID
	}
	current := model.AssetVersion{ID: DramaAssetRecordID("initial", cast.ID), AssetID: out.Asset.ID, Version: len(out.Versions) + 1,
		Status: model.AssetVersionStatusConfirmed, DefinitionJSON: string(encoded), Prompt: cast.ImagePrompt, CreatedAt: at, UpdatedAt: at}
	out.Versions = append(out.Versions, current)
	out.Asset.PrimaryVersionID = current.ID
	out.Representations = append(out.Representations, DramaAssetRepresentations(current.ID, "", cast.ImageResourceID, cast.VoiceSampleResourceID, at)...)
	if cast.VoiceProfileID != "" {
		out.Voices = append(out.Voices, model.CharacterVoiceBinding{ID: DramaAssetRecordID("voice", current.ID), AssetVersionID: current.ID, VoiceProfileID: cast.VoiceProfileID, Instructions: cast.VoiceInstructions, CreatedAt: at, UpdatedAt: at})
	}
	out.Asset.PayloadJSON, err = DramaAssetPayload(out.Asset, cast, definition, cast.ImageResourceID)
	return out, err
}

// HydrateDramaAsset makes legacy HTTP DTO fields read projections, never a
// second definition store. Missing/invalid bindings must fail, not read old text.
func HydrateDramaAsset(cast *model.DramaCast, asset model.Asset, version model.AssetVersion, representations []model.AssetRepresentation) error {
	if cast.AssetID == "" || asset.ID != cast.AssetID || version.AssetID != asset.ID || asset.PrimaryVersionID != version.ID {
		return fmt.Errorf("invalid film asset binding")
	}
	var definition map[string]any
	if err := json.Unmarshal([]byte(version.DefinitionJSON), &definition); err != nil {
		return err
	}
	str := func(key string) string { value, _ := definition[key].(string); return value }
	cast.AssetVersionID, cast.AssetDefinition = version.ID, definition
	cast.Name, cast.Role, cast.Description, cast.Appearance = asset.Title, str("role"), str("description"), str("appearance")
	cast.ImagePrompt, cast.VoiceInstructions = version.Prompt, str("voiceTimbre")
	cast.VoiceProfileID, cast.VoiceSampleResourceID = str("voiceProfileId"), str("voiceSampleResourceId")
	aliases, err := json.Marshal(definition["aliases"])
	if err != nil {
		return err
	}
	cast.AliasesJSON = string(aliases)
	if cast.AliasesJSON == "null" {
		cast.AliasesJSON = "[]"
	}
	cast.ImageResourceID = ""
	for _, representation := range representations {
		if representation.AssetVersionID != version.ID {
			continue
		}
		if representation.Role == "primary" {
			cast.ImageResourceID = representation.ResourceID
		}
	}
	return nil
}
