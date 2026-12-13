package repository

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/database"
	"yingce/backend/internal/model"
)

const platformProductSetting = "platform_instance_product"

// BindPlatformProduct pins each database schema to its original product before
// workers or user requests can read persisted authorizations and project data.
func (r *Repository) BindPlatformProduct(product string) error {
	switch product {
	case "studio", "drama", "commerce":
	default:
		return errors.New("invalid Platform instance product")
	}
	return r.db.Transaction(func(tx *gorm.DB) error {
		// A schema-qualified key also serializes concurrent first starts.
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext(current_schema()), hashtext(?))", platformProductSetting).Error; err != nil {
			return err
		}
		var setting model.SystemSetting
		err := tx.First(&setting, "key = ?", platformProductSetting).Error
		if err == nil {
			var saved string
			if json.Unmarshal([]byte(setting.ValueJSON), &saved) != nil || saved != product {
				return errors.New("Platform product does not match this database schema")
			}
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		// Existing unbound schemas predate multi-product configuration and belong
		// to Studio. Other products may initialize only a fresh creative schema.
		if product != "studio" {
			inventory, err := database.StudioDataInventory(tx)
			if err != nil {
				return err
			}
			if len(inventory.UnknownTables) != 0 {
				return errors.New("a new product requires a separate creative schema")
			}
			for _, table := range inventory.Tables {
				// Fresh schema migrations populate these shared catalog defaults.
				switch table.Name {
				case "schema_migrations", "skill_curation_settings", "skill_curation_roots":
					continue
				}
				if table.Rows != 0 {
					return fmt.Errorf("existing %s data belongs to the original Studio instance", table.Name)
				}
			}
		}
		encoded, err := json.Marshal(product)
		if err != nil {
			return err
		}
		now := time.Now()
		return tx.Create(&model.SystemSetting{Key: platformProductSetting, ValueJSON: string(encoded), CreatedAt: now, UpdatedAt: now}).Error
	})
}
