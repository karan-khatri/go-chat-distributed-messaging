package service

import "errors"

var (
	ErrUserAlreadyExists   = errors.New("user already exists")
	ErrEmailNotVerified    = errors.New("email address not verified — please check your inbox")
	ErrInvalidRefreshToken = errors.New("refresh token not found or already consumed")
)
