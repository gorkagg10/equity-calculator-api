package service

import "errors"

// ErrIdempotencyConflict means the portfolio's key was used with different
// normalized execution data.
var ErrIdempotencyConflict = errors.New("idempotency key already used with different transaction content")
