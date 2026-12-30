package database

import (
	_ "embed"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

//go:embed material_project_sync.sql
var materialProjectSyncSQL string

func migrateMaterialProjectSync(tx *gorm.DB) error {
	if err := tx.AutoMigrate(&model.StudioMaterialProject{}); err != nil {
		return err
	}
	return tx.Exec(materialProjectSyncSQL).Error
}
