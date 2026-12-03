//go:build windows

package e2e_test

import (
	"testing"

	"github.com/CLBRITTON2/calmpane/test/e2e/testutil"
)

func TestInterrupt(t *testing.T) {
	t.Run("escInterruptsWorkingClaude", escInterruptsWorkingClaude)
}

func escInterruptsWorkingClaude(t *testing.T) {
	calmpane := testutil.StartCalmpaneClaude(t, t.TempDir(), testutil.FakeClaudeScript{
		SessionID:              "c41d9e6b-7f20-4a85-8e3c-5b1a0d2f7e94",
		RepliesWorkingUntilEsc: map[string]string{"count the files": "Counting them."},
	})
	calmpane.SendKeys(t, "count the files\r")
	calmpane.WaitForText(t, "Counting them.")
	calmpane.WaitForText(t, "Working...")
	calmpane.SendKeys(t, "\x1b")
	calmpane.WaitForTextGone(t, "Working...")
	calmpane.SendKeys(t, "\x1bx")
	calmpane.WaitForText(t, "Interrupted · What should Claude do instead?")
}
