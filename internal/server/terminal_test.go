package server

import "testing"

func TestValidTerminalConfiguration(t *testing.T) {
	if !validTerminalContainer("my-app-app-1") || !validTerminalShell("/bin/sh") {
		t.Error("expected supported terminal configuration to be valid")
	}
	if validTerminalContainer("-flag") || validTerminalShell("/bin/zsh") {
		t.Error("expected unsupported terminal configuration to be invalid")
	}
}
