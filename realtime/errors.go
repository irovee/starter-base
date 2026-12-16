package realtime

import "errors"

var (
	ErrMissingScope     = errors.New("realtime tenant and actor scope are required")
	ErrInvalidTopic     = errors.New("realtime topic is invalid")
	ErrInvalidEnvelope  = errors.New("realtime envelope is invalid")
	ErrConnectionClosed = errors.New("realtime connection is closed")
)
