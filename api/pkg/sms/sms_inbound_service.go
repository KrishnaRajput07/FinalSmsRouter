package sms

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/NdoleStudio/httpsms/pkg/entities"
	"github.com/NdoleStudio/httpsms/pkg/repositories"
	"github.com/NdoleStudio/httpsms/pkg/services"
	"github.com/NdoleStudio/httpsms/pkg/telemetry"
	"github.com/NdoleStudio/stacktrace"
	"github.com/google/uuid"
	"github.com/nyaruka/phonenumbers"
	"github.com/redis/go-redis/v9"
)

const (
	// RateLimitMessages is the maximum number of SMS allowed per phone number
	// per minute.
	RateLimitMessages = 5

	// RateLimitWindow is the sliding window for the rate limit.
	RateLimitWindow = time.Minute

	// defaultTopResults is how many hospital results to include in a public reply.
	defaultTopResults = 3

	// appBaseURL is used in staff confirmation links; override via env if needed.
	appBaseURL = "https://setu.app"
)

// InboundSMSRequest is the normalised payload received from the SMS gateway
// webhook (POST /api/sms/inbound).
type InboundSMSRequest struct {
	From      string    // E.164 sender number, e.g. +918252134851
	Body      string    // raw message text
	Timestamp time.Time // gateway-reported receive time
}

// SmsInboundService is the top-level orchestrator for the inbound SMS flow.
// It coordinates:
//   - rate limiting (Redis)
//   - staff vs. public classification (StaffPhoneRegistry)
//   - message parsing (SmsParserService)
//   - hospital matching (HospitalMatchingService)
//   - referral dispatch for staff (services.MessageService used to send the
//     outbound SMS reply; real referral creation is a stub here — wire to your
//     ReferralService.Create when available)
//   - reply formatting (SmsResponderService)
//   - audit logging (SmsLogRepository)
//   - outbound SMS delivery (services.MessageService.SendMessage)
type SmsInboundService struct {
	logger           telemetry.Logger
	tracer           telemetry.Tracer
	redisClient      *redis.Client
	registry         *StaffPhoneRegistry
	parser           *SmsParserService
	responder        *SmsResponderService
	matcher          *HospitalMatchingService
	smsLogRepo       repositories.SmsLogRepository
	messageService   *services.MessageService
	ownerPhoneNumber string // the number the Android phone sends FROM (your +91 number)
	ownerUserID      entities.UserID
}

// NewSmsInboundService constructs the orchestrator.
func NewSmsInboundService(
	logger telemetry.Logger,
	tracer telemetry.Tracer,
	redisClient *redis.Client,
	registry *StaffPhoneRegistry,
	parser *SmsParserService,
	responder *SmsResponderService,
	matcher *HospitalMatchingService,
	smsLogRepo repositories.SmsLogRepository,
	messageService *services.MessageService,
	ownerPhoneNumber string,
	ownerUserID entities.UserID,
) *SmsInboundService {
	return &SmsInboundService{
		logger:           logger.WithService(fmt.Sprintf("%T", &SmsInboundService{})),
		tracer:           tracer,
		redisClient:      redisClient,
		registry:         registry,
		parser:           parser,
		responder:        responder,
		matcher:          matcher,
		smsLogRepo:       smsLogRepo,
		messageService:   messageService,
		ownerPhoneNumber: ownerPhoneNumber,
		ownerUserID:      ownerUserID,
	}
}

