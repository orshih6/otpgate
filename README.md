# otpgate

**Phone verification codes over WhatsApp, Telegram and Viber, as one small Go
service.**

Your backend asks otpgate to send a code to a phone through the app the person
chose. Later it asks otpgate whether the code they typed is right. otpgate
creates the code, stores only its hash, delivers it, and enforces expiry, attempt
limits and send limits. Your backend never sees or stores the code.

> **Status: v0.1, early.** The core and the WhatsApp and Telegram adapters
> follow the providers' documented APIs and are covered by tests. The Viber
> (Infobip) adapter has not been tried against a live account yet. Pin a version
> and read the [changelog](CHANGELOG.md) before upgrading.

## Why messaging apps

An SMS costs money, often arrives late, and in many countries you need a contract
with each carrier. Most people already have WhatsApp, Telegram or Viber on the
same number, and these apps deliver within seconds. Each app has an official,
paid API for exactly this: WhatsApp's Authentication templates, the Telegram
Gateway, and Viber Business Messages through a partner. otpgate puts the three
behind one API. You can add your SMS gateway as a fourth channel through a
signed [webhook](docs/channels.md#webhook).

## What you get

- **Send + verify.** `POST /otp/send` and `POST /otp/verify`. Codes come from
  `crypto/rand`, are stored as HMAC-SHA256 bound to their row, and are compared in
  constant time.
- **Limits in the box.** A cooldown, plus hourly and daily caps per phone, an
  optional ceiling across all phones, and a wrong-guess limit per code. All of
  them are counted in Postgres under locks, so parallel requests cannot get past
  them. A send the provider refused does not count.
- **Safe resends.** A new code replaces the old one only after the provider has
  accepted it.
- **Honest errors.** `recipient_unreachable` (for example, no Telegram account),
  `rate_limited` with `retry_after`, `invalid_code` with `attempts_left`. Your app
  can always say what to do next ([full list](docs/api.md#errors)).
- **An audit trail.** Every send keeps the provider's answer, with secrets
  removed. `otpgate lookup +976…` shows what happened.
- **One binary.** Postgres is the only dependency. Migrations are embedded, and
  the image is distroless.

## Quick start

```bash
make db-up                  # Postgres 17 on localhost:5435
cp .env.example .env        # console channel on: codes print to the log
make migrate
make run                    # :8080

curl -s localhost:8080/otp/send -H 'X-API-Key: change-me-local-api-key' \
  -d '{"phone":"+97699112233","channel":"console"}'
# the code appears in the server log
curl -s localhost:8080/otp/verify -H 'X-API-Key: change-me-local-api-key' \
  -d '{"phone":"+97699112233","code":"<code>"}'
```

Then set up a real channel: [docs/channels.md](docs/channels.md).

## Use it from Go

```go
import "github.com/orshih6/otpgate/client"

c := client.New("http://otpgate:8080", os.Getenv("OTPGATE_API_KEY"))
_, err := c.Send(ctx, client.SendRequest{Phone: "+97699112233", Channel: "telegram"})
// …the person types the code…
ok, err := c.Verify(ctx, client.VerifyRequest{Phone: "+97699112233", Code: typed})
var e *client.Error
if errors.As(err, &e) && e.Code == "invalid_code" { /* e.AttemptsLeft */ }
```

From any other language it's two JSON calls: [docs/api.md](docs/api.md).

## Commands

```
otpgate serve                                  the HTTP API
otpgate migrate [up|down|status]
otpgate channels                               which channels this environment can send on
otpgate send --phone +976… --channel telegram --send     a real send (refuses without --send)
otpgate lookup <phone|id> [--limit 20]         read-only history for a phone or one send
```

## Deploy

One container and a Postgres database. Production needs `APP_ENV=production`,
`API_KEYS` and a 32+ character `CODE_PEPPER`. Run `otpgate migrate` before each
rollout. Example: [deploy/kubernetes](deploy/kubernetes/README.md).
`docker compose --profile full up` runs everything locally.

## Security

The API key can send codes to any number, so keep it on your server. See
[SECURITY.md](SECURITY.md) for what the service defends and how to report a problem.

## License

Apache-2.0
