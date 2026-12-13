package app

import (
	"context"
	"encoding/json"
	"errors"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type dramaCommandRejection struct {
	Status  int            `json:"status"`
	Reason  ErrorReason    `json:"reason"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
}

func readDramaCommandRejection(row *model.DramaCommand) error {
	if row.State != model.DramaCommandRejected {
		return nil
	}
	var rejected dramaCommandRejection
	if json.Unmarshal([]byte(row.ResultJSON), &rejected) != nil || rejected.Status < 400 || rejected.Status >= 500 {
		return NewAppError(500, "操作拒绝回执无法读取")
	}
	err := NewAppError(rejected.Status, rejected.Message)
	err.Reason = rejected.Reason
	err.Details = map[string]any{"commandId": row.CommandID, "operation": row.Operation, "commandState": model.DramaCommandRejected, "admitted": false}
	for key, value := range dramaCommandRejectionDetails(rejected.Details) {
		err.Details[key] = value
	}
	return err
}

// Only machine-readable conflict and confirmation metadata may survive replay.
// Never retain arbitrary request bodies, provider responses or credentials.
func dramaCommandRejectionDetails(details map[string]any) map[string]any {
	result := map[string]any{}
	for _, key := range []string{"confirmText", "objectType", "objectId", "expectedRevision", "currentRevision", "expectedSegmentId", "currentSegmentId", "reloadPath"} {
		if value, ok := details[key]; ok {
			switch value.(type) {
			case string, int, int64, float64:
				result[key] = value
			}
		}
	}
	return result
}

func (s *Service) lookupDramaCommandIntent(ctx context.Context, intent model.DramaCommand) (*model.DramaCommand, bool, error) {
	row, err := s.repo.WithContext(ctx).DramaCommand(intent.UserID, intent.Product, intent.CommandID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if row.IntentHash != intent.IntentHash || row.WorkspaceID != intent.WorkspaceID {
		return nil, false, dramaCommandError(repository.ErrDramaCommandIntentConflict)
	}
	return row, row.State == model.DramaCommandApplied || row.State == model.DramaCommandAccepted || row.State == model.DramaCommandRejected, nil
}

// Persist only a deterministic rejection after preparation, never an unknown commit.
// The unique-command transaction may instead return a concurrently accepted winner.
func (s *Service) settleDramaCommandRejection(ctx context.Context, intent model.DramaCommand, cause error) (*model.DramaCommand, bool, error) {
	var failure *AppError
	if !errors.As(cause, &failure) || failure.Status < 400 || failure.Status >= 500 || failure.Retryable {
		return nil, false, cause
	}
	raw, _ := json.Marshal(dramaCommandRejection{Status: failure.Status, Reason: failure.Reason, Message: failure.Message, Details: dramaCommandRejectionDetails(failure.Details)})
	row, replayed, err := s.repo.WithContext(ctx).CompleteDramaCommand(intent, repository.DramaCommandOutcome{ProjectID: intent.ProjectID, State: model.DramaCommandRejected, ResultJSON: string(raw)})
	if err != nil {
		return nil, false, WrapAppError(503, "操作结果尚未确认，请核对原命令", err)
	}
	return row, replayed, nil
}