// Handle is the single entry-point called by SmsHandler.PostInbound.
// It returns the reply text that was (or will be) sent to the caller.
func (s *SmsInboundService) Handle(ctx context.Context, req InboundSMSRequest) (string, error) {
	ctx, span := s.tracer.Start(ctx)
	defer span.End()

	start := time.Now()
	ctxLogger := s.tracer.CtxLogger(s.logger, span)
	ctxLogger.Info(fmt.Sprintf("inbound SMS from [%s] body=[%q]", req.From, req.Body))

	// ── 1. Rate limiting ────────────────────────────────────────────────────
	if limited, reply := s.checkRateLimit(ctx, req.From); limited {
		s.storeLog(ctx, req, entities.SmsLogSenderTypePublic, entities.SmsLogOutcomeRateLimited, reply, nil, nil, nil, start)
		return reply, nil
	}

	// ── 2. Staff classification ─────────────────────────────────────────────
	lookup := s.registry.IsRegisteredStaff(ctx, req.From)
	senderType := entities.SmsLogSenderTypePublic
	if lookup.IsStaff {
		senderType = entities.SmsLogSenderTypeStaff
	}

	// ── 3. Parse ────────────────────────────────────────────────────────────
	result := s.parser.Parse(req.Body, lookup.IsStaff)

	if result.Error != "" {
		reply := s.responder.FormatParseError(ctx, lookup.IsStaff, result.Error)
		s.storeLog(ctx, req, senderType, entities.SmsLogOutcomeParseError, reply, nil, nil, nil, start)
		s.sendReply(ctx, req.From, reply)
		return reply, nil
	}

	// ── 4A. Staff structured command → referral dispatch ───────────────────
	if result.StaffCommand != nil {
		return s.handleStaffDispatch(ctx, req, result.StaffCommand, lookup, senderType, start)
	}

	// ── 4B. Public / free-text query → read-only lookup ────────────────────
	return s.handlePublicLookup(ctx, req, result.PublicQuery, senderType, start)
}

// ── Staff dispatch path ────────────────────────────────────────────────────

func (s *SmsInboundService) handleStaffDispatch(
	ctx context.Context,
	req InboundSMSRequest,
	cmd *ParsedStaffCommand,
	lookup LookupResult,
	senderType entities.SmsLogSenderType,
	start time.Time,
) (string, error) {
	ctx, span := s.tracer.Start(ctx)
	defer span.End()

	// Find the best-ranked hospital for the dispatch
	matches, err := s.matcher.RankByPincode(ctx, cmd.RequirementCode, cmd.Pincode, 1)
	if err != nil {
		reply := s.responder.FormatServiceUnavailable(ctx)
		s.storeLog(ctx, req, senderType, entities.SmsLogOutcomeGatewayError, reply,
			&cmd.RequirementCode, &cmd.Pincode, &cmd.Priority, start)
		s.sendReply(ctx, req.From, reply)
		return reply, stacktrace.Propagatef(err, "matcher failed for staff dispatch")
	}

	if len(matches) == 0 {
		reply := s.responder.FormatNoResults(ctx, cmd.RequirementCode, cmd.Pincode)
		s.storeLog(ctx, req, senderType, entities.SmsLogOutcomeNoResults, reply,
			&cmd.RequirementCode, &cmd.Pincode, &cmd.Priority, start)
		s.sendReply(ctx, req.From, reply)
		return reply, nil
	}

	top := matches[0]

	// ── Stub: create real referral ──────────────────────────────────────────
	// Replace this block with:
	//   referral, err := s.referralService.Create(ctx, ReferralCreateParams{...})
	// once ReferralService is wired in.  The SMS reply format is unchanged.
	referralID := generateReferralID()
	// ── End stub ─────────────────────────────────────────────────────────────

	reply := s.responder.FormatStaffDispatch(
		ctx,
		referralID,
		top.Hospital.Name,
		cmd.RequirementCode,
		top.DistanceKm,
		appBaseURL,
	)

	s.storeLog(ctx, req, senderType, entities.SmsLogOutcomeReferralCreated, reply,
		&cmd.RequirementCode, &cmd.Pincode, &cmd.Priority, start)
	s.sendReply(ctx, req.From, reply)
	return reply, nil
}

// ── Public lookup path ────────────────────────────────────────────────────

func (s *SmsInboundService) handlePublicLookup(
	ctx context.Context,
	req InboundSMSRequest,
	q *ParsedPublicQuery,
	senderType entities.SmsLogSenderType,
	start time.Time,
) (string, error) {
	ctx, span := s.tracer.Start(ctx)
	defer span.End()

	matches, err := s.matcher.RankByPincode(ctx, q.RequirementCode, q.Pincode, defaultTopResults)
	if err != nil {
		reply := s.responder.FormatServiceUnavailable(ctx)
		s.storeLog(ctx, req, senderType, entities.SmsLogOutcomeGatewayError, reply,
			&q.RequirementCode, &q.Pincode, nil, start)
		s.sendReply(ctx, req.From, reply)
		return reply, stacktrace.Propagatef(err, "matcher failed for public lookup")
	}

	if len(matches) == 0 {
		reply := s.responder.FormatNoResults(ctx, q.RequirementCode, q.Pincode)
		s.storeLog(ctx, req, senderType, entities.SmsLogOutcomeNoResults, reply,
			&q.RequirementCode, &q.Pincode, nil, start)
		s.sendReply(ctx, req.From, reply)
		return reply, nil
	}

	reply := s.responder.FormatPublicLookup(ctx, q.RequirementCode, q.Pincode, matches)
	s.storeLog(ctx, req, senderType, entities.SmsLogOutcomeInfoLookup, reply,
		&q.RequirementCode, &q.Pincode, nil, start)
	s.sendReply(ctx, req.From, reply)
	return reply, nil
}

