// Package client contains the shared Wo Bin API model: the types the API
// speaks, used by the Go CLI, the server, and the server's integration tests.
package client

import "strings"

// Status is the work-location status for a day.
type Status string

// The four known statuses (see docs/api.md).
const (
	StatusHome     Status = "home"
	StatusOffice   Status = "office"
	StatusVacation Status = "vacation"
	StatusSick     Status = "sick"
)

// Valid reports whether s is one of the four known statuses.
func (s Status) Valid() bool {
	switch s {
	case StatusHome, StatusOffice, StatusVacation, StatusSick:
		return true
	}
	return false
}

// ParseStatus lower-cases and trims s into a Status (no validation).
func ParseStatus(s string) Status {
	return Status(strings.ToLower(strings.TrimSpace(s)))
}

// Day is one entry: a date (ISO YYYY-MM-DD) and its status.
type Day struct {
	Date   string `json:"date"`
	Status Status `json:"status"`
}

// Range expands to every calendar day from From to To (inclusive).
type Range struct {
	From            string `json:"from"`
	To              string `json:"to"`
	Status          Status `json:"status"`
	IncludeWeekends bool   `json:"includeWeekends"`
}

// BulkRequest carries explicit days and/or ranges for the bulk endpoint.
type BulkRequest struct {
	Days   []Day   `json:"days,omitempty"`
	Ranges []Range `json:"ranges,omitempty"`
}

// BulkResponse is returned by the bulk endpoint.
type BulkResponse struct {
	Applied int `json:"applied"`
	Skipped int `json:"skipped"`
}

// UserView is the /api/v1/me response body.
type UserView struct {
	ID    int64  `json:"id"`
	Email string `json:"email"`
	Name  string `json:"name"`
}
