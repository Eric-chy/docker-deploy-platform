package agent

import "testing"

func TestValidTerminalConfiguration(t *testing.T) {
	validContainers := []string{"my-app-app-1", "1234567890ab", "nginx.alpine"}
	for _, container := range validContainers {
		if !validTerminalContainer(container) {
			t.Errorf("expected container %q to be valid", container)
		}
	}

	invalidContainers := []string{"", "-flag", "container/slash", "容器"}
	for _, container := range invalidContainers {
		if validTerminalContainer(container) {
			t.Errorf("expected container %q to be invalid", container)
		}
	}

	validShells := []string{"/bin/sh", "/bin/bash", "/bin/ash"}
	for _, shell := range validShells {
		if !validTerminalShell(shell) {
			t.Errorf("expected shell %q to be valid", shell)
		}
	}

	if validTerminalShell("/bin/zsh") {
		t.Error("expected unsupported shell to be invalid")
	}
}
