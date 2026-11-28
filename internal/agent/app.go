package agent

import (
	"crypto/subtle"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"deploy-platform/internal/platform/httpx"

	"github.com/go-chi/chi/v5"
)

type App struct {
	config               Config
	tasks                sync.Map
	apiKeyMu             sync.RWMutex
	apiKey               string
	previousAPIKey       string
	previousAPIKeyExpiry time.Time
}

func New(config Config) *App {
	return &App{
		config:               config,
		apiKey:               config.APIKey,
		previousAPIKey:       config.PreviousAPIKey,
		previousAPIKeyExpiry: config.PreviousAPIKeyExpiry,
	}
}

func (app *App) Routes() http.Handler {
	router := chi.NewRouter()
	router.Use(app.auth)
	router.Get("/health", func(w http.ResponseWriter, _ *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok", "version": Version})
	})
	router.Get("/api/containers", app.listContainers)
	router.Post("/api/deploy", app.deploy)
	router.Get("/api/terminal", app.terminal)
	router.Post("/api/rotate-key", app.rotateKey)
	router.Post("/api/rollback", app.notImplemented)
	return router
}

func (app *App) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !app.authorized(r.Header.Get("Authorization")) {
			httpx.Error(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (app *App) authorized(authorization string) bool {
	app.apiKeyMu.RLock()
	apiKey, previousAPIKey, expiry := app.apiKey, app.previousAPIKey, app.previousAPIKeyExpiry
	app.apiKeyMu.RUnlock()
	if matchBearerToken(authorization, apiKey) {
		return true
	}
	return previousAPIKey != "" && time.Now().Before(expiry) &&
		matchBearerToken(authorization, previousAPIKey)
}

func matchBearerToken(authorization, token string) bool {
	const prefix = "Bearer "
	if len(authorization) != len(prefix)+len(token) || authorization[:len(prefix)] != prefix {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(authorization[len(prefix):]), []byte(token)) == 1
}

type rotateKeyRequest struct {
	APIKey string `json:"api_key"`
}

func (app *App) rotateKey(w http.ResponseWriter, r *http.Request) {
	var request rotateKeyRequest
	if err := httpx.Decode(w, r, 2<<10, &request); err != nil {
		return
	}
	if len(request.APIKey) < 32 {
		httpx.Error(w, http.StatusBadRequest, "invalid node api key")
		return
	}

	app.apiKeyMu.RLock()
	oldAPIKey := app.apiKey
	app.apiKeyMu.RUnlock()
	keyPath := filepath.Join(app.config.DataDir, "api_key")
	if err := writeAPIKeyFile(keyPath, request.APIKey); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "write api key failed")
		return
	}

	app.apiKeyMu.Lock()
	app.apiKey = request.APIKey
	app.previousAPIKey = oldAPIKey
	app.previousAPIKeyExpiry = time.Now().Add(10 * time.Minute)
	app.apiKeyMu.Unlock()
	httpx.WriteJSON(w, http.StatusOK, map[string]bool{"rotated": true})
}

func writeAPIKeyFile(path, apiKey string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), "api-key-*")
	if err != nil {
		return err
	}
	tempPath := file.Name()
	defer os.Remove(tempPath)
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return err
	}
	if _, err := file.WriteString(apiKey); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(tempPath, path)
}

func (app *App) notImplemented(w http.ResponseWriter, _ *http.Request) {
	httpx.Error(w, http.StatusNotImplemented, "deployment execution is not implemented")
}
