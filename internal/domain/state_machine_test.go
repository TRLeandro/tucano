package domain

import (
	"errors"
	"slices"
	"testing"
	"time"
)

func TestApplyCheckMonitoringTransitions(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name         string
		initial      Service
		check        CheckResult
		wantPrev     StatusService
		wantNew      StatusService
		wantFailures int
		wantVersion  string
		wantEvents   []EventType
	}{
		{
			name: "UNKNOWN para UP no primeiro check saudável",
			initial: Service{
				Status:           StatusUnknown,
				FailureThreshold: 3,
			},
			check: CheckResult{
				Healthy:         true,
				LatencyMS:       120,
				DetectedVersion: "v1.0.0",
				CheckedAt:       now,
			},
			wantPrev:     StatusUnknown,
			wantNew:      StatusUp,
			wantFailures: 0,
			wantVersion:  "v1.0.0",
			wantEvents:   nil,
		},
		{
			name: "UNKNOWN para DEGRADED na primeira falha quando threshold > 1",
			initial: Service{
				Status:           StatusUnknown,
				FailureThreshold: 3,
			},
			check: CheckResult{
				Healthy:   false,
				CheckedAt: now,
			},
			wantPrev:     StatusUnknown,
			wantNew:      StatusDegraded,
			wantFailures: 1,
			wantEvents:   nil,
		},
		{
			name: "UNKNOWN para DOWN direto quando threshold == 1",
			initial: Service{
				Status:           StatusUnknown,
				FailureThreshold: 1,
			},
			check: CheckResult{
				Healthy:   false,
				CheckedAt: now,
			},
			wantPrev:     StatusUnknown,
			wantNew:      StatusDown,
			wantFailures: 1,
			wantEvents:   []EventType{EventOpenIncident},
		},
		{
			name: "DEGRADED para DOWN ao atingir N falhas consecutivas abre incidente",
			initial: Service{
				Status:              StatusDegraded,
				FailureThreshold:    3,
				ConsecutiveFailures: 2,
			},
			check: CheckResult{
				Healthy:   false,
				CheckedAt: now,
			},
			wantPrev:     StatusDegraded,
			wantNew:      StatusDown,
			wantFailures: 3,
			wantEvents:   []EventType{EventOpenIncident},
		},
		{
			name: "DOWN continua DOWN sem duplicar evento de incidente",
			initial: Service{
				Status:              StatusDown,
				FailureThreshold:    3,
				ConsecutiveFailures: 3,
			},
			check: CheckResult{
				Healthy:   false,
				CheckedAt: now,
			},
			wantPrev:     StatusDown,
			wantNew:      StatusDown,
			wantFailures: 4,
			wantEvents:   nil,
		},
		{
			name: "UP para DEGRADED por latência alta",
			initial: Service{
				Status:            StatusUp,
				FailureThreshold:  3,
				DegradedLatencyMS: 500,
			},
			check: CheckResult{
				Healthy:   true,
				LatencyMS: 750,
				CheckedAt: now,
			},
			wantPrev:     StatusUp,
			wantNew:      StatusDegraded,
			wantFailures: 0,
			wantEvents:   nil,
		},
		{
			name: "DEGRADED volta para UP quando latência normaliza",
			initial: Service{
				Status:            StatusDegraded,
				FailureThreshold:  3,
				DegradedLatencyMS: 500,
			},
			check: CheckResult{
				Healthy:   true,
				LatencyMS: 200,
				CheckedAt: now,
			},
			wantPrev:     StatusDegraded,
			wantNew:      StatusUp,
			wantFailures: 0,
			wantEvents:   nil,
		},
		{
			name: "DOWN para UP zera falhas e resolve incidente",
			initial: Service{
				Status:              StatusDown,
				FailureThreshold:    3,
				ConsecutiveFailures: 3,
			},
			check: CheckResult{
				Healthy:   true,
				LatencyMS: 100,
				CheckedAt: now,
			},
			wantPrev:     StatusDown,
			wantNew:      StatusUp,
			wantFailures: 0,
			wantEvents:   []EventType{EventResolveIncident},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc := tc.initial
			res := svc.ApplyCheck(tc.check)

			if res.PreviousStatus != tc.wantPrev {
				t.Errorf("PreviousStatus = %q, want %q", res.PreviousStatus, tc.wantPrev)
			}
			if res.NewStatus != tc.wantNew || svc.Status != tc.wantNew {
				t.Errorf("NewStatus = %q (svc.Status = %q), want %q", res.NewStatus, svc.Status, tc.wantNew)
			}
			if svc.ConsecutiveFailures != tc.wantFailures {
				t.Errorf("ConsecutiveFailures = %d, want %d", svc.ConsecutiveFailures, tc.wantFailures)
			}
			if tc.wantVersion != "" && svc.Version != tc.wantVersion {
				t.Errorf("Version = %q, want %q", svc.Version, tc.wantVersion)
			}
			if !slices.Equal(res.Events, tc.wantEvents) {
				t.Errorf("Events = %v, want %v", res.Events, tc.wantEvents)
			}
		})
	}
}

