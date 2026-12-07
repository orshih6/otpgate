# Channels

A channel is offered (in `GET /channels`) only when all of its required settings
are present. Each one reaches a person who has that app installed and registered
with the phone number. If they don't have the app, the provider either says so
(`422 recipient_unreachable`) or the message is never delivered. **Always let the
person fall back to another channel, such as SMS through the [webhook](#webhook).**

| Channel | Provider | Cost | Can it tell you "not on this app"? |
|---|---|---|---|
| `whatsapp` | Meta, WhatsApp Cloud API | per message, by country (Authentication rate) | rarely at send time; usually only in a later delivery status |
| `telegram` | Telegram Gateway | about $0.01 per code, refunded if not delivered within `ttl` | yes, `PHONE_NUMBER_*` errors |
| `viber` | Infobip (Viber Business Messages) | per message, by country; no free option | partly, a `REJECTED_DESTINATION_*` status |
| `webhook` | your own endpoint | yours | if your endpoint answers `422` |
| `console` | none; prints to the log | free | never offered in production |

Every adapter keeps the provider's answer on the row (`provider_response`, shown by
`otpgate lookup`), with the token and the code removed.

## WhatsApp

1. Create a Meta app with the **WhatsApp** product, connect a WhatsApp Business
   Account, and verify your business. Unverified accounts can only message a small
   list of test numbers (error `131030`).
2. Create a message template in the **Authentication** category, with a
   **copy code** (or one-tap) button. Meta writes the text itself ("*123456* is
   your verification code…"), so you only choose the language. Wait for approval.
3. Create a **System User** with a permanent token that has
   `whatsapp_business_messaging`.

| Env | |
|---|---|
| `WHATSAPP_TOKEN` | the System User's permanent token |
| `WHATSAPP_PHONE_NUMBER_ID` | the sender's Phone number ID (not the phone number) |
| `WHATSAPP_TEMPLATE` | the approved template's name |
| `WHATSAPP_LANGUAGE` | the template's language code, e.g. `en_US` (default) |
| `WHATSAPP_API_VERSION` | Graph API version, default `v23.0` |

The code goes in both the body and the button parameter; Meta requires both
([docs](https://developers.facebook.com/docs/whatsapp/business-management-api/authentication-templates/copy-code-button-authentication-templates)).

## Telegram

1. Sign up at [gateway.telegram.org](https://gateway.telegram.org) with a Telegram
   account and add balance.
2. Copy the API token from the account settings.
3. Optional: verify a Telegram channel you own to send codes from it.

| Env | |
|---|---|
| `TELEGRAM_GATEWAY_TOKEN` | the Gateway API token |
| `TELEGRAM_SENDER_USERNAME` | optional verified channel to send from |

otpgate sends its own code (`code`) and `OTP_TTL` as `ttl`, clamped to Telegram's
30–3600 s. It does not use Telegram's own verification check: otpgate verifies the
code itself
([docs](https://core.telegram.org/gateway/api#sendverificationmessage)).

## Viber

Viber has no public API for business messages. You go through a partner, and none
of them is free. This adapter targets **Infobip**, the largest Viber partner, which
has self-serve sign-up and a free trial (sender `IBSelfServe`, verified numbers only).

1. Create an Infobip account and an API key with the `viber-bm:message:send` scope.
2. Register a Viber business sender through Infobip.
3. For production, register the verification text as a **transactional template**.
   Without one, Viber charges it at the promotional rate. The text otpgate sends
   is in `internal/channels/viber.go` (`viberText`, English and Mongolian).

| Env | |
|---|---|
| `INFOBIP_BASE_URL` | your account's host, e.g. `https://xxxxx.api.infobip.com` |
| `INFOBIP_API_KEY` | the API key (sent as `Authorization: App <key>`) |
| `VIBER_SENDER` | the registered sender name |

⚠️ The request follows Infobip's `POST /viber/2/messages` shape. It has not been run
against a live Infobip account yet. Check the first send with `otpgate send` and
`otpgate lookup`.

## Webhook

Use this for any channel otpgate doesn't ship, such as your existing SMS gateway.
otpgate POSTs:

```json
{"id": "0b6f…", "phone": "+97699112233", "code": "482913", "ttl_seconds": 300, "locale": "mn"}
```

with `X-Otpgate-Timestamp` (Unix seconds) and `X-Otpgate-Signature`:
`hex(HMAC-SHA256(WEBHOOK_SECRET, timestamp + "." + raw_body))`. Check the signature
and refuse old timestamps (e.g. older than 5 minutes). The body is a live code.

Answer `2xx` if you accepted it, `422` if this number can never get it, and
anything else for a failure.

| Env | |
|---|---|
| `WEBHOOK_URL` | your endpoint |
| `WEBHOOK_SECRET` | shared secret for the signature |

In Go, `channels.SignWebhook` computes the same signature.

## Writing a new channel

Implement `channels.Channel` (`Name`, `Configured`, `Send`) in one file under
`internal/channels/` and add it to `newRegistry` in `cmd/otpgate/main.go`. Rules:

- Never log the code. Never put it, or a credential, in the `Result` or in an error:
  both are stored.
- Return a `*SendError` with `Unreachable: true` only when the provider's answer is
  about the recipient. A retry can't fix that, so the caller is told to offer
  another channel.
- Test with `httptest`. See `channels_test.go` for the request shape, the error
  mapping and the no-secrets check.
