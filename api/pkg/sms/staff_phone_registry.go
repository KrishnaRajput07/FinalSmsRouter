package sms

import (
	"context"
	"fmt"

	"github.com/NdoleStudio/httpsms/pkg/entities"
	"github.com/NdoleStudio/httpsms/pkg/repositories"
	"github.com/NdoleStudio/httpsms/pkg/telemetry"
	"github.com/NdoleStudio/stacktrace"
)

// StaffPhoneRegistry checks whether an inbound phone number belongs to a
// registered hospital staff member.  It is the sole consumer of
// repositories.StaffPhoneRepository from the SMS package.
type StaffPhoneRegistry struct {
	logger     telemetry.Logger
	tracer     telemetry.Tracer
	repository repositories.StaffPhoneRepository
}

// NewStaffPhoneRegistry creates a new StaffPhoneRegistry.
func NewStaffPhoneRegistry(
	logger telemetry.Logger,
	tracer telemetry.Tracer,
	repository repositories.StaffPhoneRepository,
) *StaffPhoneRegistry {
	return &StaffPhoneRegistry{
		logger:     logger.WithService(fmt.Sprintf("%T", &StaffPhoneRegistry{})),
		tracer:     tracer,
		repository: repository,
	}
}

// LookupResult is returned by IsRegisteredStaff.
type LookupResult struct {
	IsStaff    bool
	StaffPhone *entities.StaffPhone // non-nil only when IsStaff == true
}

// IsRegisteredStaff returns a LookupResult indicating whether phoneNumber
// (E.164) is a known, verified staff phone.
//
// Unregistered numbers and repository errors both result in IsStaff == false
// so the caller can safely proceed with the public (read-only) path.
func (r *StaffPhoneRegistry) IsRegisteredStaff(ctx context.Context, phoneNumber string) LookupResult {
	ctx, span := r.tracer.Start(ctx)
	defer span.End()

	ctxLogger := r.tracer.CtxLogger(r.logger, span)

	sp, err := r.repository.FindByPhoneNumber(ctx, phoneNumber)
	if stacktrace.GetCode(err) == repositories.ErrCodeNotFound {
		ctxLogger.Info(fmt.Sprintf("phone [%s] is not registered staff", phoneNumber))
		return LookupResult{IsStaff: false}
	}
	if err != nil {
		ctxLogger.Error(stacktrace.Propagatef(err, "error looking up StaffPhone [%s]; defaulting to public path", phoneNumber))
		return LookupResult{IsStaff: false}
	}
	if !sp.Verified {
		ctxLogger.Info(fmt.Sprintf("phone [%s] is registered but not yet verified; treating as public", phoneNumber))
		return LookupResult{IsStaff: false}
	}

	ctxLogger.Info(fmt.Sprintf("phone [%s] is registered staff for hospital [%s]", phoneNumber, sp.HospitalID))
	return LookupResult{IsStaff: true, StaffPhone: sp}
}
