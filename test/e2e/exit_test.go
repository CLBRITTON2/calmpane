//go:build windows

package e2e_test

import (
	"testing"

	"github.com/CLBRITTON2/calmpane/test/e2e/testutil"
	"github.com/stretchr/testify/require"
)

func TestExit(t *testing.T) {
	t.Run("zenExitsWhenClaudeExits", zenExitsWhenClaudeExits)
	t.Run("zenExitsWithoutErrorWhenClaudeExitsRightAfterSessionStart",
		zenExitsWithoutErrorWhenClaudeExitsRightAfterSessionStart)
	t.Run("zenReportsClaudeNeverStartedWhenClaudeExitsBeforeSessionStart",
		zenReportsClaudeNeverStartedWhenClaudeExitsBeforeSessionStart)
}

func zenExitsWhenClaudeExits(t *testing.T) {
	calmpane := testutil.StartCalmpaneClaude(t, t.TempDir(), testutil.FakeClaudeScript{
		SessionID: "2a7f4c90-3e5b-4d16-a8c2-9f0e6b1d3a57",
		Replies:   map[string]string{"say hello": "Hello from the fake Claude."},
	})
	calmpane.SendKeys(t, "say hello\r")
	calmpane.WaitForText(t, "Hello from the fake Claude.")
	calmpane.SendKeys(t, "/exit\r")
	exitCode := calmpane.WaitForExitCode(t)
	require.Equal(t, 0, exitCode)
}

func zenExitsWithoutErrorWhenClaudeExitsRightAfterSessionStart(t *testing.T) {
	calmpane := testutil.SpawnCalmpaneClaude(t, t.TempDir(), testutil.FakeClaudeScript{
		SessionID: "5c1e8b37-9d24-4f60-b3a8-7e2d0f6c9b14",
		ExitsAt:   testutil.ExitAfterSessionStart,
	})
	exitCode := calmpane.WaitForExitCode(t)
	screen := calmpane.Screen()
	require.NotContains(t, screen, "exited before it started a session")
	require.Equal(t, 0, exitCode)
}

func zenReportsClaudeNeverStartedWhenClaudeExitsBeforeSessionStart(t *testing.T) {
	calmpane := testutil.SpawnCalmpaneClaude(t, t.TempDir(), testutil.FakeClaudeScript{
		SessionID: "8e3a6d52-1b7f-4c09-9a4e-2f5b8c0d7e61",
		ExitsAt:   testutil.ExitBeforeSessionStart,
	})
	exitCode := calmpane.WaitForExitCode(t)
	screen := calmpane.Screen()
	require.Contains(t, screen, "Claude exited before it started a session (exit code 0). Its last screen:\nFake Claude Code")
	require.Equal(t, 1, exitCode)
}
