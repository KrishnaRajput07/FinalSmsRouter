package sms

import (
	"context"
	"fmt"
	"math"
	"strings"

	"github.com/NdoleStudio/httpsms/pkg/entities"
	"github.com/NdoleStudio/httpsms/pkg/telemetry"
)

const (
	// smsSegmentLen is the standard single-SMS character limit.
	smsSegmentLen = 160
	// maxSegments is the hard cap on concatenated SMS segments we will send.
	maxSegments = 3
	// maxTotalChars is the maximum reply length before hard-truncation.
	maxTotalChars = smsSegmentLen * maxSegments // 480 chars

	// infoDisclaimer is appended to every public lookup reply.
	infoDisclaimer = "Info only. Call hospital to confirm."
)

// SmsResponderService formats and returns reply strings for every outcome.
// It does NOT call any gateway — that is the caller's responsibility via
// MessageService.SendMessage.  This keeps the service pure and easy to test.
type SmsResponderService struct {
	logger telemetry.Logger
	tracer telemetry.Tracer
}

// NewSmsResponderService creates a new SmsResponderService.
func NewSmsResponderService(logger telemetry.Logger, tracer telemetry.Tracer) *SmsResponderService {
	return &SmsResponderService{
		logger: logger.WithService(fmt.Sprintf("%T", &SmsResponderService{})),
		tracer: tracer,
	}
}

// ---- Public lookup reply -----------------------------------------------------

// FormatPublicLookup builds the SMS reply for a successful read-only hospital
// search.  matches must already be ranked and filtered (UNAVAILABLE excluded).
//
// Example output (≤3 hospitals):
//
//	Setu: CT Scan near 201301 —
//	1) City Hosp (4km) Available 0120-XXXXXXX
//	2) Apex Med (7km) Limited 0120-XXXXXXX
//	3) Sanjeevani (9km) Available 0120-XXXXXXX
//	Info only. Call hospital to confirm.
func (s *SmsResponderService) FormatPublicLookup(
	_ context.Context,
	requirementCode string,
	pincode string,
	matches []*entities.HospitalMatch,
) string {
	header := fmt.Sprintf("Setu: %s near %s —", requirementCode, pincode)
	var lines []string
	lines = append(lines, header)

	for i, m := range matches {
		dist := fmt.Sprintf("%dkm", int(math.Round(m.DistanceKm)))
		line := fmt.Sprintf(
			"%d) %s (%s) %s %s",
			i+1,
			truncate(m.Hospital.Name, 20),
			dist,
			m.CapacityUnit.State.StateLabel(),
			m.Hospital.ContactNumber,
		)
		lines = append(lines, line)
	}
	lines = append(lines, infoDisclaimer)

	return hardTruncate(strings.Join(lines, "\n"))
}

// ---- Staff dispatch confirmation reply ---------------------------------------

// FormatStaffDispatch builds the confirmation SMS for a successful referral
// dispatch triggered by a staff structured command.
//
// Example:
//
//	Setu: Referral #A1234 sent to City Hosp (ICU, 4km).
//	Status: Hold placed, awaiting confirmation.
//	Track: setu.app/r/A1234
func (s *SmsResponderService) FormatStaffDispatch(
	_ context.Context,
	referralID string,
	hospitalName string,
	requirementCode string,
	distanceKm float64,
	appBaseURL string,
) string {
	dist := fmt.Sprintf("%dkm", int(math.Round(distanceKm)))
	msg := fmt.Sprintf(
		"Setu: Referral #%s sent to %s (%s, %s).\nStatus: Hold placed, awaiting confirmation.\nTrack: %s/r/%s",
		referralID,
		truncate(hospitalName, 25),
		requirementCode,
		dist,
		appBaseURL,
		referralID,
	)
	return hardTruncate(msg)
}

// ---- Error / usage replies ---------------------------------------------------

// FormatParseError returns a clear usage hint when a message cannot be parsed.
func (s *SmsResponderService) FormatParseError(_ context.Context, isStaff bool, specificHint string) string {
	if isStaff {
		return hardTruncate(fmt.Sprintf(
			"Setu: Could not parse your message. %s\nStaff format: <CODE> <PIN> [PRIORITY]\nExample: ICU 201301 URGENT\nCodes: %s",
			specificHint,
			strings.Join(RequirementCodes, "/"),
		))
	}
	return hardTruncate(fmt.Sprintf(
		"Setu: %s\nExample: \"need ICU near 201301\" or \"CT scan Noida\"\nCodes: %s",
		specificHint,
		strings.Join(RequirementCodes, "/"),
	))
}

// FormatNoResults returns the reply when parsing succeeded but no hospitals matched.
func (s *SmsResponderService) FormatNoResults(_ context.Context, requirementCode, pincode string) string {
	return hardTruncate(fmt.Sprintf(
		"Setu: No %s hospitals found near %s within 25km. Try a wider area or call 112 (National Emergency).",
		requirementCode,
		pincode,
	))
}

// FormatRateLimited returns the reply when the sender has hit the rate limit.
func (s *SmsResponderService) FormatRateLimited(_ context.Context) string {
	return "Setu: Too many requests. Please wait 1 minute and try again."
}

// FormatServiceUnavailable returns a generic error reply used when the backend
// is temporarily degraded.
func (s *SmsResponderService) FormatServiceUnavailable(_ context.Context) string {
	return "Setu: Service temporarily unavailable. Please try again in a few minutes."
}

// ---- Helpers -----------------------------------------------------------------

// SegmentCount returns the number of 160-char SMS segments in msg.
func SegmentCount(msg string) int {
	n := len(msg) / smsSegmentLen
	if len(msg)%smsSegmentLen != 0 {
		n++
	}
	if n == 0 {
		return 1
	}
	return n
}

// truncate shortens s to maxLen runes, appending "…" if truncated.
func truncate(s string, maxLen int) string {
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen-1]) + "…"
}

// hardTruncate clamps the reply to maxTotalChars.
func hardTruncate(s string) string {
	if len(s) <= maxTotalChars {
		return s
	}
	return s[:maxTotalChars-1] + "…"
}
