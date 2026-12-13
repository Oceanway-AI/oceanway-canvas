package repository

import (
	"errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"yingce/backend/internal/model"
)

var ErrSuiteSlotConflict = errors.New("suite slot revision changed")

func (r *Repository) SetSuiteCommerceProduct(project *model.EcommerceProject, target string) error {
	err := r.Transaction(func(tx *Repository) error {
		if _, err := tx.LockProjectForUser(project.UserID, project.ID); err != nil {
			return err
		}
		result := tx.db.Model(&model.EcommerceProject{}).Where("id = ? AND user_id = ? AND revision = ? AND target_product_id = ''", project.ID, project.UserID, project.Revision).Updates(map[string]any{"target_product_id": target, "revision": project.Revision + 1})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrSuiteSlotConflict
		}
		return tx.BumpProjectRevision(project.ID)
	})
	if err != nil {
		return err
	}
	project.TargetProductID = target
	project.Revision++
	return nil
}

type SuiteSlotRows struct {
	Episode  *model.DramaEpisode
	Shot     *model.DramaShot
	Commerce *model.EcommerceProject
}

// The callback owns policy. These reads use the same source row locks as the
// original editors, so a slot commit cannot race a draft replacement or edit.
func (r *Repository) WithSuiteSlotRows(user, product, project, episode, shot string, fn func(*Repository, SuiteSlotRows) error) error {
	return r.Transaction(func(tx *Repository) error {
		rows := SuiteSlotRows{}
		switch product {
		case "drama":
			var production model.DramaProduction
			if err := tx.db.Clauses(clause.Locking{Strength: "UPDATE"}).Where("project_id = ? AND user_id = ?", project, user).First(&production).Error; err != nil {
				return err
			}
			var source model.Project
			if err := tx.db.Clauses(clause.Locking{Strength: "SHARE"}).Where("id = ? AND user_id = ? AND type = ?", project, user, model.ProjectTypeShortDrama).First(&source).Error; err != nil {
				return err
			}
			rows.Episode = &model.DramaEpisode{}
			rows.Shot = &model.DramaShot{}
			if err := tx.db.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND project_id = ?", episode, project).First(rows.Episode).Error; err != nil {
				return err
			}
			if err := tx.db.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND project_id = ? AND episode_id = ?", shot, project, episode).First(rows.Shot).Error; err != nil {
				return err
			}
		case "commerce":
			var err error
			rows.Commerce, err = lockEcommerceProject(tx.db, user, project)
			if err != nil {
				return err
			}
		default:
			return gorm.ErrRecordNotFound
		}
		return fn(tx, rows)
	})
}

func (r *Repository) SuiteAdoptionCommand(env, user, project, command string) (*model.SuiteAdoption, error) {
	var row model.SuiteAdoption
	err := r.db.Where("environment = ? AND user_id = ? AND project_id = ? AND command_id = ?", env, user, project, command).First(&row).Error
	return &row, err
}
func (r *Repository) CreateSuiteAdoption(row *model.SuiteAdoption) error {
	return r.db.Create(row).Error
}
func (r *Repository) SuiteAdoptionForUser(user, id string) (*model.SuiteAdoption, error) {
	var row model.SuiteAdoption
	err := r.db.Where("user_id = ? AND id = ?", user, id).First(&row).Error
	return &row, err
}
func (r *Repository) SetSuiteDramaStill(shot *model.DramaShot, adoption string) error {
	result := r.db.Model(&model.DramaShot{}).Where("id = ? AND project_id = ? AND episode_id = ? AND still_revision = ?", shot.ID, shot.ProjectID, shot.EpisodeID, shot.StillRevision).Updates(map[string]any{"still_revision": shot.StillRevision + 1, "still_adoption_id": adoption})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrSuiteSlotConflict
	}
	return nil
}
func (r *Repository) SetSuiteCommerceMainImage(project *model.EcommerceProject, adoption string) error {
	return r.Transaction(func(tx *Repository) error {
		if _, err := tx.LockProjectForUser(project.UserID, project.ID); err != nil {
			return err
		}
		result := tx.db.Model(&model.EcommerceProject{}).Where("id = ? AND user_id = ? AND revision = ? AND main_image_revision = ?", project.ID, project.UserID, project.Revision, project.MainImageRevision).Updates(map[string]any{"revision": project.Revision + 1, "main_image_revision": project.MainImageRevision + 1, "main_image_adoption_id": adoption})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrSuiteSlotConflict
		}
		return tx.BumpProjectRevision(project.ID)
	})
}

// Lock ready media alongside the source transaction. Existing cleanup locks the
// same resource before inspecting references, so history becomes visible first.
func (r *Repository) SuiteMaterialForUpdate(user, id string) (*model.Resource, *model.StudioMaterialReference, error) {
	var resource model.Resource
	var ref model.StudioMaterialReference
	if err := r.db.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND user_id = ?", id, user).First(&resource).Error; err != nil {
		return nil, nil, err
	}
	if err := r.db.Where("resource_id = ? AND user_id = ?", id, user).First(&ref).Error; err != nil {
		return nil, nil, err
	}
	return &resource, &ref, nil
}
