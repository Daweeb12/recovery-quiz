package internal

import "errors"

var (
	// Quiz validation errors
	ErrInvalidQuizConfig  = errors.New("invalid quiz YAML configuration")
	ErrEmptyAnswers       = errors.New("at least 8 answers are required")
	ErrUnexpectedQuestion = errors.New("unexpected question for current DAG path")
	ErrUnknownQuestion    = errors.New("unknown question id")
	ErrInvalidOption      = errors.New("invalid option id for question")
	ErrEarlyTermination   = errors.New("quiz path terminated before the end of the DAG")
	ErrPathNotTerminated  = errors.New("quiz path did not reach a terminal question")

	// User & storage errors
	ErrInvalidUserID        = errors.New("invalid userId: must be 1-64 alphanumeric, hyphen, or underscore characters")
	ErrInvalidObjectKey     = errors.New("invalid object key")
	ErrObjectNotFound       = errors.New("object not found")
	ErrInvalidEncryptionKey = errors.New("invalid encryption key: must be 32 bytes (AES-256)")
	ErrDecryptionFailed     = errors.New("failed to decrypt object payload")

	// API errors
	ErrInvalidRequestBody = errors.New("invalid JSON request body")
	ErrMissingSession     = errors.New("missing or invalid session token")
	ErrForbiddenSession   = errors.New("session does not match requested userId")
)
