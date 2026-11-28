package agent

import (
	"context"
	"net/http"
	"os/exec"
	"strings"
	"time"

	"deploy-platform/internal/platform/httpx"

	"github.com/creack/pty"
	"github.com/gorilla/websocket"
)

type nodeContainer struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Image  string `json:"image"`
	Status string `json:"status"`
}

var terminalUpgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
}

func (app *App) listContainers(w http.ResponseWriter, r *http.Request) {
	project := strings.TrimSpace(r.URL.Query().Get("project"))
	if !projectPattern.MatchString(project) {
		httpx.Error(w, http.StatusBadRequest, "invalid project")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	containers, err := projectContainerList(ctx, project)
	if err != nil {
		httpx.Error(w, http.StatusBadGateway, "list containers failed")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, containers)
}

func projectContainerList(ctx context.Context, project string) ([]nodeContainer, error) {
	command := exec.CommandContext(
		ctx, "docker", "ps",
		"--filter", "label=com.docker.compose.project="+project,
		"--format",
		"{{.ID}}\t{{.Names}}\t{{.Image}}\t{{.Status}}",
	)
	output, err := command.Output()
	if err != nil {
		return nil, err
	}

	containers := make([]nodeContainer, 0)
	for _, line := range strings.Split(strings.TrimSpace(string(output)), "\n") {
		if line == "" {
			continue
		}
		fields := strings.SplitN(line, "\t", 4)
		if len(fields) != 4 {
			continue
		}
		containers = append(containers, nodeContainer{
			ID: fields[0], Name: fields[1], Image: fields[2], Status: fields[3],
		})
	}
	return containers, nil
}

type terminalInput struct {
	Type    string `json:"type"`
	Data    string `json:"data"`
	Columns uint16 `json:"columns"`
	Rows    uint16 `json:"rows"`
}

func (app *App) terminal(w http.ResponseWriter, r *http.Request) {
	project := strings.TrimSpace(r.URL.Query().Get("project"))
	container := strings.TrimSpace(r.URL.Query().Get("container"))
	shell := r.URL.Query().Get("shell")
	if !projectPattern.MatchString(project) || !validTerminalContainer(container) || !validTerminalShell(shell) {
		httpx.Error(w, http.StatusBadRequest, "invalid terminal configuration")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	projectContainers, err := projectContainerList(ctx, project)
	if err != nil || !containsContainer(projectContainers, container) {
		httpx.Error(w, http.StatusForbidden, "container does not belong to project")
		return
	}

	connection, err := terminalUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer connection.Close()

	command := exec.Command("docker", "exec", "-it", container, shell)
	terminal, err := pty.Start(command)
	if err != nil {
		writeTerminalMessage(connection, "start terminal failed: "+err.Error())
		return
	}
	defer terminal.Close()

	done := make(chan struct{})
	go func() {
		_ = command.Wait()
		close(done)
	}()

	go func() {
		buffer := make([]byte, 4096)
		for {
			count, readErr := terminal.Read(buffer)
			if readErr != nil {
				_ = connection.Close()
				return
			}
			if writeErr := connection.WriteMessage(websocket.BinaryMessage, buffer[:count]); writeErr != nil {
				_ = terminal.Close()
				return
			}
		}
	}()

	for {
		var input terminalInput
		if err := connection.ReadJSON(&input); err != nil {
			_ = terminal.Close()
			<-done
			return
		}
		switch input.Type {
		case "input":
			if _, err := terminal.Write([]byte(input.Data)); err != nil {
				writeTerminalMessage(connection, "terminal closed")
				<-done
				return
			}
		case "resize":
			if input.Columns > 0 && input.Rows > 0 {
				_ = pty.Setsize(terminal, &pty.Winsize{
					Cols: input.Columns, Rows: input.Rows,
				})
			}
		}
	}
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

func containsContainer(containers []nodeContainer, container string) bool {
	for _, item := range containers {
		if item.ID == container || item.Name == container {
			return true
		}
	}
	return false
}

func writeTerminalMessage(connection *websocket.Conn, text string) {
	message := struct {
		Type string `json:"type"`
		Data string `json:"data"`
	}{Type: "error", Data: text}
	_ = connection.WriteJSON(message)
}
