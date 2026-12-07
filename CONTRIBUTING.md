# Contributing

Thanks for helping. Bug reports, docs fixes and new channels are all welcome.

## Before you start

- For anything bigger than a small fix, open an issue first so we can agree on
  the approach.
- A new channel is one file in `internal/channels/` plus one line in
  `cmd/otpgate/main.go`. Read "Writing a new channel" in
  [docs/channels.md](docs/channels.md) first.

## Development

```bash
make db-up              # Postgres 17 on localhost:5435 (docker compose)
make migrate            # apply migrations
make run                # API on :8080 (uses .env)
make check              # gofmt, go vet, full test suite against Postgres; run before a PR
```

Database tests use `TEST_DATABASE_URL`; `make test-integration` sets it up. Each
test binary gets its own Postgres schema, so packages run in parallel.

## Rules the code relies on

- The code is never logged, stored, or returned. Only its HMAC is kept. Tests
  check that adapters don't leak it, or a token, into what gets stored.
- Never hold a database lock across a provider call: reserve, commit, call,
  settle (`otp.Service.Send`).
- Time comes from `Service.Now`, never `time.Now()` in `internal/otp`.
- `internal/wire` is the public contract. Changing it means updating `client/`,
  `docs/api.md` and `CHANGELOG.md` in the same change.
- Every schema change is a new `internal/database/migrations/000NN_name.sql`.
