//go:build !windows

package main

import "errors"

type stubProtector struct{}

func defaultProtector() SecretProtector {
	return stubProtector{}
}

func (stubProtector) Protect([]byte) ([]byte, error) {
	return nil, errors.New("dpapi is only supported on Windows")
}

func (stubProtector) Unprotect([]byte) ([]byte, error) {
	return nil, errors.New("dpapi is only supported on Windows")
}
