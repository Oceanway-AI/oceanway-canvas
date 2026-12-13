package model

import "time"

// DramaCommand records a business action, not a second model execution queue.
// IntentHash covers the immutable input. Neither credentials nor raw requests
// belong in this row; ResultJSON contains only the domain receipt.
type DramaCommand struct {
	ID          string `gorm:"primaryKey;size:64"`
	UserID      string `gorm:"not null;size:36;uniqueIndex:idx_drama_command_actor,priority:1"`
	Product     string `gorm:"not null;size:80;uniqueIndex:idx_drama_command_actor,priority:2"`
	CommandID   string `gorm:"not null;size:128;uniqueIndex:idx_drama_command_actor,priority:3"`
	WorkspaceID string `gorm:"not null;size:128"`
	Operation   string `gorm:"not null;size:80"`
	TargetID    string `gorm:"not null;size:128"`
	ProjectID   string `gorm:"size:36;index"`
	IntentHash  string `gorm:"not null;size:64"`
	State       string `gorm:"not null;size:24"`
	ResultJSON  string `gorm:"type:text;not null;default:''"`
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

const (
	DramaCommandAdmitting = "admitting"
	DramaCommandAccepted  = "accepted"
	DramaCommandApplied   = "applied"
	DramaCommandRejected  = "rejected"
)
