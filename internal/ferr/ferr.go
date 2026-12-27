package ferr

import "fmt"

// Kind classifies a dispatcher error for callers and exit codes.
type Kind string

const (
	// KindUsage is an unknown command, flag, or missing argument.
	KindUsage Kind = "usage"
	// KindConfig is an unknown, misplaced, or invalid setting.
	KindConfig Kind = "config"
	// KindNotFound is a missing file, instance, or program.
	KindNotFound Kind = "not_found"
	// KindIO is a filesystem or process I/O failure.
	KindIO Kind = "io"
	// KindProcess is a failed external program.
	KindProcess Kind = "process"
	// KindConflict is an ambiguous instance or inconsistent state.
	KindConflict Kind = "conflict"
)

// Error is a typed dispatcher error.
type Error struct {
	Kind    Kind
	Message string
	Err     error
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	if e.Err != nil {
		return e.Message + ": " + e.Err.Error()
	}
	return e.Message
}

func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// New returns a typed error with no cause.
func New(kind Kind, message string) *Error {
	return &Error{Kind: kind, Message: message}
}

// Wrap returns a typed error that keeps the cause.
func Wrap(kind Kind, message string, err error) *Error {
	return &Error{Kind: kind, Message: message, Err: err}
}

// Configf returns a configuration error.
func Configf(format string, args ...any) *Error {
	return New(KindConfig, fmt.Sprintf(format, args...))
}

// IsKind reports whether err is a typed error of kind.
func IsKind(err error, kind Kind) bool {
	var typed *Error
	if !asError(err, &typed) {
		return false
	}
	return typed.Kind == kind
}

func asError(err error, target **Error) bool {
	if err == nil {
		return false
	}
	typed, ok := err.(*Error)
	if !ok {
		return false
	}
	*target = typed
	return true
}
