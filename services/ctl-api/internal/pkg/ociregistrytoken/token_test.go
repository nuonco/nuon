package ociregistrytoken

import (
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
)

const testSecret = "test-registry-secret-0000000000000000"

func newSigner(t *testing.T, secret string) *Signer {
	t.Helper()
	s, err := New(secret)
	require.NoError(t, err)
	return s
}

func issue(t *testing.T, s *Signer, repository string, ttl time.Duration, actions ...string) string {
	t.Helper()
	token, err := s.Issue(repository, ttl, actions...)
	require.NoError(t, err)
	return token
}

func sign(t *testing.T, method jwt.SigningMethod, key any, rc jwt.RegisteredClaims) string {
	t.Helper()
	token, err := jwt.NewWithClaims(method, Claims{
		Repository:       "acme/app",
		Actions:          []string{ActionPull},
		RegisteredClaims: rc,
	}).SignedString(key)
	require.NoError(t, err)
	return token
}

func TestNew(t *testing.T) {
	tests := map[string]struct {
		secret  string
		wantErr bool
	}{
		"too short":      {secret: strings.Repeat("a", MinSecretLength-1), wantErr: true},
		"minimum length": {secret: strings.Repeat("a", MinSecretLength)},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := New(tc.secret)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestIssue(t *testing.T) {
	s := newSigner(t, testSecret)
	tests := map[string]struct {
		repository string
		actions    []string
		wantErr    bool
	}{
		"repository and actions": {repository: "acme/app", actions: []string{ActionPull, ActionPush}},
		"no repository":          {actions: []string{ActionPull}, wantErr: true},
		"no actions":             {repository: "acme/app", wantErr: true},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			token, err := s.Issue(tc.repository, time.Hour, tc.actions...)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)

			claims, err := s.Verify(token)
			require.NoError(t, err)
			require.Equal(t, tc.repository, claims.Repository)
			require.ElementsMatch(t, tc.actions, claims.Actions)
		})
	}
}

func TestVerify(t *testing.T) {
	s := newSigner(t, testSecret)
	now := time.Now()
	valid := jwt.RegisteredClaims{
		Issuer:    issuer,
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)),
	}
	otherIssuer := valid
	otherIssuer.Issuer = "someone-else"
	noExpiry := valid
	noExpiry.ExpiresAt = nil

	tests := map[string]struct {
		token   string
		wantErr bool
	}{
		"issued by this signer": {token: issue(t, s, "acme/app", time.Hour, ActionPull)},
		"expired":               {token: issue(t, s, "acme/app", -time.Minute, ActionPull), wantErr: true},
		"other secret":          {token: issue(t, newSigner(t, testSecret+"-other"), "acme/app", time.Hour, ActionPull), wantErr: true},
		"other issuer":          {token: sign(t, jwt.SigningMethodHS256, []byte(testSecret), otherIssuer), wantErr: true},
		"no expiry":             {token: sign(t, jwt.SigningMethodHS256, []byte(testSecret), noExpiry), wantErr: true},
		"alg none":              {token: sign(t, jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, valid), wantErr: true},
		"other hmac method":     {token: sign(t, jwt.SigningMethodHS512, []byte(testSecret), valid), wantErr: true},
		"garbage":               {token: "not-a-token", wantErr: true},
		"empty":                 {token: "", wantErr: true},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := s.Verify(tc.token)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestAllows(t *testing.T) {
	tests := map[string]struct {
		claims     Claims
		repository string
		action     string
		want       bool
	}{
		"same repository and action": {claims: Claims{Repository: "acme/app", Actions: []string{ActionPull}}, repository: "acme/app", action: ActionPull, want: true},
		"action not granted":         {claims: Claims{Repository: "acme/app", Actions: []string{ActionPull}}, repository: "acme/app", action: ActionPush},
		"delete not granted":         {claims: Claims{Repository: "acme/app", Actions: []string{ActionPull, ActionPush}}, repository: "acme/app", action: ActionDelete},
		"other repository":           {claims: Claims{Repository: "acme/app", Actions: []string{ActionPull}}, repository: "acme/other", action: ActionPull},
		"nested repository":          {claims: Claims{Repository: "acme/app", Actions: []string{ActionPull}}, repository: "acme/app/nested", action: ActionPull},
		"parent repository":          {claims: Claims{Repository: "acme/app", Actions: []string{ActionPull}}, repository: "acme", action: ActionPull},
		"empty requested repository": {claims: Claims{Repository: "acme/app", Actions: []string{ActionPull}}, repository: "", action: ActionPull},
		"empty token repository":     {claims: Claims{Actions: []string{ActionPull}}, repository: "", action: ActionPull},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, tc.want, tc.claims.Allows(tc.repository, tc.action))
		})
	}
}
