//go:build windows

package e2e_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/CLBRITTON2/calmpane/test/e2e/testutil"
	"github.com/stretchr/testify/require"
)

func TestPrompt(t *testing.T) {
	t.Run("claudesReplyShowsUnderTheTypedPrompt", claudesReplyShowsUnderTheTypedPrompt)
}

func claudesReplyShowsUnderTheTypedPrompt(t *testing.T) {
	calmpane := testutil.StartCalmpaneClaude(t, t.TempDir(), testutil.FakeClaudeScript{
		SessionID: "5f0c6a52-1d8e-4c3b-9a57-2b8e0f4d6c11",
		Replies:   map[string]string{"say hello": "Hello from the fake Claude."},
	})
	calmpane.SendKeys(t, "say hello")
	calmpane.WaitForText(t, "> say hello")
	calmpane.SendKeys(t, "\r")
	screen := calmpane.WaitForText(t, "Hello from the fake Claude.")
	rows := strings.Split(screen, "\n")
	promptRow := slices.Index(rows, " > say hello")
	require.NotEqual(t, -1, promptRow, screen)
	replyRow := slices.Index(rows, " Hello from the fake Claude.")
	require.Equal(t, promptRow+2, replyRow, "the reply is not under the prompt:\n%s", screen)
}
