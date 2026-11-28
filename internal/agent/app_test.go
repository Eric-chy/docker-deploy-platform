package agent

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRotateKeyKeepsPreviousKeyCompatible(t *testing.T) {
	dataDir := t.TempDir()
	oldAPIKey := strings.Repeat("a", 64)
	newAPIKey := strings.Repeat("b", 64)
	application := New(Config{DataDir: dataDir, APIKey: oldAPIKey})
	server := httptest.NewServer(application.Routes())
	defer server.Close()

	request, err := http.NewRequest(http.MethodPost, server.URL+"/api/rotate-key", bytes.NewBufferString(`{"api_key":"`+newAPIKey+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+oldAPIKey)
	httpResponse, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer httpResponse.Body.Close()
	if httpResponse.StatusCode != http.StatusOK {
		t.Fatalf("expected rotation to succeed, got status %d", httpResponse.StatusCode)
	}

	for _, apiKey := range []string{oldAPIKey, newAPIKey} {
		healthRequest, err := http.NewRequest(http.MethodGet, server.URL+"/health", nil)
		if err != nil {
			t.Fatal(err)
		}
		healthRequest.Header.Set("Authorization", "Bearer "+apiKey)
		healthResponse, err := http.DefaultClient.Do(healthRequest)
		if err != nil {
			t.Fatal(err)
		}
		_ = healthResponse.Body.Close()
		if healthResponse.StatusCode != http.StatusOK {
			t.Fatalf("expected key of length %d to remain authorized, got status %d", len(apiKey), healthResponse.StatusCode)
		}
	}

	persistedAPIKey, err := os.ReadFile(filepath.Join(dataDir, "api_key"))
	if err != nil {
		t.Fatal(err)
	}
	if string(persistedAPIKey) != newAPIKey {
		t.Fatalf("expected persisted key %q, got %q", newAPIKey, persistedAPIKey)
	}
}

func TestLoadConfigUsesPersistedKeyAndKeepsEnvironmentKeyCompatible(t *testing.T) {
	dataDir := t.TempDir()
	envAPIKey := strings.Repeat("c", 64)
	fileAPIKey := strings.Repeat("d", 64)
	t.Setenv("AGENT_API_KEY", envAPIKey)
	t.Setenv("AGENT_CONTROL_URL", "http://127.0.0.1:8080")
	t.Setenv("AGENT_CALLBACK_TOKEN", strings.Repeat("e", 64))
	t.Setenv("AGENT_DATA_DIR", dataDir)
	if err := os.WriteFile(filepath.Join(dataDir, "api_key"), []byte(fileAPIKey), 0o600); err != nil {
		t.Fatal(err)
	}

	config, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if config.APIKey != fileAPIKey {
		t.Fatalf("expected persisted key, got %q", config.APIKey)
	}
	if config.PreviousAPIKey != envAPIKey {
		t.Fatalf("expected environment key to remain compatible, got %q", config.PreviousAPIKey)
	}
}
