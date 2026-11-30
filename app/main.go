package main

import (
	"encoding/json"
	"log"
	"net/http"
	"strconv"

	"gophers/authverify"
	"gophers/network"
	"gophers/rooms"
)

// nosniff adds X-Content-Type-Options: nosniff to every HTTP response.
func nosniff(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

func main() {
	// Load the RSA public key used to verify JWTs.
	publicKey, err := authverify.LoadPublicKey()
	if err != nil {
		log.Fatal("failed to load JWT public key: ", err)
	}

	roomManager := rooms.NewManager()
	mux := http.NewServeMux()

	// Serve the main game page.
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "./static/index.html")
	})

	// Return the currently authenticated user's information.
	mux.HandleFunc("GET /me", func(w http.ResponseWriter, r *http.Request) {
		claims, err := authverify.VerifyRequest(r, publicKey)
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			json.NewEncoder(w).Encode(map[string]string{
				"error": "Unauthorized",
			})
			return
		}

		userID, err := strconv.ParseInt(claims.Subject, 10, 64)
		if err != nil || userID <= 0 {
			http.Error(w, "Invalid user ID", http.StatusUnauthorized)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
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

	log.Println("listening on :8000")
	log.Fatal(http.ListenAndServe(":8000", nosniff(mux)))
}
