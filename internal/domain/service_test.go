package domain

import (
	"errors"
	"testing"
)

func TestServiceValidate(t *testing.T) {
	tests := []struct {
		name    string
		service Service
		wantErr error
	}{
		{
			name: "serviço válido",
			service: Service{
				Name: "API", URL: "https://api.exemplo.com/health",
				IntervalSeconds: 30, TimeoutMS: 2000,
				FailureThreshold: 3, ExpectedStatusCode: 200,
			},
			wantErr: nil,
		},
		{
			name: "nome vazio",
			service: Service{
				Name: "   ", URL: "https://api.exemplo.com",
				IntervalSeconds: 30, TimeoutMS: 2000,
				FailureThreshold: 3, ExpectedStatusCode: 200,
			},
			wantErr: ErrInvalidService,
		},
		{
			name: "interval seconds igual a zero",
			service: Service{
				Name: "API", URL: "https://api.exemplo.com",
				IntervalSeconds: 0, TimeoutMS: 2000,
				FailureThreshold: 3, ExpectedStatusCode: 200,
			},
			wantErr: ErrInvalidService,
		},
		{
			name: "timeout milisseconds menor que zero",
			service: Service{
				Name: "API", URL: "https://api.exemplo.com",
				IntervalSeconds: 30, TimeoutMS: -1000,
				FailureThreshold: 3, ExpectedStatusCode: 200,
			},
			wantErr: ErrInvalidService,
		},
		{
			name: "failure threshold menor que um",
			service: Service{
				Name: "API", URL: "https://api.exemplo.com",
				IntervalSeconds: 30, TimeoutMS: 2000,
				FailureThreshold: 0, ExpectedStatusCode: 200,
			},
			wantErr: ErrInvalidService,
		},
		{
			name: "degraded latency milisseconds menor que zero",
			service: Service{
				Name: "API", URL: "https://api.exemplo.com",
				IntervalSeconds: 30, TimeoutMS: 2000,
				FailureThreshold: 3, ExpectedStatusCode: 200,
				DegradedLatencyMS: -1000,
			},
			wantErr: ErrInvalidService,
		},
		{
			name: "expected status code inválido",
			service: Service{
				Name: "API", URL: "https://api.exemplo.com",
				IntervalSeconds: 30, TimeoutMS: 2000,
				FailureThreshold: 3, ExpectedStatusCode: 80,
			},
			wantErr: ErrInvalidService,
		},
		{
			name: "URL inválida",
			service: Service{
				Name: "API", URL: "urlinvalida.com.br",
				IntervalSeconds: 30, TimeoutMS: 2000,
				FailureThreshold: 3, ExpectedStatusCode: 200,
			},
			wantErr: ErrInvalidService,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.service.Validate()
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Validate() err = %v, want %v", err, tc.wantErr)
			}
		})
	}
}
