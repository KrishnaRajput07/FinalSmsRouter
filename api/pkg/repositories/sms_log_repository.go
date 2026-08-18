package repositories

import (
	"context"

	"github.com/NdoleStudio/httpsms/pkg/entities"
)

// SmsLogRepository persists entities.SmsLog records for audit purposes
type SmsLogRepository interface {
	// Store inserts a new SmsLog record (append-only; no updates)
	Store(ctx context.Context, log *entities.SmsLog) error

	// Index returns paginated SmsLog records, newest first
	Index(ctx context.Context, params IndexParams) ([]*entities.SmsLog, error)
}
