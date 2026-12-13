package model

import "time"

// Handoff is durable intent. EntryTicket contains only the expiring ability to
// resolve it with the same current user, never a stored login credential.
type SuiteHandoff struct {
	ID           string    `json:"id" gorm:"size:80;primaryKey"`
	Environment  string    `json:"environment" gorm:"size:80;not null;uniqueIndex:idx_suite_handoff_command,priority:1"`
	FromProduct  string    `json:"fromProduct" gorm:"size:16;not null;uniqueIndex:idx_suite_handoff_command,priority:2"`
	ToProduct    string    `json:"toProduct" gorm:"size:16;not null"`
	UserID       string    `json:"actorId" gorm:"size:36;not null;uniqueIndex:idx_suite_handoff_command,priority:3"`
	WorkspaceID  string    `json:"workspaceId" gorm:"size:80;not null"`
	ProjectID    string    `json:"projectId" gorm:"size:36;not null"`
	CommandID    string    `json:"commandId" gorm:"size:128;not null;uniqueIndex:idx_suite_handoff_command,priority:4"`
	IntentDigest string    `json:"intentDigest" gorm:"size:64;not null"`
	TargetJSON   string    `json:"targetJson" gorm:"type:text;not null"`
	BaselineJSON string    `json:"baselineJson" gorm:"type:text;not null"`
	SourceURL    string    `json:"sourceUrl" gorm:"type:text;not null"`
	CreatedAt    time.Time `json:"createdAt"`
}
type SuiteEntryTicket struct {
	Hash        string     `json:"-" gorm:"size:64;primaryKey"`
	HandoffID   string     `json:"-" gorm:"size:80;not null;index"`
	Environment string     `json:"-" gorm:"size:80;not null"`
	UserID      string     `json:"-" gorm:"size:36;not null"`
	Audience    string     `json:"-" gorm:"size:16;not null"`
	ExpiresAt   time.Time  `json:"-" gorm:"not null;index"`
	ResolvedAt  *time.Time `json:"-"`
}

// The original CanvasProject remains the editable document. This row owns only
// the main-view identity; source projection and candidates never overwrite it.
type SuiteCanvasBinding struct {
	Environment  string    `json:"-" gorm:"size:80;primaryKey"`
	OwnerProduct string    `json:"ownerProduct" gorm:"size:16;primaryKey"`
	WorkspaceID  string    `json:"workspaceId" gorm:"size:80;primaryKey"`
	ProjectID    string    `json:"projectId" gorm:"size:36;primaryKey"`
	ViewRole     string    `json:"viewRole" gorm:"size:16;primaryKey"`
	UserID       string    `json:"-" gorm:"size:36;not null;index"`
	CanvasID     string    `json:"canvasId" gorm:"size:80;not null;uniqueIndex"`
	CreatedAt    time.Time `json:"createdAt"`
}

// SuiteAdoption is immutable successful source-domain history and a command
// receipt. Pending external bindings never appear here.
type SuiteAdoption struct {
	ID               string    `json:"id" gorm:"primaryKey;size:36"`
	Environment      string    `json:"-" gorm:"size:80;not null;uniqueIndex:idx_suite_adoption_command,priority:1"`
	Product          string    `json:"product" gorm:"size:16;not null"`
	UserID           string    `json:"-" gorm:"size:36;not null;uniqueIndex:idx_suite_adoption_command,priority:2;index"`
	WorkspaceID      string    `json:"workspaceId" gorm:"size:80;not null"`
	ProjectID        string    `json:"projectId" gorm:"size:36;not null;uniqueIndex:idx_suite_adoption_command,priority:3;index"`
	CommandID        string    `json:"commandId" gorm:"size:128;not null;uniqueIndex:idx_suite_adoption_command,priority:4"`
	PayloadDigest    string    `json:"-" gorm:"size:64;not null"`
	CandidateID      string    `json:"candidateId" gorm:"size:80;not null"`
	CandidateVersion int64     `json:"candidateVersion" gorm:"not null"`
	TargetJSON       string    `json:"-" gorm:"type:text;not null"`
	SourceRevision   int64     `json:"sourceRevision" gorm:"not null"`
	SlotRevision     int64     `json:"slotRevision" gorm:"not null"`
	ResourceID       string    `json:"resourceId" gorm:"size:36;not null;index"`
	BindingID        string    `json:"-" gorm:"size:128;not null"`
	AssetID          string    `json:"assetId" gorm:"size:128;not null"`
	VersionID        string    `json:"versionId" gorm:"size:128;not null"`
	FileID           string    `json:"fileId" gorm:"size:128;not null"`
	SHA256           string    `json:"sha256" gorm:"size:64;not null"`
	CreatedAt        time.Time `json:"createdAt"`
}
