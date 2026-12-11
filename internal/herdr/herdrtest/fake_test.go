package herdrtest

import (
	"fmt"
	"runtime"
	"testing"

	"github.com/CLBRITTON2/calmpane/internal/herdr"
	"github.com/stretchr/testify/require"
)

func TestFake(t *testing.T) {
	t.Run("fakeFailsWhenPackageHasNoMain", fakeFailsWhenPackageHasNoMain)
}

// fatalRecorder ends the goroutine on Fatal as testing.T does, keeping the message instead of failing the test.
type fatalRecorder struct {
	testing.TB
	fatalMessage string
}

func (recorder *fatalRecorder) Fatal(arguments ...any) {
	recorder.fatalMessage = fmt.Sprint(arguments...)
	runtime.Goexit()
}

func fakeFailsWhenPackageHasNoMain(t *testing.T) {
	recorder := &fatalRecorder{TB: t}
	fakeDone := make(chan struct{})
	go func() {
		defer close(fakeDone)
		panes := []herdr.Pane{ClaudePane("w1:1", true)}
		Fake(recorder, panes)
	}()
	<-fakeDone
	require.Equal(t, "herdrtest.Fake needs a TestMain in the calling package that calls herdrtest.Main(m)",
		recorder.fatalMessage)
}
