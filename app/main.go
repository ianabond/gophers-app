package main

import (
	"context"
	"crypto/rsa"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"

	"gophers/authverify"
	"gophers/network"
	"gophers/rooms"
	"gophers/store"
)

// nosniff adds X-Content-Type-Options: nosniff to every HTTP response.
func nosniff(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func newHandler(publicKey *rsa.PublicKey, db *store.DB, roomManager *rooms.Manager) http.Handler {
	mux := http.NewServeMux()

	// Serve the main game page and SPA leaderboard route.
	serveIndex := func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "./static/index.html")
	}
	mux.HandleFunc("GET /{$}", serveIndex)
	mux.HandleFunc("GET /leaderboard", serveIndex)

	// Return the currently authenticated user's information.
	mux.HandleFunc("GET /me", func(w http.ResponseWriter, r *http.Request) {
		claims, err := authverify.VerifyRequest(r, publicKey)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{
				"error": "Unauthorized",
			})
			return
		}

		userID, err := strconv.ParseInt(claims.Subject, 10, 64)
		if err != nil || userID <= 0 {
			http.Error(w, "Invalid user ID", http.StatusUnauthorized)
			return
		}

		if db != nil {
			stats, err := db.GetUserStats(r.Context(), userID)
			if err == nil && stats != nil {
				writeJSON(w, http.StatusOK, map[string]any{
					"user": stats,
				})
				return
			}
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"user": map[string]any{
				"id":               userID,
				"username":         claims.Username,
				"furColor":         claims.FurColor,
				"carrotsCollected": claims.CarrotsCollected,
				"firstPlaces":      claims.FirstPlaces,
				"shamanSaves":      claims.ShamanSaves,
			},
		})
	})

	// Return leaderboard rankings (publicly viewable; includes currentUser when logged in).
	mux.HandleFunc("GET /api/leaderboard", func(w http.ResponseWriter, r *http.Request) {
		limit := 100
		if rawLimit := r.URL.Query().Get("limit"); rawLimit != "" {
			if parsed, err := strconv.Atoi(rawLimit); err == nil && parsed > 0 {
				if parsed > 100 {
					parsed = 100
				}
				limit = parsed
			}
		}

		entries, err := db.GetLeaderboard(r.Context(), limit)
		if err != nil {
			log.Printf("leaderboard query error: %v", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{
				"error": "Could not load leaderboard",
			})
			return
		}

		var currentUser *store.LeaderboardEntry
		if claims, err := authverify.VerifyRequest(r, publicKey); err == nil {
			if userID, err := strconv.ParseInt(claims.Subject, 10, 64); err == nil && userID > 0 {
				rankEntry, err := db.GetUserRank(r.Context(), userID)
				if err != nil {
					log.Printf("leaderboard user rank error: %v", err)
				} else {
					currentUser = rankEntry
				}
			}
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"entries":     entries,
			"currentUser": currentUser,
		})
	})

	// Only authenticated users can connect to the game.
	mux.HandleFunc("GET /ws", func(w http.ResponseWriter, r *http.Request) {
		claims, err := authverify.VerifyRequest(r, publicKey)
		if err != nil {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		userID, err := strconv.ParseInt(claims.Subject, 10, 64)
		if err != nil || userID <= 0 {
			http.Error(w, "Invalid user ID", http.StatusUnauthorized)
			return
		}

		network.ServeWS(
			roomManager,
			w,
			r,
			userID,
			claims.Username,
			claims.FurColor,
		)
	})

	// Serve static files.
	mux.Handle("GET /static/", http.StripPrefix(
		"/static/",
		http.FileServer(http.Dir("./static")),
	))

	return nosniff(mux)
}

func main() {
	// Load the RSA public key used to verify JWTs.
	publicKey, err := authverify.LoadPublicKey()
	if err != nil {
		log.Fatal("failed to load JWT public key: ", err)
	}

	db, err := store.Open(os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal("failed to connect to database: ", err)
	}
	defer db.Close()

	roomManager := rooms.NewManager()
	if db != nil {
		roomManager.SetOnPlayerFinish(func(userID int64, isFirstPlace bool) {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				if err := db.RecordFinish(ctx, userID, isFirstPlace); err != nil {
					log.Printf("failed to record finish for user %d: %v", userID, err)
				}
			}()
		})
	}

	log.Println("listening on :8000")
	log.Fatal(http.ListenAndServe(":8000", newHandler(publicKey, db, roomManager)))
}
