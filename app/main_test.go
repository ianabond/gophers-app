package main

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"gophers/rooms"

	"github.com/golang-jwt/jwt/v5"
)

func TestLeaderboardPublicAndAuthenticated(t *testing.T) {
	privKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate RSA key: %v", err)
	}

	handler := newHandler(&privKey.PublicKey, nil, rooms.NewManager())

	// Unauthenticated request (including ?limit=10) should succeed so the login page can display the leaderboard.
	req := httptest.NewRequest(http.MethodGet, "/api/leaderboard?limit=10", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for public /api/leaderboard, got %d (%s)", rec.Code, rec.Body.String())
	}

	var pubPayload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &pubPayload); err != nil {
		t.Fatalf("decode public leaderboard JSON: %v", err)
	}
	if pubPayload["currentUser"] != nil {
		t.Fatalf("expected currentUser to be nil for unauthenticated request, got %v", pubPayload["currentUser"])
	}

	// Authenticated request with valid JWT cookie also succeeds.
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"sub":      strconv.Itoa(42),
		"iss":      "bunny-burrow-auth",
		"aud":      []string{"bunny-burrow"},
		"iat":      time.Now().Unix(),
		"exp":      time.Now().Add(time.Hour).Unix(),
		"username": "Tester",
		"furColor": "#f8efe4",
	})
	signed, err := token.SignedString(privKey)
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}

	authReq := httptest.NewRequest(http.MethodGet, "/api/leaderboard", nil)
	authReq.AddCookie(&http.Cookie{Name: "auth_token", Value: signed})
	authRec := httptest.NewRecorder()
	handler.ServeHTTP(authRec, authReq)
	if authRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for authenticated /api/leaderboard, got %d (%s)", authRec.Code, authRec.Body.String())
	}

	// /leaderboard page route should serve the SPA HTML.
	pageReq := httptest.NewRequest(http.MethodGet, "/leaderboard", nil)
	pageRec := httptest.NewRecorder()
	handler.ServeHTTP(pageRec, pageReq)
	if pageRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for GET /leaderboard, got %d", pageRec.Code)
	}
}
