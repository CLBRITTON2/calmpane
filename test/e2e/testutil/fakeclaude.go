//go:build windows

package testutil

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"
	"golang.org/x/sys/windows"
)

// FakeClaudeScriptEnv makes the test binary act as Claude Code, following the FakeClaudeScript in the JSON file it
// names.
const FakeClaudeScriptEnv = "CALMPANE_FAKE_CLAUDE_SCRIPT"

// FakeClaudeScript is what the fake Claude answers. A prompt in neither map gets no reply and ends its turn.
type FakeClaudeScript struct {
	SessionID string
	// Replies maps a prompt to the reply that ends its turn.
	Replies map[string]string
	// RepliesWorkingUntilEsc maps a prompt to a reply after which the turn keeps working until Esc.
	RepliesWorkingUntilEsc map[string]string
	// ExitsAt, when set, makes the fake exit there instead of taking input.
	ExitsAt FakeClaudeExitPoint
}

type FakeClaudeExitPoint string

const (
	// ExitBeforeSessionStart is where Claude Code exits when the trust dialog's No, exit is picked.
	ExitBeforeSessionStart FakeClaudeExitPoint = "before SessionStart"
	ExitAfterSessionStart  FakeClaudeExitPoint = "after SessionStart"
)

type hookCommand struct {
	Command string `json:"command"`
}

type hookMatcher struct {
	Hooks []hookCommand `json:"hooks"`
}

type hookSettings struct {
	Hooks map[string][]hookMatcher `json:"hooks"`
}

// sessionsFile is ~\.claude\sessions\<pid>.json, which Claude Code keeps while it runs.
type sessionsFile struct {
	PID       int    `json:"pid"`
	SessionID string `json:"sessionId"`
	Cwd       string `json:"cwd"`
	Status    string `json:"status"`
}

type hookInput struct {
	SessionID      string `json:"session_id"`
	TranscriptPath string `json:"transcript_path"`
	Cwd            string `json:"cwd"`
	HookEventName  string `json:"hook_event_name"`
}

type userMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type userRecord struct {
	Type      string      `json:"type"`
	Timestamp string      `json:"timestamp"`
	Message   userMessage `json:"message"`
}

type textBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type assistantMessage struct {
	Role    string      `json:"role"`
	Content []textBlock `json:"content"`
}

type assistantRecord struct {
	Type      string           `json:"type"`
	Timestamp string           `json:"timestamp"`
	Message   assistantMessage `json:"message"`
}

type fakeClaude struct {
	script           FakeClaudeScript
	settings         hookSettings
	gitBash          string
	cwd              string
	transcriptPath   string
	sessionsFilePath string
	width            int
	// screenRows are the rows above the input box.
	screenRows []string
	draft      string
	working    bool
}

// RunFakeClaude acts as Claude Code 2.1.334 started as `claude --settings <file>`.
func RunFakeClaude(scriptFile string, arguments []string) error {
	if len(arguments) != 2 || arguments[0] != "--settings" {
		return fmt.Errorf("the fake Claude takes --settings <file>, not %q", arguments)
	}
	scriptJSON, err := os.ReadFile(scriptFile)
	if err != nil {
		return err
	}
	claude := fakeClaude{}
	if err := json.Unmarshal(scriptJSON, &claude.script); err != nil {
		return fmt.Errorf("decode %s: %w", scriptFile, err)
	}
	settingsJSON, err := os.ReadFile(arguments[1])
	if err != nil {
		return err
	}
	if err := json.Unmarshal(settingsJSON, &claude.settings); err != nil {
		return fmt.Errorf("decode %s: %w", arguments[1], err)
	}
	// Claude Code runs hooks in the bash.exe of the Git for Windows that git on PATH belongs to
	git, err := exec.LookPath("git")
	if err != nil {
		return fmt.Errorf("find Git Bash for the fake Claude's hooks: %w", err)
	}
	for dir := filepath.Dir(git); dir != filepath.Dir(dir) && claude.gitBash == ""; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, "bin", "bash.exe")); err == nil {
			claude.gitBash = filepath.Join(dir, "bin", "bash.exe")
		}
	}
	if claude.gitBash == "" {
		return fmt.Errorf("no bin\\bash.exe in a folder above %s", git)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	claude.cwd, err = os.Getwd()
	if err != nil {
		return err
	}
	projectName := regexp.MustCompile(`[^a-zA-Z0-9]`).ReplaceAllString(claude.cwd, "-")
	claude.transcriptPath = filepath.Join(home, ".claude", "projects", projectName, claude.script.SessionID+".jsonl")
	claude.sessionsFilePath = filepath.Join(home, ".claude", "sessions", strconv.Itoa(os.Getpid())+".json")
	sessionsFileJSON, err := json.Marshal(sessionsFile{PID: os.Getpid(), SessionID: claude.script.SessionID,
		Cwd: claude.cwd, Status: "idle"})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(claude.sessionsFilePath), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(claude.sessionsFilePath, sessionsFileJSON, 0o600); err != nil {
		return err
	}
	if _, err := term.MakeRaw(os.Stdin.Fd()); err != nil {
		return fmt.Errorf("make the fake Claude's console input raw: %w", err)
	}
	stdout := windows.Handle(os.Stdout.Fd())
	var outputMode uint32
	if err := windows.GetConsoleMode(stdout, &outputMode); err != nil {
		return fmt.Errorf("read the fake Claude's console output mode: %w", err)
	}
	if err := windows.SetConsoleMode(stdout, outputMode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING); err != nil {
		return fmt.Errorf("enable VT output in the fake Claude's console: %w", err)
	}
	claude.width, _, err = term.GetSize(os.Stdout.Fd())
	if err != nil {
		return err
	}
	claude.screenRows = []string{"Fake Claude Code"}
	if err := claude.draw(); err != nil {
		return err
	}
	if claude.script.ExitsAt == ExitBeforeSessionStart {
		return os.Remove(claude.sessionsFilePath)
	}
	if err := claude.runHooks("SessionStart"); err != nil {
		return err
	}
	if claude.script.ExitsAt == ExitAfterSessionStart {
		return os.Remove(claude.sessionsFilePath)
	}
	return claude.takeInput()
}