func TestStartDeployErrors(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)

	t.Run("erro se já estiver em deploy", func(t *testing.T) {
		svc := Service{ID: "svc-1", Status: StatusDeploying}
		err := svc.StartDeploy("v2.0.0", 300, now)
		if !errors.Is(err, ErrAlreadyDeploying) {
			t.Fatalf("StartDeploy() err = %v, want %v", err, ErrAlreadyDeploying)
		}
	})

	t.Run("erro se timeout <= 0", func(t *testing.T) {
		svc := Service{ID: "svc-1", Status: StatusUp}
		err := svc.StartDeploy("v2.0.0", 0, now)
		if !errors.Is(err, ErrInvalidTransition) {
			t.Fatalf("StartDeploy() err = %v, want %v", err, ErrInvalidTransition)
		}
	})
}

func TestDeployWithExpectedVersionAndDowntime(t *testing.T) {
	base := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	svc := Service{
		ID:               "svc-1",
		Status:           StatusUp,
		Version:          "v1.0.0",
		FailureThreshold: 1,
	}

	if err := svc.StartDeploy("v1.1.0", 300, base); err != nil {
		t.Fatalf("StartDeploy() unexpected error: %v", err)
	}
	if svc.Status != StatusDeploying || svc.ActiveDeploy == nil {
		t.Fatalf("expected service in DEPLOYING with ActiveDeploy")
	}

	// 1) Versão antiga ainda respondendo OK não fecha o deploy.
	res := svc.ApplyCheck(CheckResult{
		Healthy:         true,
		DetectedVersion: "v1.0.0",
		CheckedAt:       base.Add(2 * time.Second),
	})
	if res.NewStatus != StatusDeploying || len(res.Events) != 0 {
		t.Fatalf("old version should keep DEPLOYING, got status=%q events=%v", res.NewStatus, res.Events)
	}

	// 2) Queda durante o restart NÃO abre incidente e NÃO muda para DOWN.
	failAt := base.Add(5 * time.Second)
	res = svc.ApplyCheck(CheckResult{
		Healthy:   false,
		CheckedAt: failAt,
	})
	if res.NewStatus != StatusDeploying || len(res.Events) != 0 {
		t.Fatalf("failure during deploy should keep DEPLOYING without events, got status=%q events=%v", res.NewStatus, res.Events)
	}

	// 3) Volta saudável com a versão esperada 4s depois -> fecha deploy e calcula downtime = 4000ms.
	recoverAt := failAt.Add(4 * time.Second)
	res = svc.ApplyCheck(CheckResult{
		Healthy:         true,
		DetectedVersion: "v1.1.0",
		CheckedAt:       recoverAt,
	})
	if res.NewStatus != StatusUp || svc.Status != StatusUp {
		t.Fatalf("expected UP after deploy, got %q", res.NewStatus)
	}
	if !slices.Equal(res.Events, []EventType{EventDeploySucceeded}) {
		t.Fatalf("Events = %v, want [%s]", res.Events, EventDeploySucceeded)
	}
	if svc.ActiveDeploy != nil {
		t.Fatalf("expected ActiveDeploy to be nil after completion")
	}
	if svc.Version != "v1.1.0" {
		t.Fatalf("svc.Version = %q, want v1.1.0", svc.Version)
	}
	if res.FinishedDeploy == nil {
		t.Fatalf("expected FinishedDeploy to be populated")
	}
	if res.FinishedDeploy.Status != DeploymentSucceeded {
		t.Fatalf("FinishedDeploy.Status = %q, want %q", res.FinishedDeploy.Status, DeploymentSucceeded)
	}
	if res.FinishedDeploy.DowntimeMS != 4000 {
		t.Fatalf("DowntimeMS = %d, want 4000", res.FinishedDeploy.DowntimeMS)
	}
	if res.FinishedDeploy.PreviousVersion != "v1.0.0" || res.FinishedDeploy.FinalVersion != "v1.1.0" {
		t.Fatalf("versions = (%q -> %q), want (v1.0.0 -> v1.1.0)", res.FinishedDeploy.PreviousVersion, res.FinishedDeploy.FinalVersion)
	}
}

