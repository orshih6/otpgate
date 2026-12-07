# HTTP API

Every route except `/healthz` and `/readyz` needs the header `X-API-Key` with one
of the keys in `API_KEYS`. Bodies are JSON. Unknown fields are refused with
`400 invalid_json`, so a typo is reported instead of silently ignored.

⚠️ **Call otpgate from your backend, never from a phone or a browser.** The API key
can send codes to any number, which costs money, so it must never ship inside an app.
Your backend decides who may ask for a code, and then calls otpgate.

## Errors

Every error has the same shape. `code` is the stable part of the contract; `message`
is for people and may change.

```json
{"error": {"code": "rate_limited", "message": "too many codes sent (cooldown)", "retry_after": 42, "request_id": "…"}}
```

| Status | `code` | When | What to do |
|---|---|---|---|
| 400 | `invalid_json` | body is not JSON, or has an unknown field | fix the request |
| 400 | `invalid_phone` | phone is not E.164 (`+97699112233`) | normalise before calling |
| 400 | `invalid_locale` | locale is not like `en` / `mn-MN` | |
| 400 | `unknown_channel` | no such channel | use one from `GET /channels` |
| 400 | `invalid_code` | wrong code; `attempts_left` says how many tries remain. Also a code that is not 4–8 digits (no `attempts_left`, no attempt spent) | let the person try again |
| 401 | `unauthorized` | missing or unknown key | |
| 404 | `no_active_code` | nothing waiting for this phone (never sent, already used, replaced, or locked) | send a new code |
| 410 | `expired` | the code's time ran out | send a new code |
| 422 | `channel_not_configured` | channel exists but this deployment has no credentials for it | |
| 422 | `recipient_unreachable` | the provider says this number cannot get codes there (e.g. no Telegram account) | offer another channel |
| 429 | `rate_limited` | a send limit was hit; `retry_after` seconds, also in the `Retry-After` header | wait, or tell the person when |
| 429 | `too_many_attempts` | the last allowed wrong guess; the code is now locked | send a new code |
| 502 | `provider_failed` | the provider refused or could not be reached | retry later or offer another channel |

## `GET /channels`

The channels this deployment can send on, in the order to show them.

```json
{"channels": ["whatsapp", "telegram", "viber"]}
```

## `POST /otp/send`

```json
{"phone": "+97699112233", "channel": "telegram", "locale": "mn"}
```

`locale` is optional. Only channels whose text otpgate writes use it (Viber). WhatsApp
uses your approved template's language, and Telegram writes the message in the
person's own Telegram language.

`201`:

```json
{
  "id": "0b6f…",
  "phone": "+97699112233",
  "channel": "telegram",
  "status": "sent",
  "expires_at": "2026-10-19T12:05:00Z",
  "resend_after": "2026-10-19T12:01:00Z"
}
```

`sent` means the provider **accepted** the message, not that the phone has shown
it. Sending a new code replaces the previous one, but only after the new one is
accepted: if a resend fails, the code the person already has keeps working.

## `POST /otp/verify`

```json
{"phone": "+97699112233", "code": "482913"}
```

`200`:

```json
{"verified": true, "id": "0b6f…", "phone": "+97699112233", "channel": "telegram", "verified_at": "2026-10-19T12:01:12Z"}
```

A code works once. Each wrong guess uses one of `OTP_MAX_ATTEMPTS`. Parallel guesses
are counted one by one, so sending many at the same moment gets no extra tries.

## Limits

All per phone unless noted, counted from the stored rows. A send that the
provider refused does not count. `0` turns a limit off.

| Env | Default | |
|---|---|---|
| `OTP_TTL` | `5m` | how long a code works (30s–1h) |
| `OTP_CODE_LENGTH` | `6` | 4–8 |
| `OTP_MAX_ATTEMPTS` | `5` | wrong guesses before the code locks |
| `SEND_COOLDOWN` | `60s` | minimum gap between two sends |
| `SEND_HOURLY_LIMIT` | `5` | sends in any rolling hour |
| `SEND_DAILY_LIMIT` | `10` | sends in any rolling 24 hours |
| `SEND_GLOBAL_HOURLY_LIMIT` | `0` | sends across ALL phones per hour: a ceiling on spend if a key leaks |

## Health

`GET /healthz` is always `200` while the process runs. `GET /readyz` is `200` when
the database answers, `503` otherwise.