// draw redraws the whole screen: the rows, then the input box between two rules, its first row starting with ❯ and a
// no-break space as Claude Code's does.
func (claude *fakeClaude) draw() error {
	rule := strings.Repeat("─", claude.width)
	screen := "\x1b[H\x1b[2J" + strings.Join(claude.screenRows, "\r\n") + "\r\n" + rule + "\r\n❯\u00a0" + claude.draft +
		"\r\n" + rule + "\r\n"
	_, err := os.Stdout.WriteString(screen)
	return err
}

func (claude *fakeClaude) runHooks(hookEvent string) error {
	hookStdin, err := json.Marshal(hookInput{SessionID: claude.script.SessionID, TranscriptPath: claude.transcriptPath,
		Cwd: claude.cwd, HookEventName: hookEvent})
	if err != nil {
		return err
	}
	for _, matcher := range claude.settings.Hooks[hookEvent] {
		for _, hook := range matcher.Hooks {
			command := exec.Command(claude.gitBash, "-c", hook.Command)
			command.Stdin = bytes.NewReader(hookStdin)
			if output, err := command.CombinedOutput(); err != nil {
				return fmt.Errorf("the %s hook %q failed: %w\n%s", hookEvent, hook.Command, err, output)
			}
		}
	}
	return nil
}

func transcriptTimestamp() string {
	return time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
}

func (claude *fakeClaude) appendTranscriptLine(recordJSON []byte, marshalErr error) error {
	if marshalErr != nil {
		return marshalErr
	}
	if err := os.MkdirAll(filepath.Dir(claude.transcriptPath), 0o700); err != nil {
		return err
	}
	transcript, err := os.OpenFile(claude.transcriptPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, writeErr := transcript.Write(append(recordJSON, '\n'))
	return errors.Join(writeErr, transcript.Close())
}

// takeInput reads the console until the prompt /exit.
func (claude *fakeClaude) takeInput() error {
	unread := ""
	input := make([]byte, 4096)
	for {
		length, err := os.Stdin.Read(input)
		if err != nil {
			return fmt.Errorf("read the fake Claude's input: %w", err)
		}
		unread += string(input[:length])
	keys:
		for unread != "" {
			switch {
			case strings.HasPrefix(unread, ansi.BracketedPasteStart):
				pasted, afterPaste, pasteEnded := strings.Cut(unread[len(ansi.BracketedPasteStart):], ansi.BracketedPasteEnd)
				if !pasteEnded {
					break keys
				}
				claude.draft += pasted
				unread = afterPaste
			case unread == "\x1b":
				claude.interrupt()
				unread = ""
			case strings.HasPrefix(unread, "\x1b["):
				// A key or terminal reply the fake has no use for: CSI parameters up to a final byte
				finalByte := strings.IndexFunc(unread[2:], func(char rune) bool { return char >= 0x40 && char <= 0x7e })
				if finalByte < 0 {
					break keys
				}
				unread = unread[2+finalByte+1:]
			case strings.HasPrefix(unread, "\x1b"):
				unread = unread[2:]
			case strings.HasPrefix(unread, "\r"):
				prompt := claude.draft
				claude.draft = ""
				unread = unread[1:]
				if prompt == "/exit" {
					return os.Remove(claude.sessionsFilePath)
				}
				if err := claude.answer(prompt); err != nil {
					return err
				}
			case strings.HasPrefix(unread, "\x15"):
				claude.draft = ""
				unread = unread[1:]
			default:
				_, size := utf8.DecodeRuneInString(unread)
				claude.draft += unread[:size]
				unread = unread[size:]
			}
		}
		if err := claude.draw(); err != nil {
			return err
		}
	}
}

func (claude *fakeClaude) answer(prompt string) error {
	claude.screenRows = append(claude.screenRows, "> "+prompt)
	if err := claude.appendTranscriptLine(json.Marshal(userRecord{Type: "user", Timestamp: transcriptTimestamp(),
		Message: userMessage{Role: "user", Content: prompt}})); err != nil {
		return err
	}
	if err := claude.runHooks("UserPromptSubmit"); err != nil {
		return err
	}
	reply, endsTurn := claude.script.Replies[prompt]
	if !endsTurn {
		reply = claude.script.RepliesWorkingUntilEsc[prompt]
	}
	if reply != "" {
		claude.screenRows = append(claude.screenRows, reply)
		if err := claude.appendTranscriptLine(json.Marshal(assistantRecord{Type: "assistant",
			Timestamp: transcriptTimestamp(), Message: assistantMessage{Role: "assistant",
				Content: []textBlock{{Type: "text", Text: reply}}}})); err != nil {
			return err
		}
	}
	if _, working := claude.script.RepliesWorkingUntilEsc[prompt]; working {
		claude.working = true
		return nil
	}
	return claude.runHooks("Stop")
}

// interrupt ends a working turn without a hook, as Claude Code 2.1.330 does. Claude takes Esc while idle as the
// first of the two that open its rewind menu, which the fake has none of.
func (claude *fakeClaude) interrupt() {
	if !claude.working {
		return
	}
	claude.working = false
	claude.screenRows = append(claude.screenRows, "Interrupted · What should Claude do instead?")
}
