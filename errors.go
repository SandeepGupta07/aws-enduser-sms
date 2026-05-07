package awssms

import "errors"

var (
	// ErrInvalidConfig is returned when required configuration fields are missing or invalid.
	ErrInvalidConfig = errors.New("invalid configuration")

	// ErrInvalidPhone is returned when the phone number is not valid E.164 format.
	ErrInvalidPhone = errors.New("invalid phone number: must be E.164 format (e.g. +919876543210)")

	// ErrSendFailed is returned when the AWS API rejects the request or returns a non-2xx status.
	ErrSendFailed = errors.New("SMS send failed")
)
