package model

import "time"

// StudioRecreation holds user-owned work and immutable command inputs. Media
// stay in the material library; no session or access URL belongs in this row.
type StudioRecreation struct {
	UserID    string `gorm:"primaryKey;size:80"`
	Kind      string `gorm:"primaryKey;size:24"`
	Key       string `gorm:"primaryKey;size:128"`
	Intent    string `gorm:"type:text;not null;default:''"`
	Payload   string `gorm:"type:text;not null"`
	Revision  int64  `gorm:"not null;default:1"`
	CreatedAt time.Time
	UpdatedAt time.Time
}
