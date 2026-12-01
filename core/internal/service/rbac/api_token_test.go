package rbac

import (
	"context"
	"errors"
	"testing"

	"github.com/golang-jwt/jwt/v5"
)

func TestAPITokenRotationInvalidatesPreviouslySignedCredentials(t *testing.T) {
	s := &JWTService{Secret: "synthetic-token-rotation-secret"}
	old, _, err := s.GenerateApiToken(7, "synthetic-owner", []string{"admin"})
	if err != nil {
		t.Fatal(err)
	}
	current := old
	reads := 0
	s.apiTokenReader = func(ctx context.Context) (string, error) {
		reads++
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("database read has no deadline")
		}
		return current, nil
	}
	if _, err := s.ParseAccessToken("Bearer " + old); err != nil {
		t.Fatal("current token rejected")
	}
	current, _, err = s.GenerateApiToken(7, "synthetic-owner", []string{"admin"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ParseAccessToken(old); err == nil {
		t.Fatal("rotated credential remained valid")
	}
	if _, err := s.ParseAccessToken(current); err != nil {
		t.Fatal("new credential rejected")
	}
	if reads != 3 {
		t.Fatalf("validation did not read current credential every time: %d", reads)
	}
	if _, err := s.ParseRefreshToken(current); err == nil {
		t.Fatal("API credential accepted as refresh token")
	}
}

func TestAPITokenReadFailureOrMissingValueFailsClosed(t *testing.T) {
	s := &JWTService{Secret: "synthetic-token-failure-secret"}
	token, _, err := s.GenerateApiToken(7, "synthetic-owner", []string{"admin"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, value string
		err         error
	}{
		{"missing", "", nil}, {"database-failure", token, errors.New("synthetic read failure")},
		{"different", "synthetic-unrelated-credential", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s.apiTokenReader = func(context.Context) (string, error) { return tc.value, tc.err }
			if _, err := s.ParseAccessToken(token); err == nil {
				t.Fatal("invalid credential accepted")
			}
		})
	}
}

func TestOrdinaryTokenSubjectsDoNotReadAPICredential(t *testing.T) {
	s := &JWTService{Secret: "synthetic-subject-secret", apiTokenReader: func(context.Context) (string, error) {
		t.Fatal("ordinary token attempted API credential lookup")
		return "", nil
	}}
	for _, subject := range []string{"access_token", "refresh_token"} {
		claims := &JWTCustomClaims{AccountId: 7, RegisteredClaims: jwt.RegisteredClaims{Subject: subject}}
		token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(s.Secret))
		if err != nil {
			t.Fatal(err)
		}
		if subject == "access_token" {
			if _, err := s.ParseAccessToken(token); err != nil {
				t.Fatal(err)
			}
			if _, err := s.ParseRefreshToken(token); err == nil {
				t.Fatal("access token accepted for refresh")
			}
		} else {
			if _, err := s.ParseRefreshToken(token); err != nil {
				t.Fatal(err)
			}
			if _, err := s.ParseAccessToken(token); err == nil {
				t.Fatal("refresh token accepted for access")
			}
		}
	}
}
