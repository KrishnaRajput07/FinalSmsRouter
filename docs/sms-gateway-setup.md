# Setu SMS Gateway Setup

This document explains how to get an inbound SMS number (short code or
toll-free number) and connect it to the Setu hospital-availability feature.

---

## 1. Choose a gateway provider

| Provider | Best for | Short-code support (India) |
|---|---|---|
| **httpsms** (this project) | Self-hosted, uses your own Android SIM | Yes — your physical SIM is the number |
| **MSG91** | India short codes, DLT-registered routes | Yes — recommended for `1121`-style codes |
| **Twilio** | International, quick sandbox | Limited in India; needs TRAI approval |

> For the `+91 8252134851` number you already own, **httpsms** is the right
> choice: install the Android app on that phone, register it in the dashboard,
> and all inbound SMS arrive at your API automatically.

---

## 2. Using httpsms (recommended — your existing number)

### 2.1 Install the Android app

1. Download the **httpSMS** app from the Play Store (or build from the
   `android/` folder in this repo).
2. Open the app → Settings → enter your API key from the dashboard.
3. The phone number `+918252134851` is now the **owner** number.

### 2.2 Set environment variables

Add these to your `.env` (or Docker / Cloud Run secrets):

```env
# The E.164 number of the Android phone that will send/receive SMS
SMS_OWNER_PHONE=+918252134851

# The Setu user account ID that owns the above phone registration
SMS_OWNER_USER_ID=<your-user-id-from-the-dashboard>

# A random secret shared between this API and the gateway webhook
# (generate with: openssl rand -hex 32)
SMS_WEBHOOK_SECRET=<your-webhook-secret>
```

### 2.3 Configure the inbound webhook

In the httpsms dashboard → **Phones** → select `+918252134851` →
**Webhook** → add:

| Field | Value |
|---|---|
| URL | `https://your-api.example.com/v1/sms/inbound` |
| Method | `POST` |
| Header name | `X-SMS-Secret` |
| Header value | *(same as `SMS_WEBHOOK_SECRET`)* |
| Events | `message.received` |

Every SMS received by the Android phone will now POST to your API.

---

## 3. Registering a short code / toll-free number (future)

If you later want a dedicated short code (e.g. `1121`) for Setu, follow
these steps:

### 3.1 DLT Registration (mandatory for India)

All commercial SMS in India require **Distributed Ledger Technology (DLT)**
registration under TRAI regulations.

1. Register your entity on any telecom operator's DLT portal
   (e.g. Airtel, Jio, BSNL, Vi).
2. Submit: business PAN, GST number, entity name, SMS template text.
3. Approval takes 3–7 business days.
4. Note your **Sender ID** (6-character, e.g. `SETUHP`) and
   **Template ID** for each SMS template you plan to send.

### 3.2 Acquire the number via MSG91 (recommended for India)

1. Sign up at [msg91.com](https://msg91.com).
2. Go to **Numbers** → **Buy Number** → select a **Short Code** or
   **Toll-Free** number.
3. Link your DLT Sender ID and approved templates.
4. Under **Inbound** → set the webhook URL:

```
https://your-api.example.com/v1/sms/inbound
```

MSG91 POSTs the following JSON on inbound:

```json
{
  "from": "+918252134851",
  "body":  "ICU 201301 URGENT",
  "timestamp": "2026-08-15T10:30:00Z"
}
```

This matches the `inboundPayload` struct in `pkg/handlers/sms_handler.go`
exactly, so no adapter is needed.

### 3.3 Add the webhook secret header

In the MSG91 webhook settings add a custom header:

```
X-SMS-Secret: <your SMS_WEBHOOK_SECRET value>
```

### 3.4 Update environment variables

```env
SMS_OWNER_PHONE=+91<your-short-code-or-toll-free-number>
SMS_OWNER_USER_ID=<user-id>
SMS_WEBHOOK_SECRET=<secret>
```

---

## 4. Testing the inbound webhook locally

Use [ngrok](https://ngrok.com) to expose your local server:

```powershell
ngrok http 3000
```

Then set the ngrok URL as the webhook in your dashboard / MSG91 panel.

Send an SMS from your phone to `+918252134851` with text like:

```
need ICU near 201301
```

You should receive a reply within a few seconds listing nearby ICU-capable
hospitals.

---

## 5. Rate limits and abuse prevention

The SMS inbound service enforces **5 messages per phone number per minute**
using Redis (`sms:rate:{phoneNumber}`).  Adjust `sms.RateLimitMessages` in
`pkg/sms/sms_inbound_service.go` for your traffic profile.

Toll-free numbers are common spam targets.  Consider adding Cloudflare
or carrier-level filtering before messages reach the webhook.

---

## 6. Environment variable reference

| Variable | Required | Description |
|---|---|---|
| `SMS_OWNER_PHONE` | Yes | E.164 number of the Android phone / short code |
| `SMS_OWNER_USER_ID` | Yes | Setu user ID owning that phone registration |
| `SMS_WEBHOOK_SECRET` | Yes | Shared secret in `X-SMS-Secret` header |
| `REDIS_URL` | Yes (shared) | Redis connection used for rate limiting |
| `DATABASE_URL` | Yes (shared) | Postgres connection for SMS tables |
