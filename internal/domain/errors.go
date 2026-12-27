package domain

import "errors"

// Sentinel errors shared across storage, service, and HTTP transport layers.
var (
	ErrNotFound     = errors.New("resource not found")
	ErrConflict     = errors.New("resource conflict")
	ErrUnauthorized = errors.New("unauthorized")
	ErrForbidden    = errors.New("forbidden")
	ErrValidation   = errors.New("validation failed")
	ErrLocked       = errors.New("resource locked")
	ErrRateLimited  = errors.New("rate limit exceeded")
)
