//go:build windows

package e2e_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/CLBRITTON2/calmpane/test/e2e/testutil"
	"github.com/stretchr/testify/require"
)

func TestStatusLine(t *testing.T) {
	t.Run("sessionsStatusLineFileShowsUnderTheInput", sessionsStatusLineFileShowsUnderTheInput)
}

func sessionsStatusLineFileShowsUnderTheInput(t *testing.T) {
	home := t.TempDir()
	sessionID := "8b3e1f07-6a2d-4e9c-b5f4-0d7c2a9e8f36"
	calmpane := testutil.StartCalmpaneClaude(t, home, testutil.FakeClaudeScript{SessionID: sessionID})
	statusLineDir := filepath.Join(home, "AppData", "Local", "windows-dev", "statusline")
	err := os.MkdirAll(statusLineDir, 0o700)
	require.NoError(t, err)
	statusLineFile := filepath.Join(statusLineDir, sessionID)
	err = os.WriteFile(statusLineFile, []byte("Opus · 12% context\n"), 0o600)
	require.NoError(t, err)
	screen := calmpane.WaitForText(t, "Opus · 12% context")
	rows := strings.Split(screen, "\n")
	inputRow := slices.Index(rows, " >")
	require.NotEqual(t, -1, inputRow, screen)
	statusLineRow := slices.Index(rows, " Opus · 12% context")
	require.Equal(t, inputRow+2, statusLineRow, "the status line is not right under the input's closing rule:\n%s", screen)
}
