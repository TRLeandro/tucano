package domain

import "time"

type Deployment struct {
	ID              string
	ServiceID       string
	PreviousVersion string
	FinalVersion    string
	Status          StatusDeployment
	ExpectedVersion string
	HealthyStreak   int
	TimeoutSeconds  int
	DowntimeMS      int
	FirstFailuredAt *time.Time
	StartedAt       time.Time
	FinishedAt      *time.Time
}