// ── Rate limiting ─────────────────────────────────────────────────────────

func (s *SmsInboundService) checkRateLimit(ctx context.Context, fromNumber string) (limited bool, reply string) {
	key := fmt.Sprintf("sms:rate:%s", fromNumber)

	count, err := s.redisClient.Incr(ctx, key).Result()
	if err != nil {
		// Redis failure: log and allow the message through
		s.logger.Error(stacktrace.Propagatef(err, "redis rate-limit INCR failed for [%s]", fromNumber))
		return false, ""
	}
	if count == 1 {
		// First message in window — set the expiry
		s.redisClient.Expire(ctx, key, RateLimitWindow)
	}
	if count > RateLimitMessages {
		return true, s.responder.FormatRateLimited(ctx)
	}
	return false, ""
}

// ── Outbound SMS delivery ─────────────────────────────────────────────────

// sendReply uses MessageService.SendMessage to route the reply through the
// Android phone registered as ownerPhoneNumber.
func (s *SmsInboundService) sendReply(ctx context.Context, to string, body string) {
	ctx, span := s.tracer.Start(ctx)
	defer span.End()

	ctxLogger := s.tracer.CtxLogger(s.logger, span)

	owner, err := phonenumbers.Parse(s.ownerPhoneNumber, phonenumbers.UNKNOWN_REGION)
	if err != nil {
		ctxLogger.Error(stacktrace.Propagatef(err, "cannot parse owner phone number [%s]", s.ownerPhoneNumber))
		return
	}

	_, sendErr := s.messageService.SendMessage(ctx, services.MessageSendParams{
		Owner:             owner,
		Contact:           to,
		Content:           body,
		Encrypted:         false,
		Source:            "sms-inbound",
		UserID:            s.ownerUserID,
		RequestReceivedAt: time.Now().UTC(),
	})
	if sendErr != nil {
		ctxLogger.Error(stacktrace.Propagatef(sendErr, "cannot send SMS reply to [%s]", to))
	}
}

// ── Audit logging ─────────────────────────────────────────────────────────

func (s *SmsInboundService) storeLog(
	ctx context.Context,
	req InboundSMSRequest,
	senderType entities.SmsLogSenderType,
	outcome entities.SmsLogOutcome,
	reply string,
	code *string,
	pincode *string,
	priority *string,
	start time.Time,
) {
	log := &entities.SmsLog{
		ID:             uuid.New(),
		FromNumber:     req.From,
		RawBody:        req.Body,
		SenderType:     senderType,
		ParsedCode:     code,
		ParsedPincode:  pincode,
		ParsedPriority: priority,
		Outcome:        outcome,
		ReplySent:      reply,
		ReplySegments:  SegmentCount(reply),
		ProcessingMs:   time.Since(start).Milliseconds(),
		ReceivedAt:     req.Timestamp,
		CreatedAt:      time.Now().UTC(),
	}

	if err := s.smsLogRepo.Store(ctx, log); err != nil {
		s.logger.Error(stacktrace.Propagatef(err, "cannot store SmsLog for [%s]", req.From))
	}
}

// ── Helpers ───────────────────────────────────────────────────────────────

// generateReferralID produces a short alphanumeric referral token.
// Replace with your existing ID generator / ReferralService when available.
func generateReferralID() string {
	id := uuid.New().String()
	// Use the first 8 chars of the UUID hex string, uppercased → e.g. "A1B2C3D4"
	raw := strings.ToUpper(strings.ReplaceAll(id, "-", ""))
	if len(raw) >= 8 {
		return raw[:8]
	}
	return raw
}
