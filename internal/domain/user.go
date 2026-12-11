package domain

import "time"

type User struct {
	ID           string
	Email        string
	PasswordHash string
	Username     string
	CreatedAt    time.Time
	UpdatedAt    time.Time
	Version      string
}
