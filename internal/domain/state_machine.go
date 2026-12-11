package domain

import (
	"fmt"
	"time"
)

type EventType string

const (
	EventOpenIncident    EventType = "OPEN_INCIDENT"
	EventResolveIncident EventType = "RESOLVE_INCIDENT"
	EventDeploySucceeded EventType = "DEPLOY_SUCCEEDED"
	EventDeployTimeout   EventType = "DEPLOY_TIMEOUT"
)

type TransitionResult struct {
	PreviousStatus StatusService
	NewStatus      StatusService
	Events         []EventType
	FinishedDeploy *Deployment
}

func (s *Service) StartDeploy(expectedVersion string, timeoutSeconds int, now time.Time) error {
	if s.Status == StatusDeploying {
		return fmt.Errorf("%w: this service is already deploying", ErrAlreadyDeploying)
	}

	if timeoutSeconds <= 0 {
		return fmt.Errorf("%w: timeout must be greater than 0", ErrInvalidTransition)
	}

	s.ActiveDeploy = &Deployment{
		ServiceID:       s.ID,
		Status:          DeploymentInProgress,
		PreviousVersion: s.Version,
		ExpectedVersion: expectedVersion,
		TimeoutSeconds:  timeoutSeconds,
		StartedAt:       now,
	}

	s.Status = StatusDeploying
	s.ConsecutiveFailures = 0

	return nil
}

func (s *Service) CancelDeploy(now time.Time) error {
	if s.Status != StatusDeploying || s.ActiveDeploy == nil {
		return fmt.Errorf("%w: this service is not deploying now", ErrNotDeploying)
	}

	s.ActiveDeploy.Status = DeploymentCanceled
	s.ActiveDeploy.FinishedAt = &now
	s.ActiveDeploy = nil
	s.Status = StatusUnknown
	s.ConsecutiveFailures = 0

	return nil
}

func (s *Service) TimeoutDeploy(now time.Time) (TransitionResult, error) {
	if s.Status != StatusDeploying || s.ActiveDeploy == nil {
		return TransitionResult{}, ErrNotDeploying
	}

	prevStatus := s.Status
	finished := s.ActiveDeploy
	finished.Status = DeploymentFailed
	finished.FinishedAt = &now
	s.ActiveDeploy = nil
	s.Status = StatusDown

	return TransitionResult{
			PreviousStatus: prevStatus,
			NewStatus:      s.Status,
			Events:         []EventType{EventDeployTimeout, EventOpenIncident},
			FinishedDeploy: finished},
		nil
}

func (s *Service) ApplyCheck(check CheckResult) TransitionResult {
	if s.Status == StatusDeploying && s.ActiveDeploy != nil {
		return s.applyCheckDuringDeploy(check)
	}

	prevStatus := s.Status
	var events []EventType

	if check.Healthy {
		s.ConsecutiveFailures = 0
		if check.DetectedVersion != "" {
			s.Version = check.DetectedVersion
		}
		if s.DegradedLatencyMS > 0 && check.LatencyMS > s.DegradedLatencyMS {
			s.Status = StatusDegraded
		} else {
			s.Status = StatusUp
		}
		if prevStatus == StatusDown {
			events = append(events, EventResolveIncident)
		}
	} else {
		s.ConsecutiveFailures++
		if s.ConsecutiveFailures >= s.FailureThreshold {
			s.Status = StatusDown
			if prevStatus != StatusDown {
				events = append(events, EventOpenIncident)
			}
		} else {
			s.Status = StatusDegraded
		}
	}

	return TransitionResult{
		PreviousStatus: prevStatus,
		NewStatus:      s.Status,
		Events:         events,
	}
}

func (s *Service) applyCheckDuringDeploy(check CheckResult) TransitionResult {
	if !check.Healthy {
		s.ActiveDeploy.HealthyStreak = 0
		if s.ActiveDeploy.FirstFailuredAt == nil {
			t := check.CheckedAt
			s.ActiveDeploy.FirstFailuredAt = &t
		}
		return TransitionResult{
			PreviousStatus: StatusDeploying,
			NewStatus:      StatusDeploying,
		}
	}

	if check.Healthy {
		if s.ActiveDeploy.FirstFailuredAt != nil && s.ActiveDeploy.DowntimeMS == 0 {
			s.ActiveDeploy.DowntimeMS = int(check.CheckedAt.Sub(*s.ActiveDeploy.FirstFailuredAt).Milliseconds())
		}

		const deployReadyStreak = 2
		ready := false

		if s.ActiveDeploy.ExpectedVersion != "" {
			ready = check.DetectedVersion == s.ActiveDeploy.ExpectedVersion
		} else {
			s.ActiveDeploy.HealthyStreak++
			ready = s.ActiveDeploy.HealthyStreak >= deployReadyStreak
		}

		if !ready {
			return TransitionResult{
				PreviousStatus: StatusDeploying,
				NewStatus:      StatusDeploying,
			}
		}
	}

	finished := s.ActiveDeploy
	t := check.CheckedAt

	finished.Status = DeploymentSucceeded
	finished.FinishedAt = &t
	finished.FinalVersion = check.DetectedVersion

	if check.DetectedVersion != "" {
		s.Version = check.DetectedVersion
	}

	s.ActiveDeploy = nil
	s.Status = StatusUp
	s.ConsecutiveFailures = 0

	return TransitionResult{
		PreviousStatus: StatusDeploying,
		NewStatus:      StatusUp,
		Events:         []EventType{EventDeploySucceeded},
		FinishedDeploy: finished,
	}

}
