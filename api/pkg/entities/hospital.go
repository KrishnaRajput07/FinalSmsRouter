package entities

import (
	"time"

	"github.com/google/uuid"
)

// CapacityState is the availability status of a clinical unit
type CapacityState string

const (
	// CapacityStateAvailable means beds / equipment are available
	CapacityStateAvailable CapacityState = "AVAILABLE"
	// CapacityStateLimited means capacity is low but not zero
	CapacityStateLimited CapacityState = "LIMITED"
	// CapacityStateUnavailable means no capacity exists right now
	CapacityStateUnavailable CapacityState = "UNAVAILABLE"
)

// Hospital represents a healthcare facility in the Setu network
type Hospital struct {
	ID            uuid.UUID `json:"id"             gorm:"primaryKey;type:uuid;"`
	Name          string    `json:"name"           gorm:"not null"`
	ContactNumber string    `json:"contact_number" gorm:"not null"`     // public dial-in number
	AddressLine   string    `json:"address_line"   gorm:"not null"`
	Pincode       string    `json:"pincode"        gorm:"not null;index"` // 6-digit India PIN
	Latitude      float64   `json:"latitude"       gorm:"not null"`
	Longitude     float64   `json:"longitude"      gorm:"not null"`
	Active        bool      `json:"active"         gorm:"not null;default:true"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`

	// CapacityUnits is populated by the matching engine, not stored as a nested column
	CapacityUnits []CapacityUnit `json:"capacity_units,omitempty" gorm:"foreignKey:HospitalID"`
}

// CapacityUnit tracks availability of a specific clinical capability at a Hospital
type CapacityUnit struct {
	ID              uuid.UUID     `json:"id"               gorm:"primaryKey;type:uuid;"`
	HospitalID      uuid.UUID     `json:"hospital_id"      gorm:"type:uuid;not null;index"`
	RequirementCode string        `json:"requirement_code" gorm:"not null;index"` // ICU, VENT, CT, MRI …
	State           CapacityState `json:"state"            gorm:"not null;index"`
	UpdatedAt       time.Time     `json:"updated_at"`
	CreatedAt       time.Time     `json:"created_at"`
}

// HospitalMatch is the result of the matching / ranking engine —
// it is NOT a persisted entity; it is built in memory and returned
// to the SMS responder.
type HospitalMatch struct {
	Hospital     Hospital
	CapacityUnit CapacityUnit
	DistanceKm   float64
}

// StateLabel converts a CapacityState into the human-readable SMS label.
// UNAVAILABLE should be filtered out before calling this.
func (c CapacityState) StateLabel() string {
	switch c {
	case CapacityStateAvailable:
		return "Available"
	case CapacityStateLimited:
		return "Limited"
	default:
		return "Unknown"
	}
}
