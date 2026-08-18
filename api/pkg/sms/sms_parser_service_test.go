package sms_test

import (
	"testing"

	"github.com/NdoleStudio/httpsms/pkg/sms"
	"github.com/NdoleStudio/httpsms/pkg/telemetry"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/trace"
)

// ── Test noop logger ─────────────────────────────────────────────────────────

type noopLogger struct{}

var _ telemetry.Logger = (*noopLogger)(nil)

func (l *noopLogger) Error(_ error)                                 {}
func (l *noopLogger) WithService(_ string) telemetry.Logger         { return l }
func (l *noopLogger) WithString(_, _ string) telemetry.Logger       { return l }
func (l *noopLogger) WithSpan(_ trace.SpanContext) telemetry.Logger { return l }
func (l *noopLogger) Trace(_ string)                                {}
func (l *noopLogger) Info(_ string)                                 {}
func (l *noopLogger) Warn(_ error)                                  {}
func (l *noopLogger) Debug(_ string)                                {}
func (l *noopLogger) Fatal(_ error)                                 {}
func (l *noopLogger) Printf(_ string, _ ...interface{})             {}

// newParser is a test helper that builds the parser with a no-op logger/tracer.
func newParser() *sms.SmsParserService {
	logger := &noopLogger{}
	tracer := telemetry.NewOtelLogger("test", logger)
	return sms.NewSmsParserService(logger, tracer)
}

// ─────────────────────────────────────────────────────────────────────────────
// Valid staff structured format
// ─────────────────────────────────────────────────────────────────────────────

func TestParseStaff_ValidAllFields(t *testing.T) {
	p := newParser()
	result := p.Parse("CT 201301 URGENT", true)

	require.Nil(t, result.PublicQuery)
	require.NotNil(t, result.StaffCommand)
	require.Empty(t, result.Error)

	assert.Equal(t, "CT", result.StaffCommand.RequirementCode)
	assert.Equal(t, "201301", result.StaffCommand.Pincode)
	assert.Equal(t, "URGENT", result.StaffCommand.Priority)
	assert.True(t, result.IsStaff)
}

func TestParseStaff_ValidDefaultPriority(t *testing.T) {
	p := newParser()
	result := p.Parse("ICU 110001", true)

	require.NotNil(t, result.StaffCommand)
	assert.Equal(t, "ICU", result.StaffCommand.RequirementCode)
	assert.Equal(t, "110001", result.StaffCommand.Pincode)
	assert.Equal(t, sms.PriorityDefault, result.StaffCommand.Priority)
}

func TestParseStaff_ValidCriticalPriority(t *testing.T) {
	p := newParser()
	result := p.Parse("VENT 201310 CRITICAL", true)

	require.NotNil(t, result.StaffCommand)
	assert.Equal(t, "VENT", result.StaffCommand.RequirementCode)
	assert.Equal(t, "CRITICAL", result.StaffCommand.Priority)
}

func TestParseStaff_CaseInsensitiveInput(t *testing.T) {
	p := newParser()
	result := p.Parse("icu 201301 urgent", true)

	require.NotNil(t, result.StaffCommand)
	assert.Equal(t, "ICU", result.StaffCommand.RequirementCode)
	assert.Equal(t, "URGENT", result.StaffCommand.Priority)
}

