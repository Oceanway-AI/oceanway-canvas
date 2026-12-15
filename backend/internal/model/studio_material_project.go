package model

import "time"

// StudioMaterialProject is a coalescing catalog outbox, not a production job.
// Wake fences concurrent edits and expired leases. Revision only advances when
// the serialized full snapshot changes. No sessions or media bytes are stored.
type StudioMaterialProject struct {
	UserID     string    `gorm:"primaryKey;size:36"`
	Product    string    `gorm:"primaryKey;size:16"`
	ProjectID  string    `gorm:"primaryKey;size:80"`
	Standalone bool      `gorm:"not null;default:false"`
	Removed    bool      `gorm:"not null;default:false"`
	Wake       int64     `gorm:"not null;default:1"`
	Revision   int64     `gorm:"not null;default:0"`
	Delivered  int64     `gorm:"not null;default:0"`
	Snapshot   string    `gorm:"type:text;not null;default:''"`
	State      string    `gorm:"size:16;not null;default:'pending'"`
	Attempts   int       `gorm:"not null;default:0"`
	NextAt     time.Time `gorm:"not null;index:idx_material_project_due"`
}
