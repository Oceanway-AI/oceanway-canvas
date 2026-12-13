package repository

import (
	"errors"
	"strings"

	"gorm.io/gorm/clause"
	"yingce/backend/internal/model"
)

var ErrDramaCommandIntentConflict = errors.New("drama command intent conflict")
var ErrDramaCommandStateConflict = errors.New("drama command state conflict")

type DramaCommandOutcome struct {
	ProjectID  string
	State      string
	ResultJSON string
}

func (r *Repository) DramaCommand(userID, product, commandID string) (*model.DramaCommand, error) {
	var row model.DramaCommand
	err := r.db.First(&row, "user_id = ? AND product = ? AND command_id = ?", userID, product, commandID).Error
	return &row, err
}

func validDramaCommand(row model.DramaCommand) bool {
	return strings.TrimSpace(row.ID) != "" && row.UserID != "" && row.Product != "" && row.WorkspaceID != "" && row.CommandID != "" && row.Operation != "" && row.IntentHash != "" && row.State == model.DramaCommandAdmitting
}

func sameDramaCommand(a, b *model.DramaCommand) bool {
	return a.UserID == b.UserID && a.Product == b.Product && a.CommandID == b.CommandID && a.WorkspaceID == b.WorkspaceID && a.Operation == b.Operation && a.TargetID == b.TargetID && a.IntentHash == b.IntentHash
}

func completedDramaCommand(state string) bool {
	return state == model.DramaCommandAccepted || state == model.DramaCommandApplied || state == model.DramaCommandRejected
}

// Called inside the business transaction. ON CONFLICT waits for a concurrent
// admission; the following row lock then observes that command's committed result.
func (r *Repository) lockDramaCommand(intent model.DramaCommand) (*model.DramaCommand, bool, error) {
	if !validDramaCommand(intent) {
		return nil, false, ErrDramaCommandIntentConflict
	}
	if err := r.db.Clauses(clause.OnConflict{DoNothing: true}).Create(&intent).Error; err != nil {
		return nil, false, err
	}
	var row model.DramaCommand
	err := r.db.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, "user_id = ? AND product = ? AND command_id = ?", intent.UserID, intent.Product, intent.CommandID).Error
	if err != nil {
		return nil, false, err
	}
	if !sameDramaCommand(&row, &intent) {
		return nil, false, ErrDramaCommandIntentConflict
	}
	if !completedDramaCommand(row.State) && row.State != model.DramaCommandAdmitting {
		return nil, false, ErrDramaCommandStateConflict
	}
	return &row, completedDramaCommand(row.State), nil
}

// BeginDramaCommand is for an external admission such as EXB issuance. A crash
// leaves admitting; retry must continue the original authority, never a new one.
func (r *Repository) BeginDramaCommand(intent model.DramaCommand) (row *model.DramaCommand, replayed bool, err error) {
	err = r.Transaction(func(repo *Repository) error {
		var e error
		row, replayed, e = repo.lockDramaCommand(intent)
		return e
	})
	return
}

// PrepareDramaCommand persists an external admission checkpoint and its domain
// intent under the same command lock. A durable rejection wins before any caller
// may issue external authority; admitting remains recoverable after that point.
func (r *Repository) PrepareDramaCommand(intent model.DramaCommand, fn func(*Repository) error) (row *model.DramaCommand, replayed bool, err error) {
	err = r.Transaction(func(repo *Repository) error {
		var e error
		row, replayed, e = repo.lockDramaCommand(intent)
		if e != nil || replayed {
			return e
		}
		return fn(repo)
	})
	return
}

func (r *Repository) finishDramaCommand(row *model.DramaCommand, result DramaCommandOutcome) error {
	if !completedDramaCommand(result.State) || result.ResultJSON == "" {
		return ErrDramaCommandStateConflict
	}
	update := r.db.Model(&model.DramaCommand{}).
		Where("id = ? AND user_id = ? AND product = ? AND intent_hash = ? AND state = ?", row.ID, row.UserID, row.Product, row.IntentHash, model.DramaCommandAdmitting).
		Updates(map[string]any{"project_id": result.ProjectID, "state": result.State, "result_json": result.ResultJSON})
	if update.Error != nil {
		return update.Error
	}
	if update.RowsAffected != 1 {
		return ErrDramaCommandStateConflict
	}
	row.ProjectID, row.State, row.ResultJSON = result.ProjectID, result.State, result.ResultJSON
	return nil
}

// ApplyDramaCommand commits the original mutation and receipt together. A lost
// response can be replayed without running fn again, including its validation.
func (r *Repository) ApplyDramaCommand(intent model.DramaCommand, fn func(*Repository) (DramaCommandOutcome, error)) (row *model.DramaCommand, replayed bool, err error) {
	err = r.Transaction(func(repo *Repository) error {
		var e error
		row, replayed, e = repo.lockDramaCommand(intent)
		if e != nil || replayed {
			return e
		}
		result, e := fn(repo)
		if e != nil {
			return e
		}
		return repo.finishDramaCommand(row, result)
	})
	return
}

func (r *Repository) CompleteDramaCommand(intent model.DramaCommand, result DramaCommandOutcome) (*model.DramaCommand, bool, error) {
	return r.ApplyDramaCommand(intent, func(*Repository) (DramaCommandOutcome, error) { return result, nil })
}

// Position and owner validation share the transaction with the command receipt.
func (r *Repository) CreateDramaCommandCast(owner string, cast *model.DramaCast) error {
	return r.Transaction(func(repo *Repository) error {
		var production model.DramaProduction
		if err := repo.db.Clauses(clause.Locking{Strength: "UPDATE"}).Select("project_id").First(&production, "project_id = ? AND user_id = ?", cast.ProjectID, owner).Error; err != nil {
			return err
		}
		var project model.Project
		if err := repo.db.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").First(&project, "id = ? AND user_id = ?", cast.ProjectID, owner).Error; err != nil {
			return err
		}
		var maximum int
		if err := repo.db.Model(&model.DramaCast{}).Select("COALESCE(MAX(position), -1)").Where("project_id = ? AND parent_id = ''", cast.ProjectID).Scan(&maximum).Error; err != nil {
			return err
		}
		cast.Position = maximum + 1
		rows := []model.DramaCast{*cast}
		if err := repo.CreateDramaCasts(rows); err != nil {
			return err
		}
		*cast = rows[0]
		return nil
	})
}
