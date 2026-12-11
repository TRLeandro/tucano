package domain

import "time"

type CheckResult struct {
	ID               string
	ServiceID        string
	StatusCode       int
	LatencyMS        int
	Healthy          bool
	DetectedVersion  string
	TLSDaysRemaining int
	ErrorMessage     string
	CheckedAt        time.Time
}
