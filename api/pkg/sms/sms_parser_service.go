// Package sms implements the Setu hospital-availability SMS feature.
// It lives entirely within the existing httpsms Go API and reuses
// the project's telemetry, repository, and service patterns verbatim.
package sms

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/NdoleStudio/httpsms/pkg/telemetry"
)

// ---- Requirement codes -------------------------------------------------------

// RequirementCodes is the exhaustive list of clinical capability codes
// recognised by both the structured staff format and the public free-text path.
var RequirementCodes = []string{
	"ICU", "VENT", "CT", "MRI", "NEURO", "CARDIO", "OT", "BLOOD", "OXYGEN",
}

// requirementCodeSet is a fast O(1) lookup version of RequirementCodes.
var requirementCodeSet = func() map[string]struct{} {
	m := make(map[string]struct{}, len(RequirementCodes))
	for _, c := range RequirementCodes {
		m[c] = struct{}{}
	}
	return m
}()

// ---- Priority codes ----------------------------------------------------------

// PriorityDefault is used when a staff message omits the priority field.
const PriorityDefault = "URGENT"

var validPriorities = map[string]struct{}{
	"CRITICAL": {},
	"URGENT":   {},
	"STABLE":   {},
}

// ---- Keyword → code map for public free-text ---------------------------------

var keywordToCode = map[string]string{
	// ICU
	"icu":        "ICU",
	"intensive":  "ICU",
	// Ventilator
	"vent":       "VENT",
	"ventilator": "VENT",
	// CT
	"ct":    "CT",
	// MRI
	"mri":   "MRI",
	// Neurology
	"neuro":      "NEURO",
	"neurology":  "NEURO",
	"neurologist":"NEURO",
	// Cardiology
	"cardio":       "CARDIO",
	"cardiology":   "CARDIO",
	"cardiologist": "CARDIO",
	"cardiac":      "CARDIO",
	"heart":        "CARDIO",
	// Operation theatre
	"ot":        "OT",
	"operation": "OT",
	"surgery":   "OT",
	"surgical":  "OT",
	// Blood
	"blood":       "BLOOD",
	"bloodbank":   "BLOOD",
	"blood bank":  "BLOOD",
	// Oxygen
	"oxygen":  "OXYGEN",
	"o2":      "OXYGEN",
}

// ---- PIN / area lookup -------------------------------------------------------

// pincodeRe matches any 6-digit sequence that looks like an India PIN code.
var pincodeRe = regexp.MustCompile(`\b(\d{6})\b`)

// areaNameToPin maps common Noida / Delhi / NCR area names to a representative
// PIN code.  Extend this table as more cities are supported.
var areaNameToPin = map[string]string{
	"noida":          "201301",
	"greater noida":  "201310",
	"sector 62":      "201309",
	"sector 18":      "201301",
	"sector 15":      "201301",
	"sector 16":      "201301",
	"delhi":          "110001",
	"new delhi":      "110001",
	"gurgaon":        "122001",
	"gurugram":       "122001",
	"faridabad":      "121001",
	"ghaziabad":      "201001",
}

// ---- Parsed result types -----------------------------------------------------

// ParsedStaffCommand is produced when a registered staff number sends a
// correctly-formatted structured command.
type ParsedStaffCommand struct {
	RequirementCode string // e.g. "ICU"
	Pincode         string // 6-digit India PIN
	Priority        string // CRITICAL | URGENT | STABLE
}

// ParsedPublicQuery is produced for the public (read-only) lookup path.
type ParsedPublicQuery struct {
	RequirementCode string // e.g. "CT"
	Pincode         string // 6-digit India PIN — empty means location unresolved
	LocationText    string // raw location text extracted, for logging
}

// ParseResult is the top-level discriminated union returned by the parser.
type ParseResult struct {
	// Exactly one of StaffCommand / PublicQuery is non-nil on success.
	StaffCommand *ParsedStaffCommand
	PublicQuery  *ParsedPublicQuery

	// Error is set (and both above are nil) when parsing fails entirely.
	Error  string
	IsStaff bool // true when the sender is a registered staff number
}

// ---- SmsParserService --------------------------------------------------------

// SmsParserService classifies and parses raw inbound SMS text.
// It is intentionally stateless and has no repository dependencies —
// the caller (SmsInboundService) resolves staff vs. public beforehand and
// passes IsStaff in.
type SmsParserService struct {
	logger telemetry.Logger
	tracer telemetry.Tracer
}

