package database

import (
	"encoding/json"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

// Retired project pauses become ordinary manual waiting. This data-only change
// never creates jobs, re-enables a queue, or alters existing assets and results.
func migrateDramaStepExecution(tx *gorm.DB) error {
	var rows []model.DramaProduction
	if err := tx.Where("status = ?", "paused").Find(&rows).Error; err != nil {
		return err
	}
	for _, row := range rows {
		settings := map[string]json.RawMessage{}
		if err := json.Unmarshal([]byte(row.SettingsJSON), &settings); err != nil {
			return err
		}
		settings["mediaMode"], settings["reviewMode"] = json.RawMessage(`"manual"`), json.RawMessage(`"auto"`)
		delete(settings, "autoEpisodeIds")
		encoded, err := json.Marshal(settings)
		if err != nil {
			return err
		}
		reason := row.PauseReason
		if reason == "local_edit" {
			reason = ""
		}
		if err := tx.Model(&model.DramaProduction{}).Where("project_id = ?", row.ProjectID).Updates(map[string]any{
			"status": model.DramaStatusWaiting, "settings_json": string(encoded), "pause_reason": reason, "revision": gorm.Expr("revision + 1"),
		}).Error; err != nil {
			return err
		}
	}
	return nil
}
