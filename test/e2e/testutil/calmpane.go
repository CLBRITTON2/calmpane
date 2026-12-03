//go:build windows

package testutil

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/conpty"
	"github.com/charmbracelet/x/vt"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/windows"
)

// Calmpane is a `calmpane claude` running in a pseudo-console, whose screen a terminal emulator keeps.
type Calmpane struct {
	pseudoConsole *conpty.ConPty
	emulator      *vt.SafeEmulator
	screenChanged chan struct{}
	// exitCode and exitErr are set before exited is closed.
	exitCode uint32
	exitErr  error
	exited   chan struct{}
	// closing is set before the pseudo-console closes, which fails a read of calmpane's screen.
	closing atomic.Bool
	// outputErr is set before outputDone is closed.
	outputErr  error
	outputDone chan struct{}
	forwardErr chan error
}

// The copy of the test binary acts as Claude when FakeClaudeScriptEnv is set.
func BuildCalmpaneAndFakeClaude() (string, error) {
	buildDir, err := os.MkdirTemp("", "calmpane-e2e-")
	if err != nil {
		return "", err
	}
	calmpane := filepath.Join(buildDir, "calmpane.exe")
	output, err := exec.Command("go", "build", "-o", calmpane, "github.com/CLBRITTON2/calmpane/cmd/calmpane").CombinedOutput()
	if err != nil {
		return "", errors.Join(fmt.Errorf("build calmpane: %w\n%s", err, output), os.RemoveAll(buildDir))
	}
	testBinary, err := os.Executable()
	if err != nil {
		return "", errors.Join(err, os.RemoveAll(buildDir))
	}
	testBinaryContent, err := os.ReadFile(testBinary)
	if err != nil {
		return "", errors.Join(err, os.RemoveAll(buildDir))
	}
	if err := os.WriteFile(filepath.Join(buildDir, "claude.exe"), testBinaryContent, 0o700); err != nil {
		return "", errors.Join(fmt.Errorf("copy the test binary as the fake claude.exe: %w", err), os.RemoveAll(buildDir))
	}
	return buildDir, nil
}

// StartCalmpaneClaude returns once zen draws its input, since keys sent earlier are lost.
func StartCalmpaneClaude(t *testing.T, home string, script FakeClaudeScript) *Calmpane {
	t.Helper()
	calmpane := SpawnCalmpaneClaude(t, home, script)
	calmpane.WaitForText(t, "─\n >")
	return calmpane
}

// SpawnCalmpaneClaude returns at once, for a fake Claude that can exit before zen draws its input.
func SpawnCalmpaneClaude(t *testing.T, home string, script FakeClaudeScript) *Calmpane {
	t.Helper()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	// calmpane leaves its hook settings folder in TEMP when the pseudo-console's close kills it
	tempDir := t.TempDir()
	t.Setenv("TEMP", tempDir)
	t.Setenv("TMP", tempDir)
	scriptJSON, err := json.Marshal(script)
	require.NoError(t, err)
	scriptFile := filepath.Join(home, "fake-claude-script.json")
	err = os.WriteFile(scriptFile, scriptJSON, 0o600)
	require.NoError(t, err)
	t.Setenv(FakeClaudeScriptEnv, scriptFile)
	executable, err := exec.LookPath("calmpane")
	require.NoError(t, err)
	pseudoConsole, err := conpty.New(100, 30, 0)
	require.NoError(t, err)
	_, processHandle, err := pseudoConsole.Spawn(executable, []string{executable, "claude"},
		&syscall.ProcAttr{Dir: t.TempDir()})
	require.NoError(t, err)
	calmpane := &Calmpane{pseudoConsole: pseudoConsole, emulator: vt.NewSafeEmulator(100, 30),
		screenChanged: make(chan struct{}, 1), exited: make(chan struct{}), outputDone: make(chan struct{}),
		forwardErr: make(chan error, 1)}
	go calmpane.copyOutputToEmulator()
	go calmpane.forwardEmulatorReplies()
	go calmpane.waitForExit(windows.Handle(processHandle))
	t.Cleanup(func() { calmpane.close(t, windows.Handle(processHandle)) })
	return calmpane
}

func (calmpane *Calmpane) copyOutputToEmulator() {
	defer close(calmpane.outputDone)
	output := make([]byte, 64*1024)
	for {
		length, err := calmpane.pseudoConsole.Read(output)
		if length > 0 {
			if _, writeErr := calmpane.emulator.Write(output[:length]); writeErr != nil {
				calmpane.outputErr = writeErr
				return
			}
			select {
			case calmpane.screenChanged <- struct{}{}:
			default:
			}
		}
		if err != nil {
			if !calmpane.closing.Load() {
				calmpane.outputErr = err
			}
			return
		}
	}
}