// NewSmsParserService constructs a new SmsParserService.
func NewSmsParserService(logger telemetry.Logger, tracer telemetry.Tracer) *SmsParserService {
	return &SmsParserService{
		logger: logger.WithService(fmt.Sprintf("%T", &SmsParserService{})),
		tracer: tracer,
	}
}

// Parse is the main entry point. isStaff signals whether the sending phone
// number is a registered StaffPhone; this controls which parsing path is tried
// first.
//
// Decision tree:
//  1. isStaff → try structured format first
//     a. valid structured → ParsedStaffCommand
//     b. invalid structured → fall through to public free-text
//  2. Public free-text → keyword + PIN extraction
//     a. success → ParsedPublicQuery
//     b. no location → ParseResult{Error: "missing location"}
//     c. no code     → ParseResult{Error: "missing requirement"}
func (s *SmsParserService) Parse(body string, isStaff bool) ParseResult {
	body = strings.TrimSpace(body)

	if isStaff {
		if cmd, ok := s.tryStructuredStaff(body); ok {
			return ParseResult{StaffCommand: cmd, IsStaff: true}
		}
		// Staff member sent free-text — treat as public lookup with staff flag set
		q, err := s.parsePublicFreeText(body)
		if err != "" {
			return ParseResult{Error: err, IsStaff: true}
		}
		return ParseResult{PublicQuery: q, IsStaff: true}
	}

	// Public / unregistered sender
	q, errMsg := s.parsePublicFreeText(body)
	if errMsg != "" {
		return ParseResult{Error: errMsg, IsStaff: false}
	}
	return ParseResult{PublicQuery: q, IsStaff: false}
}

// ---- Structured staff format -------------------------------------------------
// Format: "<CODE> <PINCODE> [PRIORITY]"
// Example: "CT 201301 URGENT"

func (s *SmsParserService) tryStructuredStaff(body string) (*ParsedStaffCommand, bool) {
	parts := strings.Fields(strings.ToUpper(body))
	if len(parts) < 2 {
		return nil, false
	}

	code := parts[0]
	if _, ok := requirementCodeSet[code]; !ok {
		return nil, false
	}

	pin := parts[1]
	if !isValidPincode(pin) {
		return nil, false
	}

	priority := PriorityDefault
	if len(parts) >= 3 {
		p := parts[2]
		if _, ok := validPriorities[p]; !ok {
			// Third token exists but is not a valid priority — not a structured message
			return nil, false
		}
		priority = p
	}

	return &ParsedStaffCommand{
		RequirementCode: code,
		Pincode:         pin,
		Priority:        priority,
	}, true
}

// ---- Public free-text path ---------------------------------------------------

func (s *SmsParserService) parsePublicFreeText(body string) (*ParsedPublicQuery, string) {
	lower := strings.ToLower(body)

	// 1. Extract requirement code via keyword map
	code := s.extractCodeFromText(lower)
	if code == "" {
		return nil, "missing requirement: could not identify a medical requirement in your message"
	}

	// 2. Extract PIN code — direct digit match wins
	pin := ""
	locationText := ""
	if match := pincodeRe.FindString(body); match != "" {
		pin = match
		locationText = match
	} else {
		// Try area-name lookup
		pin, locationText = s.extractAreaName(lower)
	}

	if pin == "" {
		return nil, "missing location: please resend your message including your PIN code (e.g. 201301)"
	}

	return &ParsedPublicQuery{
		RequirementCode: code,
		Pincode:         pin,
		LocationText:    locationText,
	}, ""
}

// extractCodeFromText returns the first recognised requirement code found in
// the lowercased message body, or "" if none match.
func (s *SmsParserService) extractCodeFromText(lower string) string {
	// Direct code match first (handles messages like "need CT near …")
	for _, c := range RequirementCodes {
		if strings.Contains(lower, strings.ToLower(c)) {
			return c
		}
	}
	// Keyword map
	for keyword, code := range keywordToCode {
		if strings.Contains(lower, keyword) {
			return code
		}
	}
	return ""
}

// extractAreaName scans the lowercased body against the areaNameToPin table.
// Returns (pincode, matchedAreaText) or ("", "") if no match.
func (s *SmsParserService) extractAreaName(lower string) (string, string) {
	// Longest-match wins to prefer "greater noida" over "noida"
	bestKey := ""
	bestPin := ""
	for area, pin := range areaNameToPin {
		if strings.Contains(lower, area) && len(area) > len(bestKey) {
			bestKey = area
			bestPin = pin
		}
	}
	return bestPin, bestKey
}

// ---- Helpers -----------------------------------------------------------------

// isValidPincode returns true for a 6-digit numeric string.
func isValidPincode(s string) bool {
	if len(s) != 6 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
