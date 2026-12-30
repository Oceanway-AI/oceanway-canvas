package repository

import (
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"yingce/backend/internal/model"
)

var ErrProjectMainCanvasProtected = errors.New("项目主画布不能单独删除或移出项目")
var ErrCanvasProjectOwnership = errors.New("画布已属于其他项目，请先在原项目解除关联")

func (r *Repository) assignWorkspaceCanvas(userID, canvasID, projectID string) error {
	return r.Transaction(func(repo *Repository) error {
		if _, err := repo.ProjectForUser(userID, projectID); err != nil {
			return err
		}
		if err := repo.LockCanvasMutation(userID, canvasID); err != nil {
			return err
		}
		document, err := repo.CanvasProjectForUser(userID, canvasID)
		if err != nil {
			return err
		}
		if document.ProjectID == projectID {
			return nil
		}
		if document.ProjectID != "" {
			return ErrCanvasProjectOwnership
		}
		var payload map[string]any
		if err := json.Unmarshal([]byte(document.PayloadJSON), &payload); err != nil {
			return err
		}
		if payload == nil {
			return errors.New("画布文档无效")
		}
		now := time.Now().UTC()
		payload["projectId"], payload["updatedAt"] = projectID, now
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		return repo.db.Model(&model.CanvasProject{}).Where("id = ? AND user_id = ?", canvasID, userID).
			Updates(map[string]any{"project_id": projectID, "payload_json": string(raw), "revision": gorm.Expr("revision + 1"), "updated_at": now}).Error
	})
}

// WorkspaceProjects reads the real project aggregate. Standalone canvases are
// intentionally absent: they keep their own library and editing lifecycle.
func (r *Repository) WorkspaceProjects(userID, site, projectType, query, afterID string, afterTime time.Time, limit int) ([]model.Project, error) {
	rows := make([]model.Project, 0)
	db := r.personalProjects(userID)
	if projectType != "" {
		db = db.Where("type = ?", projectType)
	}
	if site != "all" {
		db = db.Where("home_site = ?", site)
	}
	if query != "" {
		db = db.Where("POSITION(LOWER(?) IN LOWER(name)) > 0", query)
	}
	if afterID != "" {
		db = db.Where("updated_at < ? OR (updated_at = ? AND id < ?)", afterTime, afterTime, afterID)
	}
	err := db.Order("updated_at DESC, id DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

// LockProjectForUser serializes explicit main-canvas creation across API workers.
// Callers use the same transaction for the canvas and the project pointer.
func (r *Repository) LockProjectForUser(userID, id string) (*model.Project, error) {
	var project model.Project
	err := r.personalProjects(userID).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).First(&project).Error
	return &project, err
}

func (r *Repository) SetProjectMainCanvas(userID, projectID, canvasID string) error {
	return r.db.Model(&model.Project{}).Where("id = ? AND user_id = ?", projectID, userID).
		Updates(map[string]any{"main_canvas_id": canvasID, "revision": clause.Expr{SQL: "revision + 1"}, "updated_at": time.Now().UTC()}).Error
}

func (r *Repository) LockReferenceAsset(userID, id string) (*model.Asset, error) {
	var asset model.Asset
	if err := r.db.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND user_id = ?", id, userID).First(&asset).Error; err != nil {
		return nil, err
	}
	return &asset, nil
}

func (r *Repository) LockProjectCanvasDocuments(userID, projectID string) ([]model.CanvasProject, error) {
	var rows []model.CanvasProject
	err := r.db.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id", "title", "payload_json").Where("project_id = ? AND user_id = ? AND platform_workspace_id = ''", projectID, userID).Order("id").Find(&rows).Error
	return rows, err
}
