package domain

type StatusService string

const (
	StatusUnknown   StatusService = "UNKNOWN"
	StatusUp        StatusService = "UP"
	StatusDegraded  StatusService = "DEGRADED"
	StatusDown      StatusService = "DOWN"
	StatusDeploying StatusService = "DEPLOYING"
)

type StatusDeployment string

const (
	DeploymentInProgress StatusDeployment = "IN_PROGRESS"
	DeploymentSucceeded  StatusDeployment = "SUCCEEDED"
	DeploymentFailed     StatusDeployment = "FAILED"
	DeploymentCanceled   StatusDeployment = "CANCELED"
)

func (s StatusService) IsValid() bool {
	switch s {
	case StatusUnknown, StatusUp, StatusDown, StatusDegraded, StatusDeploying:
		return true
	default:
		return false
	}
}

func (s StatusDeployment) IsValid() bool {
	switch s {
	case DeploymentInProgress, DeploymentSucceeded, DeploymentFailed, DeploymentCanceled:
		return true
	default:
		return false
	}
}
