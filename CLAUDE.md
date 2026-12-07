# CLAUDE.md

otpgate: a single-tenant Go service that sends phone verification codes over
WhatsApp (Cloud API), Telegram (Gateway API), Viber (Infobip), a signed webhook,
or the log (console, dev only), and verifies them. Open source under
`github.com/orshih6/otpgate`. Same shape as `~/myinternal/billing`.

`docs/api.md` is the integrator contract; `docs/channels.md` is provider setup.

## Commands

```bash
make db-up              # Postgres 17 on localhost:5435
make migrate            # schema (never runs on server start)
make run                # serve with .env loaded (see .env.example)
make test               # unit only; DB tests skip
make test-integration   # full suite against Postgres (creates otpgate_test)
make check              # fmt + vet + full suite — run before finishing work
go run ./cmd/otpgate lookup +97699112233    # read-only history
```

## Layout

- `cmd/otpgate` — one binary: `serve`, `migrate`, `channels`, `send` (gated `--send`), `lookup`, `version`. `newRegistry` lists channels in display order.
- `internal/otp` — the core. `Send` reserves a pending row under a per-phone advisory lock, commits, calls the provider OUTSIDE the transaction, then settles. `Verify` locks the newest live row and counts the attempt before comparing. Time from `Service.Now`.
- `internal/channels` — `Channel` interface, one file per provider. `SendError{Unreachable}` means "the recipient can't get it" (422), anything else is 502.
- `internal/api` — chi router; handlers decode → service → encode.
- `internal/wire` — the public JSON shapes. Changing one changes the contract: update `client/`, `docs/api.md`, `CHANGELOG.md`.
- `internal/database/migrations` — goose SQL, embedded.
- `client/` — public Go client with its own wire types; `client_test.go` is the contract test against the real router.

## Invariants

- The code is never logged, stored or returned; only its HMAC (bound to the row id) is kept. Adapter tests assert neither the code nor the token reaches the stored response or error.
- Never hold a DB lock across a provider call.
- A failed send does not count against limits, and a new code supersedes old ones only once accepted.
- `console` is never registered when `APP_ENV=production`.
- Phone numbers are E.164 only; normalising is the caller's job.
