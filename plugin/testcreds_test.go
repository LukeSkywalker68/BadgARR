package main

import "context"

// APIKey is a fixed bearer token, standing in for the sign-in in tests.
type APIKey string

func (APIKey) Method() string { return "apikey" }

func (k APIKey) Token(context.Context, *SiloClient) (string, string, error) {
	return string(k), "", nil
}

func (APIKey) Unauthorized(context.Context, *SiloClient, string) (bool, error) { return false, nil }

func (APIKey) Forbidden(context.Context, *SiloClient, string) (string, error) { return "", nil }
