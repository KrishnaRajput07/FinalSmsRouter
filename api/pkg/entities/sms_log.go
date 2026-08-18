package entities

import (
	"time"

	"github.com/google/uuid"
)

// SmsLogSenderType classifies the sender of an inbound SMS
type SmsLogSenderType string

const (
	// SmsLogSenderTypeStaff means the inbound number is a registered StaffPhone
	SmsLogSenderTypeStaff SmsLogSenderType = "staff"
	// SmsLogSenderTypePublic means the inbound number is not registered
	SmsLogSenderTypePublic SmsLogSenderType = "public"
)

// SmsLogOutcome records what happened after parsing
type SmsLogOutcome string

const (
	// SmsLogOutcomeReferralCreated means a real referral was dispatched
	SmsLogOutcomeReferralCreated SmsLogOutcome = "referral_created"
	// SmsLogOutcomeInfoLookup means a read-only hospital lookup was returned
	SmsLogOutcomeInfoLookup SmsLogOutcome = "info_lookup"
	// SmsLogOutcomeParseError means the message could not be parsed
	SmsLogOutcomeParseError SmsLogOutcome = "parse_error"
	// SmsLogOutcomeNoResults means parsing succeeded but no hospitals matched
	SmsLogOutcomeNoResults SmsLogOutcome = "no_results"
	// SmsLogOutcomeRateLimited means the sender was rate-limited
	SmsLogOutcomeRateLimited SmsLogOutcome = "rate_limited"
	// SmsLogOutcomeGatewayError means the reply could not be delivered
	SmsLogOutcomeGatewayError SmsLogOutcome = "gateway_error"
)

// SmsLog is a low-sensitivity audit record for every inbound SMS processed
// by the Setu hospital-lookup feature.  It is intentionally separate from the
// hash-chained ReferralEvent audit table.
type SmsLog struct {
	ID              uuid.UUID        `json:"id"               gorm:"primaryKey;type:uuid;"`
	FromNumber      string           `json:"from_number"      gorm:"not null;index"`           // E.164, e.g. +918252134851
	RawBody         string           `json:"raw_body"         gorm:"not null"`                 // original inbound text
	SenderType      SmsLogSenderType `json:"sender_type"      gorm:"not null"`                 // staff | public
	ParsedCode      *string          `json:"parsed_code"`                                      // e.g. "ICU", nil if parse failed
	ParsedPincode   *string          `json:"parsed_pincode"`                                   // 6-digit PIN, nil if not resolved
	ParsedPriority  *string          `json:"parsed_priority"`                                  // CRITICAL | URGENT | STABLE, nil for public
	Outcome         SmsLogOutcome    `json:"outcome"          gorm:"not null;index"`
	ReferralID      *string          `json:"referral_id"`                                      // set when outcome == referral_created
	ReplySent       string           `json:"reply_sent"       gorm:"not null"`                 // exact SMS text sent back
	ReplySegments   int              `json:"reply_segments"   gorm:"not null;default:1"`       // number of 160-char SMS segments
	ProcessingMs    int64            `json:"processing_ms"    gorm:"not null;default:0"`       // end-to-end latency
	ReceivedAt      time.Time        `json:"received_at"      gorm:"not null;index"`
	CreatedAt       time.Time        `json:"created_at"`
}
