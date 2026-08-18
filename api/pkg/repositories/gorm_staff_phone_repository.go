package repositories

import (
	"context"
	"errors"
	"fmt"

	"github.com/NdoleStudio/httpsms/pkg/entities"
	"github.com/NdoleStudio/httpsms/pkg/telemetry"
	"github.com/NdoleStudio/stacktrace"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// gormStaffPhoneRepository is the GORM implementation of StaffPhoneRepository
type gormStaffPhoneRepository struct {
	logger telemetry.Logger
	tracer telemetry.Tracer
	db     *gorm.DB
}

// NewGormStaffPhoneRepository creates the GORM version of StaffPhoneRepository
func NewGormStaffPhoneRepository(
	logger telemetry.Logger,
	tracer telemetry.Tracer,
	db *gorm.DB,
) StaffPhoneRepository {
	return &gormStaffPhoneRepository{
		logger: logger.WithService(fmt.Sprintf("%T", &gormStaffPhoneRepository{})),
		tracer: tracer,
		db:     db,
	}
}

// Store inserts or updates a StaffPhone (upsert on phone_number)
func (r *gormStaffPhoneRepository) Store(ctx context.Context, staffPhone *entities.StaffPhone) error {
	ctx, span := r.tracer.Start(ctx)
	defer span.End()

	err := r.db.WithContext(ctx).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "phone_number"}},
			DoUpdates: clause.AssignmentColumns([]string{"hospital_id", "user_id", "verified", "updated_at"}),
		}).
		Create(staffPhone).Error
	if err != nil {
		return r.tracer.WrapErrorSpan(span, stacktrace.Propagatef(err, "cannot store StaffPhone [%s]", staffPhone.PhoneNumber))
	}
	return nil
}

// FindByPhoneNumber returns the StaffPhone for a given E.164 number
func (r *gormStaffPhoneRepository) FindByPhoneNumber(ctx context.Context, phoneNumber string) (*entities.StaffPhone, error) {
	ctx, span := r.tracer.Start(ctx)
	defer span.End()

	var staffPhone entities.StaffPhone
	err := r.db.WithContext(ctx).
		Where("phone_number = ?", phoneNumber).
		First(&staffPhone).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, r.tracer.WrapErrorSpan(span, stacktrace.NewErrorWithCodef(ErrCodeNotFound, "StaffPhone not found for number [%s]", phoneNumber))
	}
	if err != nil {
		return nil, r.tracer.WrapErrorSpan(span, stacktrace.Propagatef(err, "cannot find StaffPhone for number [%s]", phoneNumber))
	}
	return &staffPhone, nil
}

// FindByHospitalID returns all StaffPhone records for a hospital
func (r *gormStaffPhoneRepository) FindByHospitalID(ctx context.Context, hospitalID uuid.UUID) ([]*entities.StaffPhone, error) {
	ctx, span := r.tracer.Start(ctx)
	defer span.End()

	var records []*entities.StaffPhone
	if err := r.db.WithContext(ctx).Where("hospital_id = ?", hospitalID).Find(&records).Error; err != nil {
		return nil, r.tracer.WrapErrorSpan(span, stacktrace.Propagatef(err, "cannot find StaffPhones for hospital [%s]", hospitalID))
	}
	return records, nil
}

// Delete removes a StaffPhone by its primary key
func (r *gormStaffPhoneRepository) Delete(ctx context.Context, id uuid.UUID) error {
	ctx, span := r.tracer.Start(ctx)
	defer span.End()

	if err := r.db.WithContext(ctx).Delete(&entities.StaffPhone{}, "id = ?", id).Error; err != nil {
		return r.tracer.WrapErrorSpan(span, stacktrace.Propagatef(err, "cannot delete StaffPhone [%s]", id))
	}
	return nil
}