func TestDeployZeroDowntimeWithoutExpectedVersion(t *testing.T) {
	base := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	svc := Service{ID: "svc-1", Status: StatusUp, FailureThreshold: 3}

	if err := svc.StartDeploy("", 300, base); err != nil {
		t.Fatalf("StartDeploy() unexpected error: %v", err)
	}

	// 1º check saudável ainda não conclui (precisa de 2 seguidos).
	res := svc.ApplyCheck(CheckResult{Healthy: true, CheckedAt: base.Add(2 * time.Second)})
	if res.NewStatus != StatusDeploying {
		t.Fatalf("1st healthy check should keep DEPLOYING, got %q", res.NewStatus)
	}

	// 2º check saudável conclui com downtime == 0.
	res = svc.ApplyCheck(CheckResult{Healthy: true, CheckedAt: base.Add(4 * time.Second)})
	if res.NewStatus != StatusUp {
		t.Fatalf("2nd healthy check should finish deploy, got %q", res.NewStatus)
	}
	if res.FinishedDeploy == nil || res.FinishedDeploy.DowntimeMS != 0 {
		t.Fatalf("expected zero-downtime FinishedDeploy, got %+v", res.FinishedDeploy)
	}
}

func TestCancelDeployAndTimeoutDeploy(t *testing.T) {
	base := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)

	t.Run("CancelDeploy fora de deploy retorna ErrNotDeploying", func(t *testing.T) {
		svc := Service{Status: StatusUp}
		if err := svc.CancelDeploy(base); !errors.Is(err, ErrNotDeploying) {
			t.Fatalf("CancelDeploy() err = %v, want %v", err, ErrNotDeploying)
		}
	})

	t.Run("CancelDeploy volta para UNKNOWN", func(t *testing.T) {
		svc := Service{ID: "svc-1", Status: StatusUp}
		_ = svc.StartDeploy("v2.0.0", 300, base)
		if err := svc.CancelDeploy(base.Add(10 * time.Second)); err != nil {
			t.Fatalf("CancelDeploy() unexpected error: %v", err)
		}
		if svc.Status != StatusUnknown || svc.ActiveDeploy != nil {
			t.Fatalf("expected StatusUnknown and nil ActiveDeploy, got status=%q deploy=%v", svc.Status, svc.ActiveDeploy)
		}
	})

	t.Run("TimeoutDeploy fora de deploy retorna ErrNotDeploying", func(t *testing.T) {
		svc := Service{Status: StatusUp}
		if _, err := svc.TimeoutDeploy(base); !errors.Is(err, ErrNotDeploying) {
			t.Fatalf("TimeoutDeploy() err = %v, want %v", err, ErrNotDeploying)
		}
	})

	t.Run("TimeoutDeploy muda para DOWN e dispara eventos", func(t *testing.T) {
		svc := Service{ID: "svc-1", Status: StatusUp}
		_ = svc.StartDeploy("v2.0.0", 60, base)

		res, err := svc.TimeoutDeploy(base.Add(61 * time.Second))
		if err != nil {
			t.Fatalf("TimeoutDeploy() unexpected error: %v", err)
		}
		if res.NewStatus != StatusDown || svc.Status != StatusDown {
			t.Fatalf("expected StatusDown, got %q", res.NewStatus)
		}
		if !slices.Equal(res.Events, []EventType{EventDeployTimeout, EventOpenIncident}) {
			t.Fatalf("Events = %v, want [%s %s]", res.Events, EventDeployTimeout, EventOpenIncident)
		}
		if res.FinishedDeploy == nil || res.FinishedDeploy.Status != DeploymentFailed {
			t.Fatalf("expected FinishedDeploy with status FAILED, got %+v", res.FinishedDeploy)
		}
	})
}
