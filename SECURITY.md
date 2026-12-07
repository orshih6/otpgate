# Security

## Reporting a vulnerability

Please **do not open a public issue** for a security problem. Report it
privately through GitHub's
[private vulnerability reporting](https://github.com/orshih6/otpgate/security/advisories/new).
Include what you found, how to reproduce it, and the impact you expect.

You should get a first reply within a few days. Fixes are released as a patch
version, and the advisory is published once users have had time to upgrade.

## Supported versions

Only the latest minor release receives security fixes while the project is
pre-1.0.

## What the service defends, and how

We treat it as a security bug if any of these is broken.

- **Codes.**
  - 4–8 digits from `crypto/rand`.
  - Stored only as `HMAC-SHA256(CODE_PEPPER, id ‖ code)`, so a database dump
    without the pepper doesn't reveal live codes, and a hash copied to another
    row doesn't verify.
  - Compared in constant time.
  - Never logged and never stored in the provider audit. The `console` channel,
    which prints codes, is refused in production.
- **Guessing.** Each code allows `OTP_MAX_ATTEMPTS` wrong guesses. The attempt is
  counted under a row lock before the comparison, so parallel guesses get no
  extra tries. A code works once and expires after `OTP_TTL`.
- **Sending.** Per-phone cooldown, hourly and daily limits, and an optional
  service-wide hourly ceiling, all checked under a per-phone advisory lock.
- **API keys.** Compared in constant time, through SHA-256 so the comparison
  doesn't depend on key length. Only `X-API-Key` is read.
- **Provider credentials** come from the environment and are never written to the
  database or logs. Adapter errors don't include request URLs, which some
  providers fill with account ids.
- **Webhook channel.** Requests are signed with HMAC-SHA256 over a timestamp and
  the body.

## What is out of scope

- otpgate trusts its caller. Anyone with an API key can send codes to any number.
  Keep keys on your server, and decide in your own backend who may ask for a code.
- Proving that someone owns a number is only as strong as the channel. A code
  sent through a messaging app proves control of that app's account on the
  number.
