package main

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"database/sql"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib"
	"golang.org/x/crypto/bcrypt"
)

const (
	port       = ":8081"
	cookieName = "auth_token"
	issuer     = "bunny-burrow-auth"
	audience   = "bunny-burrow"
)

type User struct {
	ID               int64  `json:"id"`
	Username         string `json:"username"`
	FurColor         string `json:"furColor"`
	CarrotsCollected int    `json:"carrotsCollected"`
	FirstPlaces      int    `json:"firstPlaces"`
	ShamanSaves      int    `json:"shamanSaves"`
}

type Credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
	FurColor string `json:"furColor"`
}

type TokenClaims struct {
	Username         string `json:"username"`
	FurColor         string `json:"furColor"`
	CarrotsCollected int    `json:"carrotsCollected"`
	FirstPlaces      int    `json:"firstPlaces"`
	ShamanSaves      int    `json:"shamanSaves"`

	jwt.RegisteredClaims
}

var (
	db         *sql.DB
	privateKey *rsa.PrivateKey

	usernameRE = regexp.MustCompile(`^[A-Za-z0-9_]{3,20}$`)

	validColors = map[string]bool{
		"#f8efe4": true,
		"#e8cbb1": true,
		"#d6d2d2": true,
		"#5b514d": true,
		"#f7d6e0": true,
		"#d8e8d4": true,
		"#d6e5f3": true,
		"#f5dfa6": true,
	}
)

// loadOrCreateKeys loads the RSA private key from privatePath.
// If it does not exist, it generates a new RSA key pair.
// It always writes the public key to publicPath so the app can verify JWTs.
func loadOrCreateKeys(privatePath, publicPath string) (*rsa.PrivateKey, error) {
	var key *rsa.PrivateKey

	keyBytes, err := os.ReadFile(privatePath)

	if err == nil {
		key, err = jwt.ParseRSAPrivateKeyFromPEM(keyBytes)
		if err != nil {
			return nil, err
		}
	} else if os.IsNotExist(err) {
		key, err = rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			return nil, err
		}

		privPEM := pem.EncodeToMemory(&pem.Block{
			Type:  "RSA PRIVATE KEY",
			Bytes: x509.MarshalPKCS1PrivateKey(key),
		})

		if err := os.WriteFile(privatePath, privPEM, 0600); err != nil {
			return nil, err
		}

		log.Println("generated new RSA key pair")
	} else {
		return nil, err
	}

	pubDER, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return nil, err
	}

	pubPEM := pem.EncodeToMemory(&pem.Block{
		Type:  "PUBLIC KEY",
		Bytes: pubDER,
	})

	if err := os.WriteFile(publicPath, pubPEM, 0644); err != nil {
		return nil, err
	}

	return key, nil
}

func main() {
	var err error

	// Connect to PostgreSQL.
	db, err = sql.Open("pgx", os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	if err = db.Ping(); err != nil {
		log.Fatal(err)
	}

	// Create the users table if it does not exist.
	_, err = db.Exec(`
		CREATE TABLE IF NOT EXISTS users (
			id BIGSERIAL PRIMARY KEY,
			username VARCHAR(20) UNIQUE NOT NULL,
			password_hash TEXT NOT NULL,
			fur_color VARCHAR(7) NOT NULL,
			carrots_collected INTEGER NOT NULL DEFAULT 0,
			first_places INTEGER NOT NULL DEFAULT 0,
			shaman_saves INTEGER NOT NULL DEFAULT 0,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)
	`)
	if err != nil {
		log.Fatal(err)
	}

	// Load the RSA key pair, or create it on first start.
	privateKey, err = loadOrCreateKeys("/keys/private.pem", "/public/public.pem")
	if err != nil {
		log.Fatal("could not load or create keys: ", err)
	}

	mux := http.NewServeMux()

	mux.HandleFunc("POST /register", registerHandler)
	mux.HandleFunc("POST /login", loginHandler)
	mux.HandleFunc("POST /logout", logoutHandler)

	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("OK"))
	})

	log.Println("auth server listening on ", port)
	log.Fatal(http.ListenAndServe(port, mux))
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(dst); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "Invalid request body",
		})
		return false
	}

	// Reject a second JSON value or any trailing non-whitespace content.
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "Invalid request body",
		})
		return false
	}

	return true
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func validCredentials(c Credentials) bool {
	return usernameRE.MatchString(c.Username) &&
		len(c.Password) >= 6 &&
		len(c.Password) <= 72
}

