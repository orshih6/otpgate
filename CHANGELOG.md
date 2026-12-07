# Changelog

All notable changes are listed here. The project follows semantic versioning;
before 1.0 a minor version may change the API, and this file says how.

## v0.1.0 — unreleased

- `POST /otp/send`, `POST /otp/verify`, `GET /channels`, `/healthz`, `/readyz`.
- Channels: WhatsApp (Cloud API, Authentication template), Telegram (Gateway API),
  Viber (Infobip), signed webhook, console (development only).
- Per-phone cooldown, hourly and daily limits; optional service-wide hourly limit;
  wrong-guess limit per code.
- CLI: `serve`, `migrate`, `channels`, `send`, `lookup`, `version`.
- Go client in `client/`.
