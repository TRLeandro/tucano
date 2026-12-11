package domain

import "errors"

var (
	ErrInvalidService    = errors.New("invalid service")
	ErrInvalidTransition = errors.New("invalid transition")
	ErrAlreadyDeploying  = errors.New("already deploying")
	ErrNotDeploying      = errors.New("not deploying")
	ErrDeploymentFailure = errors.New("deployment failed")
	ErrNotFound          = errors.New("not found")
	ErrExistingUser      = errors.New("this user already exists")
)
