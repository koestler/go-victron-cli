package cmd

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const executeEnv = "GO_VICTRON_CLI_TEST_EXECUTE"

// TestMain makes the test binary behave like the real one if executeEnv is set.
func TestMain(m *testing.M) {
	if os.Getenv(executeEnv) != "" {
		Execute()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// TestExitCode only covers invocations that end before the bluetooth adapter is opened.
func TestExitCode(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")

	tests := []struct {
		args []string
		code int
	}{
		{nil, 0},
		{[]string{"veble"}, 0},
		{[]string{"vedirect"}, 0},
		{[]string{"veble", "stream", "--help"}, 0},

		{[]string{"nope"}, 2},
		{[]string{"veble", "scan"}, 2},
		{[]string{"veble", "discover", "x"}, 2},
		{[]string{"veble", "fetchall"}, 2},
		{[]string{"veble", "fetchall", "a=b", "c=d"}, 2},
		{[]string{"veble", "fetchall", "a=b"}, 2},
		{[]string{"veble", "stream"}, 2},
		{[]string{"veble", "stream", "a=b"}, 2},
		{[]string{"veble", "decode"}, 2},
		{[]string{"veble", "decode", "a=b"}, 2},
		{[]string{"veble", "decode", "--registers", "a=b"}, 2},
		{[]string{"vedirect", "--device", missing}, 2},
		{[]string{"vedirect", "discover", "x"}, 2},
		{[]string{"vedirect", "fetchall"}, 2},
		{[]string{"vedirect", "fetchall", missing, missing}, 2},
		{[]string{"vedirect", "fetchall", missing}, 2},
		{[]string{"vedirect", "stream"}, 2},
		{[]string{"vedirect", "stream", missing, missing}, 2},
		{[]string{"vedirect", "stream", missing}, 2},
		{[]string{"vedirect", "fetchall", "--io-log", filepath.Join(missing, "log"), missing}, 2},
	}
	for _, tt := range tests {
		t.Run(filepath.Join(append([]string{"cli"}, tt.args...)...), func(t *testing.T) {
			c := exec.Command(os.Args[0], tt.args...)
			c.Env = append(os.Environ(), executeEnv+"=1")
			var stdout, stderr bytes.Buffer
			c.Stdout, c.Stderr = &stdout, &stderr
			err := c.Run()

			if tt.code == 0 {
				require.NoError(t, err)
				assert.NotEmpty(t, stdout.String())
				assert.Empty(t, stderr.String())
				return
			}
			var exitErr *exec.ExitError
			require.ErrorAs(t, err, &exitErr)
			assert.Equal(t, tt.code, exitErr.ExitCode())
			assert.Empty(t, stdout.String())
			assert.Contains(t, stderr.String(), "Error: ")
		})
	}
}

func TestCtxError(t *testing.T) {
	assert.NoError(t, ctxError(t.Context()))

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	assert.NoError(t, ctxError(ctx))

	errScan := errors.New("scan error")
	ctx, cancelCause := context.WithCancelCause(t.Context())
	cancelCause(errScan)
	assert.Equal(t, errScan, ctxError(ctx))
}
