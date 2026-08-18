package repositories

import (
	"context"
	"fmt"

	"github.com/NdoleStudio/httpsms/pkg/entities"
	"github.com/NdoleStudio/httpsms/pkg/telemetry"
	"github.com/NdoleStudio/stacktrace"
	"gorm.io/gorm"
)

// gormSmsLogRepository is the GORM implementation of SmsLogRepository
type gormSmsLogRepository struct {
	logger telemetry.Logger
	tracer telemetry.Tracer
	db     *gorm.DB
}

// NewGormSmsLogRepository creates the GORM version of SmsLogRepository
func NewGormSmsLogRepository(
	logger telemetry.Logger,
	tracer telemetry.Tracer,
	db *gorm.DB,
) SmsLogRepository {
	return &gormSmsLogRepository{
		logger: logger.WithService(fmt.Sprintf("%T", &gormSmsLogRepository{})),
		tracer: tracer,
		db:     db,
	}
}

// Store inserts a new SmsLog (append-only)
func (r *gormSmsLogRepository) Store(ctx context.Context, log *entities.SmsLog) error {
	ctx, span := r.tracer.Start(ctx)
	defer span.End()

	if err := r.db.WithContext(ctx).Create(log).Error; err != nil {
		return r.tracer.WrapErrorSpan(span, stacktrace.Propagatef(err, "cannot store SmsLog [%s]", log.ID))
	}
	return nil
}

// Index returns paginated SmsLog records newest-first
func (r *gormSmsLogRepository) Index(ctx context.Context, params IndexParams) ([]*entities.SmsLog, error) {
	ctx, span := r.tracer.Start(ctx)
	defer span.End()

	limit := params.Limit
	if limit <= 0 {
		limit = 50
	}

	var records []*entities.SmsLog
	err := r.db.WithContext(ctx).
		Order("received_at DESC").
		Offset(params.Skip).
		Limit(limit).
		Find(&records).Error
	if err != nil {
		return nil, r.tracer.WrapErrorSpan(span, stacktrace.Propagatef(err, "cannot index SmsLog records"))
	}
	return records, nil
}
