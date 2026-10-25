package gitlab

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
)

// APIError is a GitLab response that reports a failure: a non-2xx HTTP
// status, or top-level GraphQL errors (StatusCode 200, GraphQL true).
type APIError struct {
	StatusCode int
	GraphQL    bool
	Message    string
}

func (e *APIError) Error() string {
	if e.GraphQL && e.StatusCode == http.StatusOK {
		return e.Message
	}
	return fmt.Sprintf("HTTP %d: %s", e.StatusCode, e.Message)
}

// MutationError is a GraphQL mutation that GitLab executed but rejected, with
// the validation messages from its "errors" field. It concerns the submitted
// work item only.
type MutationError struct {
	Operation string
	Messages  []string
}

func (e *MutationError) Error() string {
	return e.Operation + ": " + strings.Join(e.Messages, "; ")
}

// NotFoundError reports GitLab metadata that a work item refers to but that
// does not exist in the target namespace, such as a label or a user.
type NotFoundError struct {
	Kind  string // "label", "user", "status", "work item type", "namespace"
	Name  string
	Scope string // optional, e.g. `project "acme/api"`
	// SimilarName is an existing name that differs only by case, if any.
	SimilarName string
}

func (e *NotFoundError) Error() string {
	msg := fmt.Sprintf("gitlab %s %q not found", e.Kind, e.Name)
	if e.Scope != "" {
		msg += " in " + e.Scope
	}
	if e.SimilarName != "" {
		msg += fmt.Sprintf(" (%q exists; %ss are case-sensitive)", e.SimilarName, e.Kind)
	}
	return msg
}

// IsUnauthorized reports whether GitLab rejected the credentials. Every
// further call would fail the same way.
func IsUnauthorized(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusUnauthorized
}

// IsTransient reports errors that a later attempt may not hit: transport
// failures, timeouts, rate limiting and GitLab server errors.
func IsTransient(err error) bool {
	if err == nil {
		return false
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode == http.StatusTooManyRequests || apiErr.StatusCode >= 500
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	return errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF)
}
