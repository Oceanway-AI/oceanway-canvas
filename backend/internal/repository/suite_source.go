package repository

import (
	"database/sql"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

type SuiteSourceRows struct {
	Episodes  []model.DramaEpisode
	Shots     []model.DramaShot
	Commerce  *model.EcommerceProject
	Truncated bool
}

func (r *Repository) SuiteSourceSnapshot(user, product, project string) (SuiteSourceRows, error) {
	var out SuiteSourceRows
	err := r.db.Transaction(func(tx *gorm.DB) error {
		switch product {
		case "drama":
			var p model.Project
			if err := tx.Where("id = ? AND user_id = ? AND type = ?", project, user, model.ProjectTypeShortDrama).First(&p).Error; err != nil {
				return err
			}
			if err := tx.Where("project_id = ?", project).Order("number, id").Find(&out.Episodes).Error; err != nil {
				return err
			}
			if err := tx.Table("drama_shots AS s").Select("s.*").Joins("JOIN drama_episodes AS e ON e.id = s.episode_id AND e.project_id = s.project_id").Where("s.project_id = ?", project).Order("e.number, s.position, s.id").Limit(101).Scan(&out.Shots).Error; err != nil {
				return err
			}
			if len(out.Shots) > 100 {
				out.Truncated = true
				out.Shots = out.Shots[:100]
			}
		case "commerce":
			var err error
			out.Commerce, err = New(tx).EcommerceProject(user, project)
			return err
		default:
			return gorm.ErrRecordNotFound
		}
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	return out, err
}
