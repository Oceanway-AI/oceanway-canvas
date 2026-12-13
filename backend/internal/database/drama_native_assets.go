package database

import (
	"fmt"

	"gorm.io/gorm"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"
)

// Upgrade definitions and every historical output without dispatching work,
// changing cast/appearance IDs, or replacing any resource/task/history row.
func migrateDramaNativeAssets(tx *gorm.DB) error {
	if err := tx.AutoMigrate(&model.DramaCast{}, &model.DramaTake{}); err != nil {
		return err
	}
	var casts []model.DramaCast
	if err := tx.Where("asset_id IS NULL OR asset_id = ''").Order("project_id, id").Find(&casts).Error; err != nil {
		return err
	}
	for _, cast := range casts {
		var project model.Project
		if err := tx.First(&project, "id = ?", cast.ProjectID).Error; err != nil {
			return fmt.Errorf("film asset project: %w", err)
		}
		var takes []model.DramaTake
		if err := tx.Where("project_id = ? AND owner_id = ? AND kind = ?", cast.ProjectID, cast.ID, "cast").Order("version, created_at, id").Find(&takes).Error; err != nil {
			return err
		}
		bundle, err := assets.BuildDramaAsset(cast, project.UserID, takes)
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
		for takeID, versionID := range bundle.TakeVersions {
			if err := tx.Model(&model.DramaTake{}).Where("id = ?", takeID).UpdateColumn("asset_version_id", versionID).Error; err != nil {
				return err
			}
		}
		if err := tx.Model(&model.DramaCast{}).Where("id = ?", cast.ID).UpdateColumn("asset_id", bundle.Asset.ID).Error; err != nil {
			return err
		}
	}
	return nil
}
