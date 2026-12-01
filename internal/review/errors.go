package review

import (
	"fmt"
	"strings"
)

// Error is one structured reviewed-reading rejection. Every code is stable: the
// CLI and an Agent branch on it, and the process exits 3.
type Error struct {
	Code    string   `json:"code"`
	Path    string   `json:"path,omitempty"`
	Message string   `json:"message"`
	Hint    string   `json:"hint,omitempty"`
	Details []string `json:"details,omitempty"`
}

func (e *Error) Error() string {
	if e == nil {
		return "review record rejected"
	}
	location := e.Path
	if location == "" {
		location = "review-record"
	}
	return fmt.Sprintf("%s (%s): %s", e.Code, location, e.Message)
}

// ErrorCode is the stable structured code consumed by the CLI.
func (e *Error) ErrorCode() string { return e.Code }

// Errors aggregates every rejection of one record so a single run reports the
// whole repair surface rather than the first offender.
type Errors struct {
	Errors []*Error
}

func (e *Errors) Error() string {
	if e == nil || len(e.Errors) == 0 {
		return "review record rejected"
	}
	parts := make([]string, 0, len(e.Errors))
	for _, item := range e.Errors {
		parts = append(parts, item.Error())
	}
	return strings.Join(parts, "; ")
}

// ErrorCode returns the first structured code so a CLI envelope stays stable.
func (e *Errors) ErrorCode() string {
	if e == nil || len(e.Errors) == 0 {
		return "INVALID_REVIEW_RECORD"
	}
	return e.Errors[0].Code
}

// Unwrap exposes every rejection to errors.As/errors.Is callers.
func (e *Errors) Unwrap() []error {
	if e == nil {
		return nil
	}
	out := make([]error, 0, len(e.Errors))
	for _, item := range e.Errors {
		out = append(out, item)
	}
	return out
}

func newError(code, path, message, hint string, details ...string) *Error {
	return &Error{Code: code, Path: path, Message: message, Hint: hint, Details: details}
}

// collector accumulates findings in deterministic order.
type collector struct {
	items []*Error
}

func (c *collector) add(code, path, message, hint string, details ...string) {
	c.items = append(c.items, newError(code, path, message, hint, details...))
}

// err returns nil for a clean record, or the aggregated rejection.
func (c *collector) err() error {
	if len(c.items) == 0 {
		return nil
	}
	if len(c.items) == 1 {
		return c.items[0]
	}
	return &Errors{Errors: c.items}
}
