package handlers

import (
	"fmt"
	"time"

	"github.com/NdoleStudio/httpsms/pkg/sms"
	"github.com/NdoleStudio/httpsms/pkg/telemetry"
	"github.com/NdoleStudio/stacktrace"
	"github.com/gofiber/fiber/v3"
)

// SmsHandler handles the inbound SMS webhook from the SMS gateway provider
// (httpsms / MSG91 / Twilio).  It exposes a single unauthenticated POST route
// because the gateway signs requests with a shared secret validated inside
// the handler.
type SmsHandler struct {
	handler
	logger         telemetry.Logger
	tracer         telemetry.Tracer
	inboundService *sms.SmsInboundService
	webhookSecret  string // shared secret used to validate gateway requests
}

// NewSmsHandler creates a new SmsHandler.
func NewSmsHandler(
	logger telemetry.Logger,
	tracer telemetry.Tracer,
	inboundService *sms.SmsInboundService,
	webhookSecret string,
) *SmsHandler {
	return &SmsHandler{
		logger:         logger.WithService(fmt.Sprintf("%T", &SmsHandler{})),
		tracer:         tracer,
		inboundService: inboundService,
		webhookSecret:  webhookSecret,
	}
}

// RegisterRoutes wires the SMS webhook endpoint into the Fiber app.
// This route is intentionally NOT behind AuthenticatedMiddleware — the gateway
// uses a shared-secret header instead.
func (h *SmsHandler) RegisterRoutes(router fiber.Router) {
	router.Post("/v1/sms/inbound", h.PostInbound)
}

// inboundPayload is the normalised JSON body POSTed by the SMS gateway.
// Twilio, MSG91, and httpsms all use slightly different field names;
// map your actual gateway's webhook payload to these three fields via a
// thin adapter if needed.
type inboundPayload struct {
	From      string `json:"from"`      // E.164 sender number
	Body      string `json:"body"`      // raw SMS text
	Timestamp string `json:"timestamp"` // RFC3339, optional — defaults to now
}

// PostInbound handles POST /v1/sms/inbound
//
// @Summary     Inbound SMS webhook
// @Description Receives an inbound SMS from the gateway and triggers the Setu hospital-lookup flow.
// @Tags        SMS
// @Accept      json
// @Produce     json
// @Param       X-SMS-Secret   header   string         true  "Shared secret to authenticate gateway requests"
// @Param       payload        body     inboundPayload true  "Gateway inbound SMS payload"
// @Success     200  {object}  map[string]interface{}
// @Failure     400  {object}  map[string]interface{}
// @Failure     401  {object}  map[string]interface{}
// @Failure     500  {object}  map[string]interface{}
// @Router      /sms/inbound [post]
func (h *SmsHandler) PostInbound(c fiber.Ctx) error {
	ctx, span := h.tracer.StartFromFiberCtx(c)
	defer span.End()

	ctxLogger := h.tracer.CtxLogger(h.logger, span)

	// ── Validate gateway shared secret ──────────────────────────────────────
	if h.webhookSecret != "" && c.Get("X-SMS-Secret") != h.webhookSecret {
		ctxLogger.Warn(stacktrace.NewErrorf("invalid X-SMS-Secret from IP [%s]", c.IP()))
		return h.responseUnauthorized(c)
	}

	// ── Parse body ───────────────────────────────────────────────────────────
	var payload inboundPayload
	if err := c.Bind().Body(&payload); err != nil {
		ctxLogger.Warn(stacktrace.Propagatef(err, "cannot unmarshal inbound SMS payload"))
		return h.responseBadRequest(c, err)
	}

	if payload.From == "" || payload.Body == "" {
		return h.responseBadRequest(c, fmt.Errorf("'from' and 'body' fields are required"))
	}

	ts := time.Now().UTC()
	if payload.Timestamp != "" {
		if parsed, err := time.Parse(time.RFC3339, payload.Timestamp); err == nil {
			ts = parsed
		}
	}

	// ── Dispatch to inbound service ──────────────────────────────────────────
	reply, err := h.inboundService.Handle(ctx, sms.InboundSMSRequest{
		From:      payload.From,
		Body:      payload.Body,
		Timestamp: ts,
	})
	if err != nil {
		// Error is already logged inside Handle; reply is still set.
		ctxLogger.Error(stacktrace.Propagatef(err, "inbound SMS handling error for [%s]", payload.From))
		// Return 200 to the gateway regardless — retrying would re-send a bad
		// SMS.  The error is captured in SmsLog.
	}

	return h.responseOK(c, "inbound SMS processed", fiber.Map{"reply": reply})
}
