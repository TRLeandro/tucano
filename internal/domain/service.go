package domain

import (
	"fmt"
	"net/url"
	"strings"
	"time"
)

type Service struct {
	ID                  string
	Name                string
	UserID              string
	Status              StatusService
	ExpectedStatusCode  int
	ActiveDeploy        *Deployment
	URL                 string
	IntervalSeconds     int
	TimeoutMS           int
	DegradedLatencyMS   int
	FailureThreshold    int
	ConsecutiveFailures int
	WebhookURL          string
	Version             string
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

func (s Service) Validate() error {
	if strings.TrimSpace(s.Name) == "" {
		return fmt.Errorf("%w: name is required", ErrInvalidService)
	}

	if s.IntervalSeconds <= 0 {
		return fmt.Errorf("%w: interval seconds must be greater than 0", ErrInvalidService)
	}

	if s.TimeoutMS <= 0 {
		return fmt.Errorf("%w: timeout miliseconds must be greater or equals to 0", ErrInvalidService)
	}

	if s.FailureThreshold < 1 {
		return fmt.Errorf("%w: failure threshold must be greater than 1", ErrInvalidService)
	}

	if s.DegradedLatencyMS < 0 {
		return fmt.Errorf("%w: degraded latency must be greater than 0", ErrInvalidService)
	}

	if s.ExpectedStatusCode < 100 || s.ExpectedStatusCode > 599 {
		return fmt.Errorf("%w: expected status code must be between 100 and 599", ErrInvalidService)
	}

	u, err := url.Parse(s.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("%w: url must be a valid http or https URL", ErrInvalidService)
	}

	return nil
}
