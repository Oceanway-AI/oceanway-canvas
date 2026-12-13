package model

import "time"

// Each version is immutable. Received rows exist only after explicit delivery
// to the source product. Credentials and signed media URLs are never stored.
type SuiteCandidate struct {
	Environment   string    `json:"-" gorm:"size:80;primaryKey;uniqueIndex:idx_suite_candidate_command,priority:1"`
	ID            string    `json:"id" gorm:"size:80;primaryKey"`
	Version       int64     `json:"version" gorm:"primaryKey"`
	UserID        string    `json:"-" gorm:"size:36;not null;index;uniqueIndex:idx_suite_candidate_command,priority:2"`
	WorkspaceID   string    `json:"workspaceId" gorm:"size:80;not null"`
	OwnerProduct  string    `json:"ownerProduct" gorm:"size:16;not null"`
	ProjectID     string    `json:"projectId" gorm:"size:36;not null;index"`
	CanvasID      string    `json:"canvasId" gorm:"size:80;not null;index"`
	CommandID     string    `json:"commandId" gorm:"size:128;not null;uniqueIndex:idx_suite_candidate_command,priority:3"`
	PayloadDigest string    `json:"digest" gorm:"size:64;not null"`
	PayloadJSON   string    `json:"-" gorm:"type:text;not null"`
	ResourceID    string    `json:"resourceId" gorm:"size:36;not null;index"`
	Received      bool      `json:"-" gorm:"not null"`
	CreatedAt     time.Time `json:"createdAt"`
}
type SuiteOutbox struct {
	Environment      string    `json:"-" gorm:"size:80;primaryKey;uniqueIndex:idx_suite_outbox_version,priority:1"`
	ID               string    `json:"eventId" gorm:"size:80;primaryKey"`
	UserID           string    `json:"-" gorm:"size:36;not null;index"`
	Destination      string    `json:"destination" gorm:"size:16;not null"`
	CandidateID      string    `json:"candidateId" gorm:"size:80;not null;uniqueIndex:idx_suite_outbox_version,priority:2"`
	CandidateVersion int64     `json:"candidateVersion" gorm:"not null;uniqueIndex:idx_suite_outbox_version,priority:3"`
	PayloadDigest    string    `json:"digest" gorm:"size:64;not null"`
	State            string    `json:"state" gorm:"size:32;not null;index"`
	LastReason       string    `json:"reason,omitempty" gorm:"size:80"`
	NextCheckAt      time.Time `json:"-" gorm:"index"`
	CreatedAt        time.Time `json:"createdAt"`
	UpdatedAt        time.Time `json:"updatedAt"`
}
type SuiteInbox struct {
	Environment      string    `json:"-" gorm:"size:80;primaryKey"`
	Sender           string    `json:"-" gorm:"size:16;primaryKey"`
	Destination      string    `json:"-" gorm:"size:16;not null"`
	EventID          string    `json:"eventId" gorm:"size:80;primaryKey"`
	UserID           string    `json:"-" gorm:"size:36;not null"`
	CandidateID      string    `json:"-" gorm:"size:80;not null"`
	CandidateVersion int64     `json:"-" gorm:"not null"`
	PayloadDigest    string    `json:"digest" gorm:"size:64;not null"`
	AcceptedAt       time.Time `json:"acceptedAt"`
}
