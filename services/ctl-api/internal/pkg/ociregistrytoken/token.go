// Package ociregistrytoken issues and verifies the passwords clients use to log
// in to the Nuon OCI registry.
package ociregistrytoken

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	Username        = "nuon"
	ActionPull      = "pull"
	ActionPush      = "push"
	ActionDelete    = "delete"
	MinSecretLength = 32

	issuer = "nuon-oci-registry"
)

type Claims struct {
	Repository string   `json:"repository"`
	Actions    []string `json:"actions"`
	jwt.RegisteredClaims
}

func (c *Claims) Allows(repository, action string) bool {
	return repository != "" && c.Repository == repository && slices.Contains(c.Actions, action)
}

type Signer struct {
	secret []byte
}

func New(secret string) (*Signer, error) {
	if len(secret) < MinSecretLength {
		return nil, fmt.Errorf("oci_registry_token_secret must be at least %d characters", MinSecretLength)
	}
	return &Signer{secret: []byte(secret)}, nil
}

func (s *Signer) Issue(repository string, ttl time.Duration, actions ...string) (string, error) {
	if repository == "" || len(actions) == 0 {
		return "", errors.New("repository and at least one action are required")
	}
	now := time.Now()
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, Claims{
		Repository: repository,
		Actions:    actions,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    issuer,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
		},
	}).SignedString(s.secret)
	if err != nil {
		return "", fmt.Errorf("unable to sign registry token: %w", err)
	}
	return token, nil
}

func (s *Signer) Verify(token string) (*Claims, error) {
	claims := &Claims{}
	if _, err := jwt.ParseWithClaims(token, claims,
		func(*jwt.Token) (any, error) { return s.secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(issuer),
		jwt.WithExpirationRequired(),
	); err != nil {
		return nil, fmt.Errorf("invalid registry token: %w", err)
	}
	return claims, nil
}
