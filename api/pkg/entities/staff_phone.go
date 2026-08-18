package entities

import (
	"time"

	"github.com/google/uuid"
)

// StaffPhone links a hospital staff member's phone number to a hospital.
// Only numbers recorded here are allowed to trigger real referral dispatches
// via the inbound SMS flow.
type StaffPhone struct {
	ID          uuid.UUID `json:"id"           gorm:"primaryKey;type:uuid;"`
	PhoneNumber string    `json:"phone_number" gorm:"uniqueIndex;not null"` // E.164 format, e.g. +918252134851
	HospitalID  uuid.UUID `json:"hospital_id"  gorm:"type:uuid;not null;index"`
	UserID      UserID    `json:"user_id"      gorm:"index"` // Setu user account of the staff member (optional)
	Verified    bool      `json:"verified"     gorm:"default:false"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}
