package tui

import (
	"os"
	"os/exec"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// usePrompt returns the short prompt to paste into an agent chat so it loads and tracks id.
func usePrompt(id string) string {
	return "Run `mys use " + id + "` and follow it."
}

// copyCmd copies text via both OSC 52 (for SSH/remote terminals) and the local system
// clipboard when available (wl-copy on Wayland, pbcopy on macOS, xclip/xsel on X11).
func copyCmd(text string) tea.Cmd {
	return tea.Batch(tea.SetClipboard(text), func() tea.Msg {
		_ = writeSystemClipboard(text)
		return nil
	})
}

func writeSystemClipboard(text string) error {
	if os.Getenv("WAYLAND_DISPLAY") != "" {
		if p, err := exec.LookPath("wl-copy"); err == nil {
			cmd := exec.Command(p, "--", text)
			return cmd.Run()
		}
	}
	if p, err := exec.LookPath("pbcopy"); err == nil {
		cmd := exec.Command(p)
		cmd.Stdin = strings.NewReader(text)
		return cmd.Run()
	}
	if os.Getenv("DISPLAY") != "" {
		if p, err := exec.LookPath("xclip"); err == nil {
			cmd := exec.Command(p, "-selection", "clipboard")
			cmd.Stdin = strings.NewReader(text)
			return cmd.Run()
		}
		if p, err := exec.LookPath("xsel"); err == nil {
			cmd := exec.Command(p, "--clipboard", "--input")
			cmd.Stdin = strings.NewReader(text)
			return cmd.Run()
		}
	}
	return nil
}
