package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const dramaEpisodeAssetsNotReady = "episode_assets_not_ready"

type DramaEpisodeAssetIssue struct {
	CastID     string `json:"castId,omitempty"`
	ResourceID string `json:"resourceId,omitempty"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Status     string `json:"status"`
}

type DramaEpisodeAssetReadiness struct {
	Ready      bool                     `json:"ready"`
	Total      int                      `json:"total"`
	ReadyCount int                      `json:"readyCount"`
	Missing    []DramaEpisodeAssetIssue `json:"missing"`
	CastIDs    []string                 `json:"castIds,omitempty"`
	Items      []DramaEpisodeAssetIssue `json:"items,omitempty"`
}

// A custom segment selection adds references; it cannot remove the assets used
// by another shot in the episode from the episode's production prerequisites.
func dramaEpisodeAssetReferences(shots []model.DramaShot, segments []model.DramaSegment, lookup func(string) (model.DramaCast, bool), prepared ...string) []DramaEpisodeAssetIssue {
	refs := []DramaEpisodeAssetIssue{}
	seen := map[string]bool{}
	addCast := func(id string) {
		if id != "" && !seen["cast:"+id] {
			seen["cast:"+id] = true
			refs = append(refs, DramaEpisodeAssetIssue{CastID: id, Kind: "image", Name: "引用资产"})
		}
	}
	decode := func(raw, label string) []string {
		if strings.TrimSpace(raw) == "" {
			return nil
		}
		var ids []string
		if json.Unmarshal([]byte(raw), &ids) != nil || ids == nil {
			refs = append(refs, DramaEpisodeAssetIssue{Kind: "image", Name: label, Status: "invalid_references"})
			return nil
		}
		for _, id := range ids {
			if strings.TrimSpace(id) == "" {
				refs = append(refs, DramaEpisodeAssetIssue{Kind: "image", Name: label, Status: "invalid_references"})
				return nil
			}
		}
		return ids
	}
	for _, raw := range prepared {
		for _, id := range decode(raw, "本集资产清单") {
			addCast(id)
		}
	}
	// The prepared list is the production prerequisite. Storyboard mentions are
	// descriptive references, not permission to expand that list after preparation.
	// Explicit segment references below remain mandatory, including manual choices.
	if len(prepared) == 0 || strings.TrimSpace(prepared[0]) == "" {
		for _, shot := range shots {
			looks := decode(shot.LookCastIDsJSON, "镜头造型配置")
			dressed := map[string]bool{}
			for _, id := range looks {
				if cast, ok := lookup(id); ok && cast.ParentID != "" {
					dressed[cast.ParentID] = true
				}
				addCast(id)
			}
			for _, id := range decode(shot.CastIDsJSON, "镜头角色配置") {
				if !dressed[id] {
					addCast(id)
				}
			}
			for _, id := range decode(shot.PropIDsJSON, "镜头道具配置") {
				addCast(id)
			}
			addCast(shot.SceneCastID)
		}
	}
	for _, segment := range segments {
		for _, id := range decode(segment.ReferenceCastIDsJSON, "片段资产配置") {
			addCast(id)
		}
		var images []model.DramaReferenceImage
		if strings.TrimSpace(segment.ReferenceImagesJSON) != "" && (json.Unmarshal([]byte(segment.ReferenceImagesJSON), &images) != nil || images == nil) {
			refs = append(refs, DramaEpisodeAssetIssue{Kind: "image", Name: "片段参考图片配置", Status: "invalid_references"})
		}
		for _, image := range images {
			key := "resource:" + image.ResourceID
			if !seen[key] {
				seen[key] = true
				refs = append(refs, DramaEpisodeAssetIssue{ResourceID: image.ResourceID, Kind: "image", Name: firstNonEmpty(image.Name, "参考图片")})
			}
		}
	}
	return refs
}

func dramaEpisodeAssets(shots []model.DramaShot, segments []model.DramaSegment, lookup func(string) (model.DramaCast, bool), resource dramaResourceLookup, prepared ...string) (DramaEpisodeAssetReadiness, error) {
	out := DramaEpisodeAssetReadiness{Ready: true, Missing: []DramaEpisodeAssetIssue{}}
	out.Items = dramaEpisodeAssetReferences(shots, segments, lookup, prepared...)
	for i, ref := range out.Items {
		out.Total++
		if ref.CastID != "" {
			// 参考图作业按造型归属。就绪后仍需在相关分集显示同一请求。
			out.CastIDs = append(out.CastIDs, ref.CastID)
			cast, found := lookup(ref.CastID)
			if !found {
				ref.Status = "missing"
			} else {
				ref.Name, ref.Kind, ref.ResourceID = cast.Name, cast.Kind, cast.ImageResourceID
				if cast.LookName != "" {
					ref.Name += " · " + cast.LookName
				}
				if cast.ImageStatus != model.DramaMediaReady || cast.ImageResourceID == "" {
					ref.Status = firstNonEmpty(cast.ImageStatus, model.DramaMediaDraft)
					if cast.ImageStatus == model.DramaMediaReady {
						ref.Status = "missing_image"
					}
					if cast.Locked {
						ref.Status = "locked"
					} else if !dramaCastHasImageBrief(cast) {
						ref.Status = "description_missing"
					}
				}
			}
		}
		if ref.Status == "" && resource != nil {
			image, err := resource(ref.ResourceID)
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return out, err
			}
			if err != nil || image == nil || image.Status != model.ResourceStatusReady || image.Kind != "image" {
				ref.Status = "resource_unavailable"
			}
		}
		if ref.Status != "" {
			out.Missing = append(out.Missing, ref)
		} else {
			ref.Status = model.DramaMediaReady
			out.ReadyCount++
		}
		out.Items[i] = ref
	}
	out.Ready = len(out.Missing) == 0
	return out, nil
}

func (state DramaEpisodeAssetReadiness) message() string {
	names := make([]string, 0, len(state.Missing))
	for _, item := range state.Missing {
		names = append(names, item.Name)
	}
	return "请先完成本集资产：" + strings.Join(names, "、")
}

func dramaEpisodeAssetsError(episodeID string, state DramaEpisodeAssetReadiness) error {
	err := NewAppError(http.StatusConflict, state.message())
	err.Reason = dramaEpisodeAssetsNotReady
	err.Details = map[string]any{"episodeId": episodeID, "assetReadiness": state}
	return err
}

func loadDramaEpisodeAssets(repo *repository.Repository, projectID, episodeID string) (DramaEpisodeAssetReadiness, error) {
	states, err := repo.DramaVideoWaitStates(projectID, []string{episodeID})
	if err != nil {
		return DramaEpisodeAssetReadiness{}, err
	}
	if states[episodeID] == nil {
		return DramaEpisodeAssetReadiness{}, gorm.ErrRecordNotFound
	}
	casts, err := repo.DramaCasts(projectID)
	if err != nil {
		return DramaEpisodeAssetReadiness{}, err
	}
	result, err := loadDramaEpisodeAssetStates(repo, states, casts)
	return result[episodeID], err
}

func requireDramaEpisodeAssets(repo *repository.Repository, projectID, episodeID string) error {
	state, err := loadDramaEpisodeAssets(repo, projectID, episodeID)
	if err != nil {
		return err
	}
	if !state.Ready {
		return dramaEpisodeAssetsError(episodeID, state)
	}
	return nil
}

func loadDramaEpisodeAssetStates(repo *repository.Repository, states map[string]*repository.DramaVideoWaitState, casts []model.DramaCast) (map[string]DramaEpisodeAssetReadiness, error) {
	byID := make(map[string]model.DramaCast, len(casts))
	for _, cast := range casts {
		byID[cast.ID] = cast
	}
	lookup := func(id string) (model.DramaCast, bool) { cast, ok := byID[id]; return cast, ok }
	resourceIDs := []string{}
	for _, state := range states {
		for _, ref := range dramaEpisodeAssetReferences(state.Shots, state.Segments, lookup, state.Episode.AssetCastIDsJSON) {
			id := ref.ResourceID
			if ref.CastID != "" {
				id = byID[ref.CastID].ImageResourceID
			}
			if id != "" {
				resourceIDs = append(resourceIDs, id)
			}
		}
	}
	rows, err := repo.ResourcesByIDs(resourceIDs)
	if err != nil {
		return nil, err
	}
	resources := make(map[string]model.Resource, len(rows))
	for _, row := range rows {
		resources[row.ID] = row
	}
	resource := func(id string) (*model.Resource, error) {
		row, ok := resources[id]
		if !ok {
			return nil, gorm.ErrRecordNotFound
		}
		return &row, nil
	}
	result := make(map[string]DramaEpisodeAssetReadiness, len(states))
	for id, state := range states {
		if dramaEpisodeAssetPlanMissing(state.Episode, state.Shots) {
			result[id] = DramaEpisodeAssetReadiness{Missing: []DramaEpisodeAssetIssue{{Name: "本集资产清单", Kind: "preparation", Status: "preparing"}}}
			continue
		}
		result[id], err = dramaEpisodeAssets(state.Shots, state.Segments, lookup, resource, state.Episode.AssetCastIDsJSON)
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}
