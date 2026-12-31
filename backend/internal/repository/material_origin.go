package repository

import (
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"yingce/backend/internal/model"
)

// Match reference removal and canvas detachment: lock the work before the
// canvas. The first read of the canvas only locates a potential parent. The
// locked canvas must still match it before registration can proceed.
func (r *Repository) LockMaterialOrigin(user, id string) (*model.Project, *model.CanvasProject, error) {
	parent := r.db.Model(&model.CanvasProject{}).Select("project_id").
		Where("user_id = ? AND id = ? AND project_id <> ''", user, id)
	var matches []model.Project
	if err := r.db.Clauses(clause.Locking{Strength: "SHARE"}).
		Select("id", "user_id", "type", "home_site", "platform_workspace_id", "status").
		Where("user_id = ? AND (id = ? OR id = (?))", user, id, parent).
		Order("id").Find(&matches).Error; err != nil {
		return nil, nil, err
	}
	if len(matches) > 1 {
		return nil, nil, ErrTaskStateConflict
	}
	var p model.Project
	if len(matches) == 1 {
		p = matches[0]
	}
	var c model.CanvasProject
	err := r.db.Clauses(clause.Locking{Strength: "SHARE"}).
		Select("id", "user_id", "project_id", "platform_workspace_id").
		Where("user_id = ? AND id = ?", user, id).Take(&c).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, err
	}
	if c.ID == "" {
		if p.ID == "" || p.ID != id {
			return nil, nil, gorm.ErrRecordNotFound
		}
	} else if p.ID == c.ID || c.ProjectID != p.ID {
		// Ambiguous IDs or changed ownership must not fall back to another work.
		return nil, nil, ErrTaskStateConflict
	}
	return &p, &c, nil
}
