package agent

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const Version = "0.1.0"

type Config struct {
	Addr                 string
	DataDir              string
	APIKey               string
	PreviousAPIKey       string
	PreviousAPIKeyExpiry time.Time
	ControlURL           string
	CallbackToken        string
	DeployTimeout        int
}

func LoadConfig() (Config, error) {
	dataDir := getenv("AGENT_DATA_DIR", "/data/agent")
	envAPIKey := os.Getenv("AGENT_API_KEY")
	fileAPIKey, err := readAPIKeyFile(filepath.Join(dataDir, "api_key"))
	if err != nil {
		return Config{}, err
	}
	if len(envAPIKey) < 32 && len(fileAPIKey) < 32 {
		return Config{}, errors.New("AGENT_API_KEY must be at least 32 characters")
	}
	apiKey := envAPIKey
	previousAPIKey := ""
	previousAPIKeyExpiry := time.Time{}
	if len(fileAPIKey) >= 32 {
		apiKey = fileAPIKey
		if envAPIKey != "" && envAPIKey != fileAPIKey {
			previousAPIKey = envAPIKey
			previousAPIKeyExpiry = time.Now().Add(10 * time.Minute)
		}
	}
	controlURL := os.Getenv("AGENT_CONTROL_URL")
	if controlURL == "" {
		return Config{}, errors.New("AGENT_CONTROL_URL is required")
	}
	callbackToken := os.Getenv("AGENT_CALLBACK_TOKEN")
	if len(callbackToken) < 32 {
		return Config{}, errors.New("AGENT_CALLBACK_TOKEN must be at least 32 characters")
	}
	deployTimeout := 120
	if value := os.Getenv("AGENT_DEPLOY_TIMEOUT"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed <= 0 {
			return Config{}, errors.New("AGENT_DEPLOY_TIMEOUT must be a positive integer")
		}
		deployTimeout = parsed
	}

	return Config{
		Addr:                 getenv("AGENT_ADDR", "127.0.0.1:8120"),
		DataDir:              dataDir,
		APIKey:               apiKey,
		PreviousAPIKey:       previousAPIKey,
		PreviousAPIKeyExpiry: previousAPIKeyExpiry,
		ControlURL:           controlURL,
		CallbackToken:        callbackToken,
		DeployTimeout:        deployTimeout,
	}, nil
}

func readAPIKeyFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	apiKey := strings.TrimSpace(string(data))
	if len(apiKey) < 32 {
		return "", errors.New("agent api key file is invalid")
	}
	return apiKey, nil
}

func getenv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
