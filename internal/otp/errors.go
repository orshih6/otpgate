package otp

import (
	"errors"
	"net/http"
)

// Error is a refusal the caller can act on. Its Code is part of the public
// contract (docs/api.md); Message is for humans and may change.
type Error struct {
	Status  int
	Code    string
	Message string
	// RetryAfter is set on rate_limited: seconds until a send is allowed.
	RetryAfter int
	// AttemptsLeft is set on invalid_code.
	AttemptsLeft *int
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// AsError unwraps a service refusal.
func AsError(err error) (*Error, bool) {
	var e *Error
	ok := errors.As(err, &e)
	return e, ok
}

func refuse(status int, code, msg string) *Error {
	return &Error{Status: status, Code: code, Message: msg}
}

var (
	errInvalidPhone    = refuse(http.StatusBadRequest, "invalid_phone", "phone must be E.164, e.g. +97699112233")
	errInvalidLocale   = refuse(http.StatusBadRequest, "invalid_locale", "locale must look like en or mn-MN")
	errInvalidCodeForm = refuse(http.StatusBadRequest, "invalid_code", "code must be 4-8 digits")
	errNoActiveCode    = refuse(http.StatusNotFound, "no_active_code", "no code is waiting to be verified for this phone")
	errExpired         = refuse(http.StatusGone, "expired", "the code has expired; send a new one")
	errTooManyAttempts = refuse(http.StatusTooManyRequests, "too_many_attempts", "too many wrong codes; send a new one")
)

func unknownChannel(name string) *Error {
	return refuse(http.StatusBadRequest, "unknown_channel", "no channel named "+name)
}

func channelNotConfigured(name string) *Error {
	return refuse(http.StatusUnprocessableEntity, "channel_not_configured", name+" is not set up in this deployment")
}

func rateLimited(window string, retryAfter int) *Error {
	e := refuse(http.StatusTooManyRequests, "rate_limited", "too many codes sent ("+window+")")
	e.RetryAfter = retryAfter
	return e
}

func wrongCode(left int) *Error {
	e := refuse(http.StatusBadRequest, "invalid_code", "the code is not correct")
	e.AttemptsLeft = &left
	return e
}
