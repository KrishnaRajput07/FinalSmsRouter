package repositories

import (
	"context"

	"github.com/NdoleStudio/httpsms/pkg/entities"
	"github.com/google/uuid"
)

// StaffPhoneRepository persists and queries entities.StaffPhone records
type StaffPhoneRepository interface {
	// Store inserts or updates a StaffPhone record
	Store(ctx context.Context, staffPhone *entities.StaffPhone) error

	// FindByPhoneNumber returns the StaffPhone for a given E.164 number.
	// Returns ErrCodeNotFound when the number is not registered.
	FindByPhoneNumber(ctx context.Context, phoneNumber string) (*entities.StaffPhone, error)

	// FindByHospitalID returns all StaffPhone records for a hospital
	FindByHospitalID(ctx context.Context, hospitalID uuid.UUID) ([]*entities.StaffPhone, error)

	// Delete removes a StaffPhone by its primary key
	Delete(ctx context.Context, id uuid.UUID) error
}
