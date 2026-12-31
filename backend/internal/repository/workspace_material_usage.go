package repository

import (
	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

// Filter inside the personal scope before keyset pagination. JSON text matches
// only narrow candidates. Callers verify exact typed IDs before returning a use.
func (r *Repository) MaterialUsageProjects(user, asset, resource, after string, limit int) ([]model.Project, error) {
	links := r.db.Model(&model.ProjectAssetLink{}).Select("project_id").Where("asset_id=?", asset)
	shots := r.db.Table("shot_asset_references r").Select("s.project_id").Joins("JOIN shots s ON r.shot_id=s.id JOIN asset_versions v ON v.id=r.asset_version_id").Where("v.asset_id=?", asset)
	canvases := r.materialCanvasCandidates(user, asset, resource).Select("project_id")
	candidates := r.db.Where("id IN (?) OR id IN (?) OR id IN (?)", links, shots, canvases)
	if resource != "" {
		casts := r.db.Table("drama_casts c").Select("c.project_id").
			Joins("JOIN assets a ON a.id=c.asset_id JOIN asset_representations ar ON ar.asset_version_id=a.primary_version_id").
			Where("a.user_id=? AND ar.resource_id=?", user, resource)
		segments := r.db.Model(&model.DramaSegment{}).Select("project_id").Where("position(? in reference_images_json)>0", resource)
		outputs := r.db.Model(&model.DramaTake{}).Select("project_id").Where("kind='video' AND resource_id=?", resource)
		videos := r.db.Table("drama_takes d").Select("d.project_id").Joins("JOIN tasks t ON t.id=d.task_id").
			Where("t.user_id=? AND d.kind='video' AND position(? in t.input_json)>0", user, resource)
		candidates = candidates.Or("id IN (?) OR id IN (?) OR id IN (?) OR id IN (?)", casts, segments, videos, outputs)
	}
	var result []model.Project
	err := r.personalProjects(user).Where(candidates).Where("id>?", after).Order("id").Limit(limit).Find(&result).Error
	return result, err
}

type MaterialShotUse struct{ ID, Title, AssetVersionID string }

func (r *Repository) MaterialShotUses(project, asset string) ([]MaterialShotUse, error) {
	var rows []MaterialShotUse
	err := r.db.Table("shot_asset_references r").Distinct("s.id, s.title, r.asset_version_id").
		Joins("JOIN shots s ON r.shot_id=s.id JOIN asset_versions v ON v.id=r.asset_version_id").
		Where("s.project_id=? AND v.asset_id=?", project, asset).Order("s.id, r.asset_version_id").Scan(&rows).Error
	return rows, err
}

type DramaMaterialUses struct {
	Episodes []model.DramaEpisode
	Segments []model.DramaSegment
	Shots    []model.DramaShot
	Takes    []model.DramaTake
}

// One read per relation for a whole work. Scripts, prompt text, credentials
// and unrelated generation results stay out of the usage response.
func (r *Repository) DramaMaterialUsage(project string) (DramaMaterialUses, error) {
	var rows DramaMaterialUses
	if err := r.db.Select("id", "number").Where("project_id=?", project).Find(&rows.Episodes).Error; err != nil {
		return rows, err
	}
	if err := r.db.Select("id", "episode_id", "segment_index", "reference_cast_ids_json", "reference_images_json").
		Where("project_id=?", project).Order("episode_id, segment_index").Find(&rows.Segments).Error; err != nil {
		return rows, err
	}
	if err := r.db.Select("id", "episode_id", "segment_index", "position", "cast_ids_json", "look_cast_ids_json", "prop_ids_json", "scene_cast_id").
		Where("project_id=?", project).Order("episode_id, position").Find(&rows.Shots).Error; err != nil {
		return rows, err
	}
	err := r.db.Select("id", "owner_id", "version", "task_id", "resource_id").Where("project_id=? AND kind='video'", project).
		Order("owner_id, version DESC,id").Find(&rows.Takes).Error
	return rows, err
}

func (r *Repository) materialCanvasCandidates(user, asset, resource string) *gorm.DB {
	q := r.db.Model(&model.CanvasProject{}).Where("user_id=? AND platform_workspace_id=''", user)
	if resource == "" {
		return q.Where("position(? in payload_json)>0", asset)
	}
	return q.Where("(position(? in payload_json)>0 OR position(? in payload_json)>0)", asset, resource)
}

func (r *Repository) FreeMaterialCanvases(user, asset, resource, after string, limit int) ([]model.CanvasProject, error) {
	var rows []model.CanvasProject
	err := r.materialCanvasCandidates(user, asset, resource).Select("id,title,payload_json").Where("project_id='' AND id>?", after).Order("id").Limit(limit).Find(&rows).Error
	return rows, err
}