// forwardEmulatorReplies writes the emulator's replies to the terminal queries calmpane sends back to calmpane.
func (calmpane *Calmpane) forwardEmulatorReplies() {
	_, err := io.Copy(calmpane.pseudoConsole, calmpane.emulator)
	if calmpane.closing.Load() {
		calmpane.forwardErr <- nil
		return
	}
	calmpane.forwardErr <- errors.Join(errors.New("calmpane takes no more input"), err)
}

func (calmpane *Calmpane) waitForExit(processHandle windows.Handle) {
	defer close(calmpane.exited)
	_, waitErr := windows.WaitForSingleObject(processHandle, windows.INFINITE)
	calmpane.exitErr = errors.Join(waitErr, windows.GetExitCodeProcess(processHandle, &calmpane.exitCode))
}

func (calmpane *Calmpane) close(t *testing.T, processHandle windows.Handle) {
	calmpane.closePseudoConsoleAndReadFinalFrame(t)
	<-calmpane.exited
	require.NoError(t, calmpane.exitErr)
	handleErr := windows.CloseHandle(processHandle)
	require.NoError(t, handleErr)
	emulatorErr := calmpane.emulator.Close()
	require.NoError(t, emulatorErr)
	forwardErr := <-calmpane.forwardErr
	require.NoError(t, forwardErr)
}

// closePseudoConsoleAndReadFinalFrame takes the frame ClosePseudoConsole paints, which holds output calmpane wrote
// just before it exited. ConPty.Close runs once, so a second call only waits.
func (calmpane *Calmpane) closePseudoConsoleAndReadFinalFrame(t *testing.T) {
	calmpane.closing.Store(true)
	closeErr := calmpane.pseudoConsole.Close()
	require.NoError(t, closeErr)
	<-calmpane.outputDone
	require.NoError(t, calmpane.outputErr)
}

// SendKeys writes keys as a terminal sends them: "\r" is enter, "\x1b" is Esc, "\x1bx" is alt+x.
func (calmpane *Calmpane) SendKeys(t *testing.T, keys string) {
	t.Helper()
	_, err := calmpane.pseudoConsole.Write([]byte(keys))
	require.NoError(t, err)
}

func (calmpane *Calmpane) Screen() string {
	rows := strings.Split(ansi.Strip(calmpane.emulator.Render()), "\n")
	for rowIndex, row := range rows {
		rows[rowIndex] = strings.TrimRight(row, " \r")
	}
	return strings.Join(rows, "\n")
}

func (calmpane *Calmpane) WaitForText(t *testing.T, text string) string {
	t.Helper()
	return calmpane.waitForScreen(t, fmt.Sprintf("%q on the screen", text),
		func(screen string) bool { return strings.Contains(screen, text) })
}

func (calmpane *Calmpane) WaitForTextGone(t *testing.T, text string) {
	t.Helper()
	calmpane.waitForScreen(t, fmt.Sprintf("%q gone from the screen", text),
		func(screen string) bool { return !strings.Contains(screen, text) })
}

func (calmpane *Calmpane) waitForScreen(t *testing.T, wanted string, matches func(screen string) bool) string {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		screen := calmpane.Screen()
		if matches(screen) {
			return screen
		}
		select {
		case <-calmpane.screenChanged:
		case <-calmpane.exited:
			require.Failf(t, "calmpane exited", "waiting for %s. Its last screen:\n%s", wanted, calmpane.Screen())
		case <-deadline:
			require.Failf(t, "screen did not match", "waited 10 s for %s. The last screen:\n%s", wanted, screen)
		}
	}
}

// WaitForExitCode closes the pseudo-console once calmpane exits, so Screen then holds what calmpane printed last.
func (calmpane *Calmpane) WaitForExitCode(t *testing.T) int {
	t.Helper()
	select {
	case <-calmpane.exited:
		require.NoError(t, calmpane.exitErr)
		calmpane.closePseudoConsoleAndReadFinalFrame(t)
		return int(calmpane.exitCode)
	case <-time.After(10 * time.Second):
		require.Failf(t, "calmpane still runs", "waited 10 s for it to exit. Its last screen:\n%s", calmpane.Screen())
		return 0
	}
}
