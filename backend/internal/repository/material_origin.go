package repository

import (
	"errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"yingce/backend/internal/model"
)

// Task.ProjectID is either a work ID or a canvas ID. Lock the actual rows up to
// registration, including the free -> attached transition. Never infer by title.
func (r *Repository) LockMaterialOrigin(user, id string) (*model.Project, *model.CanvasProject, error) {
	var c model.CanvasProject
	err := r.db.Clauses(clause.Locking{Strength: "SHARE"}).Select("id", "user_id", "project_id", "platform_workspace_id").Where("user_id=? AND id=?", user, id).Take(&c).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, err
	}
	var p model.Project
	ids := []string{id}
	if c.ProjectID != "" {
		ids = append(ids, c.ProjectID)
	}
	var matches []model.Project
	if err := r.db.Clauses(clause.Locking{Strength: "SHARE"}).Select("id", "user_id", "type", "home_site", "platform_workspace_id", "status").Where("user_id=? AND id IN ?", user, ids).Find(&matches).Error; err != nil {
		return nil, nil, err
	}
	if len(matches) > 1 || (len(matches) == 1 && c.ID != "" && matches[0].ID == c.ID) {
		return nil, nil, ErrTaskStateConflict
	}
	if len(matches) == 1 {
		p = matches[0]
	}
	if p.ID == "" && (c.ID == "" || c.ProjectID != "") {
		return nil, nil, gorm.ErrRecordNotFound
	}
	return &p, &c, nil
}
