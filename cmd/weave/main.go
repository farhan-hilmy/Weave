// Command weave runs the Weave API server. It serves /api/* and, when the
// frontend has been built with `vite build`, the SPA from ./dist.
//
// Configuration (environment, or a .env file in the working directory):
//
//	PORT            listen port (default 3000)
//	GEMINI_API_KEY  Gemini key for AI knowledge extraction
//	GEMINI_MODEL    Gemini model (default gemini-4-hydrogen)
//	WEAVE_DATA_DIR  database directory (default .weave-data)
//	WEAVE_DIST_DIR  built frontend directory (default dist)
//	WEAVE_PUBLIC_URL      public address for OAuth metadata, e.g. https://weave.example.com
//	                      (default: worked out from each request)
//	WEAVE_OAUTH_PASSWORD  password required on the OAuth approval page (optional)
//	WEAVE_APP_PASSWORD    password for the web app login (optional; without it
//	                      the app is open to anyone who can reach it)
package main

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"weave/internal/ai"
	"weave/internal/api"
	"weave/internal/dotenv"
	"weave/internal/store"
)

func main() {
	if err := dotenv.Load(".env"); err != nil {
		log.Fatalf("load .env: %v", err)
	}

	port := envOr("PORT", "3000")
	st := store.New(envOr("WEAVE_DATA_DIR", ".weave-data"))
	extractor := ai.NewGemini(os.Getenv("GEMINI_API_KEY"), os.Getenv("GEMINI_MODEL"))
	srv := api.New(st, extractor, envOr("WEAVE_DIST_DIR", "dist"))
	srv.PublicURL = os.Getenv("WEAVE_PUBLIC_URL")
	srv.OAuthPassword = os.Getenv("WEAVE_OAUTH_PASSWORD")
	srv.AppPassword = os.Getenv("WEAVE_APP_PASSWORD")

	httpServer := &http.Server{
		Addr:              net.JoinHostPort("0.0.0.0", port),
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		// No WriteTimeout: source extraction waits on Gemini for up to 3 minutes.
		IdleTimeout: 2 * time.Minute,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		log.Printf("Weave server listening on http://0.0.0.0:%s", port)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("listen: %v", err)
		}
	}()

	<-ctx.Done()
	log.Print("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		log.Printf("shutdown: %v", err)
	}
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
