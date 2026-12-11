package domain

import "time"

type Incident struct {
	ID         string
	ServiceID  string
	Reason     string
	StartedAt  time.Time
	ResolvedAt *time.Time
}
