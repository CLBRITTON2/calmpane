//go:build windows

package e2e_test

import (
	"fmt"
	"os"
	"testing"

	"github.com/CLBRITTON2/calmpane/test/e2e/testutil"
)

// TestMain acts as the fake Claude when calmpane started the test binary as claude, and otherwise builds calmpane.exe
// once and puts it first on PATH with the fake claude.exe.
func TestMain(m *testing.M) {
	if scriptFile := os.Getenv(testutil.FakeClaudeScriptEnv); scriptFile != "" {
		if err := testutil.RunFakeClaude(scriptFile, os.Args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	buildDir, err := testutil.BuildCalmpaneAndFakeClaude()
	if err != nil {
		panic(err)
	}
	if err := os.Setenv("PATH", buildDir+string(os.PathListSeparator)+os.Getenv("PATH")); err != nil {
		panic(err)
	}
	exitCode := m.Run()
	if err := os.RemoveAll(buildDir); err != nil {
		panic(err)
	}
	os.Exit(exitCode)
}
