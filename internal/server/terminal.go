package server

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"deploy-platform/internal/platform/httpx"

	"github.com/go-chi/chi/v5"
	"github.com/gorilla/websocket"
)

var terminalUpgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
}

func (app *App) projectContainers(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(chi.URLParam(r, "id"))
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid project id")
		return
	}
	targetProject, node, apiKey, ok := app.terminalProject(r.Context(), currentUser(r), id)
	if !ok {
		httpx.Error(w, http.StatusForbidden, "permission required")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	containers, err := NewNodeClient().Containers(ctx, node.Address, apiKey, targetProject.Name)
	if err != nil {
		httpx.Error(w, http.StatusBadGateway, "list containers failed")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, containers)
}

func (app *App) projectTerminal(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(chi.URLParam(r, "id"))
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid project id")
		return
	}
	container := strings.TrimSpace(r.URL.Query().Get("container"))
	shell := r.URL.Query().Get("shell")
	if !validTerminalContainer(container) || !validTerminalShell(shell) {
		httpx.Error(w, http.StatusBadRequest, "invalid terminal configuration")
		return
	}

	browserConnection, err := terminalUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer browserConnection.Close()

	_ = browserConnection.SetReadDeadline(time.Now().Add(10 * time.Second))
	var authentication terminalAuthentication
	if err := browserConnection.ReadJSON(&authentication); err != nil ||
		authentication.Type != "auth" || authentication.Data == "" {
		writeTerminalMessage(browserConnection, "terminal authentication failed")
		return
	}
	_ = browserConnection.SetReadDeadline(time.Time{})

	operator, ok := app.authenticateTerminalUser(r.Context(), authentication.Data)
	if !ok {
		writeTerminalMessage(browserConnection, "terminal authentication failed")
		return
	}
	targetProject, node, apiKey, ok := app.terminalProject(r.Context(), operator, id)
	if !ok {
		writeTerminalMessage(browserConnection, "terminal permission required")
		return
	}

	agentURL, err := url.Parse(node.Address)
	if err != nil {
		writeTerminalMessage(browserConnection, "invalid node address")
		return
	}
	if agentURL.Scheme == "https" {
		agentURL.Scheme = "wss"
	} else {
		agentURL.Scheme = "ws"
	}
	agentURL.Path = "/api/terminal"
	query := url.Values{}
	query.Set("project", targetProject.Name)
	query.Set("container", container)
	query.Set("shell", shell)
	agentURL.RawQuery = query.Encode()
	agentHeader := http.Header{}
	agentHeader.Set("Authorization", "Bearer "+apiKey)
	agentConnection, _, err := websocket.DefaultDialer.Dial(agentURL.String(), agentHeader)
	if err != nil {
		writeTerminalMessage(browserConnection, "connect project terminal failed")
		return
	}
	defer agentConnection.Close()

	if err := writeTerminalEvent(browserConnection, "ready", "terminal ready"); err != nil {
		return
	}

	done := make(chan struct{}, 2)
	go copyWebSocket(browserConnection, agentConnection, done)
	go copyWebSocket(agentConnection, browserConnection, done)
	<-done
	_ = browserConnection.Close()
	_ = agentConnection.Close()
	<-done
}

func (app *App) terminalProject(ctx context.Context, operator user, projectID int64) (project, node, string, bool) {
	targetProject, err := app.getProject(ctx, projectID)
	if errors.Is(err, sql.ErrNoRows) {
		return targetProject, node{}, "", false
	}
	if err != nil {
		return targetProject, node{}, "", false
	}
	if !userHasProjectPermission(ctx, app.db, operator, targetProject.ID, "project:terminal") {
		return targetProject, node{}, "", false
	}

	targetNode, err := app.getNode(ctx, targetProject.NodeID)
	if err != nil {
		return targetProject, node{}, "", false
	}
	apiKey, err := DecryptSecret(app.config.SecretEncryptionKey, targetNode.Secret)
	if err != nil {
		return targetProject, node{}, "", false
	}
	return targetProject, targetNode, apiKey, true
}

func copyWebSocket(source, destination *websocket.Conn, done chan struct{}) {
	defer func() {
		done <- struct{}{}
	}()
	for {
		messageType, payload, err := source.ReadMessage()
		if err != nil {
			return
		}
		if err := destination.WriteMessage(messageType, payload); err != nil {
			return
		}
	}
}

type terminalAuthentication struct {
	Type string `json:"type"`
	Data string `json:"data"`
}

func validTerminalShell(shell string) bool {
	return shell == "/bin/sh" || shell == "/bin/bash" || shell == "/bin/ash"
}

func validTerminalContainer(container string) bool {
	if container == "" || len(container) > 128 {
		return false
	}
	for index, character := range container {
		switch {
		case character >= 'a' && character <= 'z':
		case character >= 'A' && character <= 'Z':
		case character >= '0' && character <= '9':
		case (character == '_' || character == '-' || character == '.') && index > 0:
		default:
			return false
		}
	}
	return true
}

func writeTerminalMessage(connection *websocket.Conn, text string) error {
	return writeTerminalEvent(connection, "error", text)
}

func writeTerminalEvent(connection *websocket.Conn, eventType, text string) error {
	message := struct {
		Type string `json:"type"`
		Data string `json:"data"`
	}{Type: eventType, Data: text}
	return connection.WriteJSON(message)
}

func (app *App) authenticateTerminalUser(ctx context.Context, token string) (user, bool) {
	claims, err := ParseAccessToken(app.config.JWTSecret, token)
	if err != nil {
		return user{}, false
	}

	var username string
	var tokenVersion int64
	var isAdmin, disabled int
	err = app.db.QueryRowContext(
		ctx,
		`SELECT username, token_version, CAST(is_admin AS INTEGER), CAST(disabled AS INTEGER)
		 FROM users WHERE id = ?`,
		claims.UserID,
	).Scan(&username, &tokenVersion, &isAdmin, &disabled)
	if errors.Is(err, sql.ErrNoRows) || err != nil || disabled == 1 || tokenVersion != claims.TokenVersion {
		return user{}, false
	}
	return user{
		ID: claims.UserID, Name: username, IsAdmin: isAdmin == 1,
	}, true
}
