package authverify

import (
	"crypto/rsa"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/golang-jwt/jwt/v5"
)

const (
	issuer     = "bunny-burrow-auth"
	audience   = "bunny-burrow"
	cookieName = "auth_token"
)

// Claims contains the information stored in the JWT.
type Claims struct {
	Username         string `json:"username"`
	FurColor         string `json:"furColor"`
	CarrotsCollected int    `json:"carrotsCollected"`
	FirstPlaces      int    `json:"firstPlaces"`
	ShamanSaves      int    `json:"shamanSaves"`

	jwt.RegisteredClaims
}

// LoadPublicKey reads the RSA public key used to verify JWT signatures.
func LoadPublicKey() (*rsa.PublicKey, error) {
	keyBytes, err := os.ReadFile("/keys/public.pem")
	if err != nil {
		return nil, err
	}

	return jwt.ParseRSAPublicKeyFromPEM(keyBytes)
}

// VerifyToken verifies the JWT signature and its registered claims.
func VerifyToken(tokenString string, publicKey *rsa.PublicKey) (*Claims, error) {
	claims := &Claims{}

	token, err := jwt.ParseWithClaims(
		tokenString,
		claims,
		func(token *jwt.Token) (any, error) {
			if token.Method != jwt.SigningMethodRS256 {
				return nil, errors.New("unexpected signing algorithm")
			}
			return publicKey, nil
		},
		jwt.WithValidMethods([]string{"RS256"}),
		jwt.WithIssuer(issuer),
		jwt.WithAudience(audience),
		jwt.WithExpirationRequired(),
	)

	if err != nil || !token.Valid {
		return nil, errors.New("invalid or expired token")
	}

	if strings.TrimSpace(claims.Username) == "" ||
		strings.TrimSpace(claims.FurColor) == "" {
		return nil, errors.New("missing user information")
	}

	userID, err := strconv.ParseInt(claims.Subject, 10, 64)
	if err != nil || userID <= 0 {
		return nil, errors.New("invalid user ID")
	}

	return claims, nil
}

// VerifyRequest reads the authentication cookie and verifies its JWT.
func VerifyRequest(r *http.Request, publicKey *rsa.PublicKey) (*Claims, error) {
	cookie, err := r.Cookie(cookieName)
	if err != nil {
		return nil, errors.New("authentication cookie missing")
	}

	return VerifyToken(cookie.Value, publicKey)
}
