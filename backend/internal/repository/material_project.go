package repository

import (
	"database/sql"
	"strings"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

// The lease is short and detached from the remote call. A new local mutation
// advances wake, invalidating both an earlier read and its delayed response.
func (r *Repository) ClaimMaterialProject(products []string, now time.Time) (model.StudioMaterialProject, error) {
	var row model.StudioMaterialProject
	err := r.db.Raw(`WITH due AS (
 SELECT m.user_id,m.product,m.project_id FROM studio_material_projects m
 WHERE m.next_at<=? AND m.state<>'conflict' AND m.product IN (?)
 AND EXISTS (SELECT 1 FROM studio_material_authorities a
   WHERE a.user_id=m.user_id AND a.product=m.product AND a.expires_at>?)
 ORDER BY m.next_at,m.user_id,m.product,m.project_id LIMIT 1 FOR UPDATE SKIP LOCKED
 ) UPDATE studio_material_projects m SET wake=m.wake+1,next_at=? FROM due d
 WHERE (m.user_id,m.product,m.project_id)=(d.user_id,d.product,d.project_id) RETURNING m.*`,
		now, products, now.Add(time.Minute), now.Add(time.Minute)).Scan(&row).Error
	return row, err
}

func (r *Repository) SaveMaterialProject(row model.StudioMaterialProject) (bool, error) {
	result := r.db.Model(&row).Where("wake=?", row.Wake).
		Select("revision", "delivered", "snapshot", "state", "attempts", "next_at").Updates(&row)
	return result.RowsAffected == 1, result.Error
}

func (r *Repository) MaterialProjectState(user, product, id string) (string, error) {
	if !r.studioSchema {
		return "", nil
	}
	var state string
	err := r.db.Model(&model.StudioMaterialProject{}).Select("state").Where("user_id=? AND product=? AND project_id=?", user, product, id).Scan(&state).Error
	return state, err
}

func (r *Repository) ReadMaterialProject(fn func(*Repository) error) error {
	return r.db.Transaction(func(tx *gorm.DB) error { return fn(NewStudio(tx)) }, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
}

type MaterialProjectSource struct {
	Project                           model.Project
	Canvases                          []model.CanvasProject
	AssetIDs, VersionIDs, ResourceIDs []string
}

// Only read records within a validated personal scope. Stream JSON columns
// separately to avoid retaining every canvas, task and transcript in memory.
func (r *Repository) MaterialProjectSource(k model.StudioMaterialProject, visit func(string) error) (MaterialProjectSource, error) {
	var out MaterialProjectSource
	canvas := r.db.Model(&model.CanvasProject{}).Where("user_id=? AND platform_workspace_id=''", k.UserID)
	scopes := []string{}
	if k.Standalone {
		canvas = canvas.Where("id=? AND project_id=''", k.ProjectID)
		var n int64
		if err := r.personalProjects(k.UserID).Where("id=?", k.ProjectID).Count(&n).Error; err != nil {
			return out, err
		}
		if n > 0 {
			return out, ErrTaskStateConflict
		}
	} else {
		p, err := r.ProjectForUser(k.UserID, k.ProjectID)
		if err != nil {
			return out, err
		}
		if p.HomeSite != k.Product {
			return out, ErrTaskStateConflict
		}
		out.Project = *p
		var n int64
		if err := r.db.Model(&model.CanvasProject{}).Where("user_id=? AND id=? AND platform_workspace_id=''", k.UserID, k.ProjectID).Count(&n).Error; err != nil {
			return out, err
		}
		if n > 0 {
			return out, ErrTaskStateConflict
		}
		canvas = canvas.Where("project_id=?", k.ProjectID)
		scopes = append(scopes, k.ProjectID)
		if err := r.db.Model(&model.ProjectAssetLink{}).Where("project_id=?", k.ProjectID).Pluck("asset_id", &out.AssetIDs).Error; err != nil {
			return out, err
		}
		if err := r.db.Table("shot_asset_references r").Joins("JOIN shots s ON s.id=r.shot_id").Where("s.project_id=?", k.ProjectID).Pluck("r.asset_version_id", &out.VersionIDs).Error; err != nil {
			return out, err
		}
		if err := r.db.Model(&model.ShotArtifact{}).Where("project_id=? AND resource_id<>''", k.ProjectID).Pluck("resource_id", &out.ResourceIDs).Error; err != nil {
			return out, err
		}
		out.ResourceIDs = append(out.ResourceIDs, p.CoverResourceID)
		if p.Type == model.ProjectTypeShortDrama {
			if err := r.dramaMaterialSource(&out, visit); err != nil {
				return out, err
			}
		}
	}
	if err := canvas.Select("id", "title", "payload_json").Order("id").Find(&out.Canvases).Error; err != nil {
		return out, err
	}
	if k.Standalone && len(out.Canvases) != 1 {
		return out, ErrTaskStateConflict
	}
	var ids []string
	for _, c := range out.Canvases {
		ids = append(ids, c.ID)
		scopes = append(scopes, c.ID)
	}
	if len(ids) > 0 {
		var retained []string
		if err := r.db.Table("canvas_snapshot_resources r").Joins("JOIN canvas_snapshots s ON s.id=r.snapshot_id").
			Where("s.user_id=? AND s.canvas_id IN ?", k.UserID, ids).Distinct().Pluck("r.resource_id", &retained).Error; err != nil {
			return out, err
		}
		out.ResourceIDs = append(out.ResourceIDs, retained...)
		if err := r.agentMaterialSource(k.UserID, ids, visit); err != nil {
			return out, err
		}
	}
	tasks := r.db.Model(&model.Task{}).Select("input_json,result_json").Where("user_id=? AND platform_workspace_id='' AND project_id IN ? AND (platform_product='' OR platform_product=?)", k.UserID, scopes, k.Product)
	if err := streamMaterialDocuments(tasks, visit); err != nil {
		return out, err
	}
	return out, nil
}

func streamMaterialDocuments(query *gorm.DB, visit func(string) error) error {
	rows, err := query.Rows()
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var first, second sql.NullString
		if err := rows.Scan(&first, &second); err != nil {
			return err
		}
		for _, field := range []sql.NullString{first, second} {
			if field.Valid && field.String != "" {
				if err := visit(field.String); err != nil {
					return err
				}
			}
		}
	}
	return rows.Err()
}

func (r *Repository) agentMaterialSource(user string, ids []string, visit func(string) error) error {
	runs := r.db.Model(&model.CloudAgentExecution{}).Select("id").Where("user_id=? AND canvas_id IN ?", user, ids)
	for _, q := range []*gorm.DB{
		r.db.Model(&model.CloudAgentExecution{}).Select("state_json,NULL").Where("user_id=? AND canvas_id IN ?", user, ids),
		r.db.Model(&model.CloudAgentMessageRecord{}).Select("message_json,NULL").Where("user_id=? AND run_id IN (?)", user, runs),
		r.db.Model(&model.CloudAgentEventRecord{}).Select("event_json,NULL").Where("user_id=? AND run_id IN (?)", user, runs),
		r.db.Model(&model.CloudAgentCanvasMutation{}).Select("before_json,NULL").Where("user_id=? AND canvas_id IN ?", user, ids),
	} {
		if err := streamMaterialDocuments(q, visit); err != nil {
			return err
		}
	}
	// Pi stores retained messages as JSON Lines. Inspect typed references only,
	// never transmit session text or interpret its control records.
	sessions := r.db.Model(&model.CloudAgentPiSession{}).Select("session_jsonl,NULL").Where("user_id=? AND run_id IN (?)", user, runs)
	return streamMaterialDocuments(sessions, func(raw string) error {
		for line := range strings.Lines(raw) {
			if strings.TrimSpace(line) != "" {
				if err := visit(line); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func (r *Repository) dramaMaterialSource(out *MaterialProjectSource, visit func(string) error) error {
	id := out.Project.ID
	var cast []string
	if err := r.db.Model(&model.DramaCast{}).Where("project_id=? AND asset_id<>''", id).Pluck("asset_id", &cast).Error; err != nil {
		return err
	}
	out.AssetIDs = append(out.AssetIDs, cast...)
	var finals []string
	if err := r.db.Model(&model.DramaEpisode{}).Where("project_id=? AND final_resource_id<>''", id).Pluck("final_resource_id", &finals).Error; err != nil {
		return err
	}
	out.ResourceIDs = append(out.ResourceIDs, finals...)
	var takes []model.DramaTake
	if err := r.db.Select("resource_id,asset_version_id").Where("project_id=?", id).Find(&takes).Error; err != nil {
		return err
	}
	for _, take := range takes {
		out.ResourceIDs = append(out.ResourceIDs, take.ResourceID)
		out.VersionIDs = append(out.VersionIDs, take.AssetVersionID)
	}
	var segments []model.DramaSegment
	if err := r.db.Select("video_resource_id,tail_frame_resource_id,reference_images_json").Where("project_id=?", id).Find(&segments).Error; err != nil {
		return err
	}
	for _, seg := range segments {
		out.ResourceIDs = append(out.ResourceIDs, seg.VideoResourceID, seg.TailFrameResourceID)
		if err := visit(seg.ReferenceImagesJSON); err != nil {
			return err
		}
	}
	return nil
}

// Resolve only current and explicitly pinned native versions. An unrelated
// version of the same asset is not a member of every project using that asset.
func (r *Repository) MaterialProjectAssets(user string, ids, versions []string, visit func(string) error) ([]string, error) {
	if len(ids) > 0 {
		var items []model.Asset
		if err := r.db.Select("primary_version_id,payload_json").Where("user_id=? AND id IN ?", user, ids).Find(&items).Error; err != nil {
			return nil, err
		}
		if len(items) != len(ids) {
			return nil, gorm.ErrRecordNotFound
		}
		for _, a := range items {
			if err := visit(a.PayloadJSON); err != nil {
				return nil, err
			}
			if a.PrimaryVersionID != "" {
				versions = append(versions, a.PrimaryVersionID)
			}
		}
	}
	if len(versions) == 0 {
		return nil, nil
	}
	var defs []model.AssetVersion
	if err := r.db.Table("asset_versions v").Select("v.id,v.definition_json").Joins("JOIN assets a ON a.id=v.asset_id").Where("a.user_id=? AND v.id IN ?", user, versions).Scan(&defs).Error; err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, v := range defs {
		if err := visit(v.DefinitionJSON); err != nil {
			return nil, err
		}
		seen[v.ID] = true
	}
	for _, id := range versions {
		if !seen[id] {
			return nil, gorm.ErrRecordNotFound
		}
	}
	var files []model.AssetRepresentation
	if err := r.db.Select("resource_id,metadata_json").Where("asset_version_id IN ?", versions).Find(&files).Error; err != nil {
		return nil, err
	}
	var voices []struct {
		ID               string
		SampleResourceID string
	}
	if err := r.db.Table("character_voice_bindings b").Select("v.id, v.sample_resource_id").
		Joins("LEFT JOIN voice_profiles v ON v.id=b.voice_profile_id AND v.user_id=?", user).
		Where("b.asset_version_id IN ? AND b.voice_profile_id<>''", versions).Scan(&voices).Error; err != nil {
		return nil, err
	}
	var refs []string
	for _, v := range voices {
		if v.ID == "" {
			return nil, gorm.ErrRecordNotFound
		}
		refs = append(refs, v.SampleResourceID)
	}
	for _, f := range files {
		refs = append(refs, f.ResourceID)
		if err := visit(f.MetadataJSON); err != nil {
			return nil, err
		}
	}
	return refs, nil
}