func registerHandler(w http.ResponseWriter, r *http.Request) {
	var c Credentials

	if !decodeJSON(w, r, &c) {
		return
	}

	c.Username = strings.TrimSpace(c.Username)

	if !validCredentials(c) || !validColors[c.FurColor] {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "Invalid username, password, or fur color",
		})
		return
	}

	// Hash the password before storing it.
	hash, err := bcrypt.GenerateFromPassword([]byte(c.Password), bcrypt.DefaultCost)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{
			"error": "Could not create account",
		})
		return
	}

	var user User

	err = db.QueryRow(`
		INSERT INTO users (username, password_hash, fur_color)
		VALUES ($1, $2, $3)
		RETURNING id, username, fur_color,
		          carrots_collected, first_places, shaman_saves
	`, c.Username, string(hash), c.FurColor).Scan(
		&user.ID,
		&user.Username,
		&user.FurColor,
		&user.CarrotsCollected,
		&user.FirstPlaces,
		&user.ShamanSaves,
	)

	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			writeJSON(w, http.StatusConflict, map[string]string{
				"error": "That username is already taken",
			})
			return
		}

		log.Println("registration database error:", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{
			"error": "Could not create account",
		})
		return
	}

	if !issueToken(w, user) {
		return
	}

	writeJSON(w, http.StatusCreated, map[string]User{"user": user})
}

func loginHandler(w http.ResponseWriter, r *http.Request) {
	var c Credentials

	if !decodeJSON(w, r, &c) {
		return
	}

	c.Username = strings.TrimSpace(c.Username)

	if !usernameRE.MatchString(c.Username) ||
		len(c.Password) == 0 || len(c.Password) > 72 {
		writeJSON(w, http.StatusUnauthorized, map[string]string{
			"error": "Invalid username or password",
		})
		return
	}

	var user User
	var passwordHash string

	err := db.QueryRow(`
		SELECT id, username, password_hash, fur_color,
		       carrots_collected, first_places, shaman_saves
		FROM users
		WHERE username = $1
	`, c.Username).Scan(
		&user.ID,
		&user.Username,
		&passwordHash,
		&user.FurColor,
		&user.CarrotsCollected,
		&user.FirstPlaces,
		&user.ShamanSaves,
	)

	if err != nil || bcrypt.CompareHashAndPassword(
		[]byte(passwordHash), []byte(c.Password),
	) != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{
			"error": "Invalid username or password",
		})
		return
	}

	if !issueToken(w, user) {
		return
	}

	writeJSON(w, http.StatusOK, map[string]User{"user": user})
}

func issueToken(w http.ResponseWriter, user User) bool {
	now := time.Now()

	claims := TokenClaims{
		Username: user.Username,
		FurColor: user.FurColor,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   strconv.FormatInt(user.ID, 10),
			Issuer:    issuer,
			Audience:  jwt.ClaimStrings{audience},
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(24 * time.Hour)),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)

	signedToken, err := token.SignedString(privateKey)
	if err != nil {
		log.Println("JWT signing error:", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{
			"error": "Could not create login session",
		})
		return false
	}

	secure := os.Getenv("COOKIE_SECURE") == "true"

	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    signedToken,
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   24 * 60 * 60,
	})

	return true
}

func logoutHandler(w http.ResponseWriter, r *http.Request) {
	secure := os.Getenv("COOKIE_SECURE") == "true"

	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})

	writeJSON(w, http.StatusOK, map[string]string{
		"message": "Logged out",
	})
}