func TestParseStaff_AllCodesAccepted(t *testing.T) {
	p := newParser()
	for _, code := range sms.RequirementCodes {
		result := p.Parse(code+" 201301", true)
		require.NotNil(t, result.StaffCommand, "code %s should be recognised", code)
		assert.Equal(t, code, result.StaffCommand.RequirementCode)
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Invalid staff structured format
// ─────────────────────────────────────────────────────────────────────────────

func TestParseStaff_UnknownCode_FallsBackToPublic(t *testing.T) {
	p := newParser()
	// "XRAY" is not in the code list
	result := p.Parse("XRAY 201301 URGENT", true)

	// Should fall through to public free-text path; no code found
	require.Nil(t, result.StaffCommand)
	assert.NotEmpty(t, result.Error)
}

func TestParseStaff_InvalidPincode_FallsBackToPublic(t *testing.T) {
	p := newParser()
	result := p.Parse("CT NOIDA URGENT", true) // "NOIDA" is not a PIN

	require.Nil(t, result.StaffCommand)
	// Falls back to free-text: "CT" is extracted as code, "noida" maps to a PIN
	require.NotNil(t, result.PublicQuery)
	assert.Equal(t, "CT", result.PublicQuery.RequirementCode)
}

func TestParseStaff_InvalidPriority_FallsBackToPublic(t *testing.T) {
	p := newParser()
	result := p.Parse("CT 201301 SOON", true) // "SOON" is not a valid priority

	// Third token "SOON" fails structured validation; falls to free-text
	require.Nil(t, result.StaffCommand)
	require.NotNil(t, result.PublicQuery)
}

func TestParseStaff_TooFewTokens_FallsBackToPublic(t *testing.T) {
	p := newParser()
	result := p.Parse("ICU", true) // only one token — no PIN

	require.Nil(t, result.StaffCommand)
}

// ─────────────────────────────────────────────────────────────────────────────
// Valid public free-text
// ─────────────────────────────────────────────────────────────────────────────

func TestParsePublic_NeedICUNearPincode(t *testing.T) {
	p := newParser()
	result := p.Parse("need ICU near 201301", false)

	require.NotNil(t, result.PublicQuery)
	assert.Equal(t, "ICU", result.PublicQuery.RequirementCode)
	assert.Equal(t, "201301", result.PublicQuery.Pincode)
}

func TestParsePublic_CTScanNoida(t *testing.T) {
	p := newParser()
	result := p.Parse("CT scan required Noida", false)

	require.NotNil(t, result.PublicQuery)
	assert.Equal(t, "CT", result.PublicQuery.RequirementCode)
	assert.Equal(t, "201301", result.PublicQuery.Pincode) // Noida → 201301
}

func TestParsePublic_VentilatorAmbulanceSector62(t *testing.T) {
	p := newParser()
	result := p.Parse("ventilator ambulance needed near sector 62", false)

	require.NotNil(t, result.PublicQuery)
	assert.Equal(t, "VENT", result.PublicQuery.RequirementCode)
	assert.Equal(t, "201309", result.PublicQuery.Pincode) // Sector 62 → 201309
}

func TestParsePublic_HeartAttackNearPincode(t *testing.T) {
	p := newParser()
	result := p.Parse("heart attack patient need ambulance 110001", false)

	require.NotNil(t, result.PublicQuery)
	assert.Equal(t, "CARDIO", result.PublicQuery.RequirementCode)
	assert.Equal(t, "110001", result.PublicQuery.Pincode)
}

func TestParsePublic_OxygenNearGreaterNoida(t *testing.T) {
	p := newParser()
	result := p.Parse("oxygen needed greater noida patient", false)

	require.NotNil(t, result.PublicQuery)
	assert.Equal(t, "OXYGEN", result.PublicQuery.RequirementCode)
	assert.Equal(t, "201310", result.PublicQuery.Pincode) // Greater Noida → 201310
}

func TestParsePublic_MRINearPincode(t *testing.T) {
	p := newParser()
	result := p.Parse("MRI needed 122001", false)

	require.NotNil(t, result.PublicQuery)
	assert.Equal(t, "MRI", result.PublicQuery.RequirementCode)
	assert.Equal(t, "122001", result.PublicQuery.Pincode)
}

// ─────────────────────────────────────────────────────────────────────────────
// Unparseable public text
// ─────────────────────────────────────────────────────────────────────────────

func TestParsePublic_NoCodeNoLocation_ReturnsError(t *testing.T) {
	p := newParser()
	result := p.Parse("hello I need help", false)

	assert.NotEmpty(t, result.Error)
	assert.Nil(t, result.PublicQuery)
	assert.Nil(t, result.StaffCommand)
}

func TestParsePublic_CodePresentButNoLocation_ReturnsLocationError(t *testing.T) {
	p := newParser()
	result := p.Parse("need ICU urgently", false)

	require.NotNil(t, result.Error)
	assert.Contains(t, result.Error, "missing location")
}

func TestParsePublic_LocationPresentButNoCode_ReturnsCodeError(t *testing.T) {
	p := newParser()
	result := p.Parse("send ambulance to 201301", false)

	require.NotNil(t, result.Error)
	assert.Contains(t, result.Error, "missing requirement")
}

// ─────────────────────────────────────────────────────────────────────────────
// PIN code extraction edge cases
// ─────────────────────────────────────────────────────────────────────────────

func TestParsePublic_PincodeEmbeddedInSentence(t *testing.T) {
	p := newParser()
	result := p.Parse("blood bank required, location 201309, urgent", false)

	require.NotNil(t, result.PublicQuery)
	assert.Equal(t, "BLOOD", result.PublicQuery.RequirementCode)
	assert.Equal(t, "201309", result.PublicQuery.Pincode)
}

func TestParsePublic_FiveDigitNumberNotMatchedAsPin(t *testing.T) {
	p := newParser()
	// 12345 is 5 digits — should NOT be treated as a PIN code
	result := p.Parse("need ICU near 12345", false)

	// 12345 is not a valid 6-digit pincode; no area name either → location error
	require.NotEmpty(t, result.Error)
	assert.Contains(t, result.Error, "missing location")
}

func TestParsePublic_SevenDigitNumberNotMatchedAsPin(t *testing.T) {
	p := newParser()
	result := p.Parse("need ICU near 2013014", false) // 7 digits

	require.NotEmpty(t, result.Error)
	assert.Contains(t, result.Error, "missing location")
}

func TestParsePublic_MultipleAreaNames_LongestMatchWins(t *testing.T) {
	p := newParser()
	// "greater noida" should beat "noida"
	result := p.Parse("icu patient greater noida sector", false)

	require.NotNil(t, result.PublicQuery)
	assert.Equal(t, "201310", result.PublicQuery.Pincode) // Greater Noida, not Noida (201301)
}

func TestParsePublic_EmptyBody_ReturnsError(t *testing.T) {
	p := newParser()
	result := p.Parse("", false)

	assert.NotEmpty(t, result.Error)
}

func TestParsePublic_WhitespaceOnlyBody_ReturnsError(t *testing.T) {
	p := newParser()
	result := p.Parse("   ", false)

	assert.NotEmpty(t, result.Error)
}
