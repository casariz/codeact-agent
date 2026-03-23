package executor

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"time"
)

const maxOutputSize = 10000

// Result holds the output of an executed code block.
type Result struct {
	Stdout   string
	Stderr   string
	ExitCode int
	Error    error
	Duration time.Duration
}

// Executor compiles and runs code blocks in an isolated process.
type Executor struct {
	WorkDir string
	Timeout time.Duration
}

// New creates an Executor rooted at workDir with the given timeout.
func New(workDir string, timeout time.Duration) *Executor {
	return &Executor{WorkDir: workDir, Timeout: timeout}
}

// RunGoCode writes code to a temp file and executes it with "go run".
func (e *Executor) RunGoCode(code string) (*Result, error) {
	tmpFile, err := os.CreateTemp("", "codeact_*.go")
	if err != nil {
		return nil, fmt.Errorf("creating temp file: %w", err)
	}
	defer os.Remove(tmpFile.Name())

	if _, err := tmpFile.WriteString(code); err != nil {
		tmpFile.Close()
		return nil, fmt.Errorf("writing code: %w", err)
	}
	tmpFile.Close()

	return e.run("go", []string{"run", tmpFile.Name()})
}

// RunBashCode executes a bash script.
func (e *Executor) RunBashCode(code string) (*Result, error) {
	return e.run("bash", []string{"-e", "-c", code})
}

func (e *Executor) run(bin string, args []string) (*Result, error) {
	ctx, cancel := context.WithTimeout(context.Background(), e.Timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = e.WorkDir

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	start := time.Now()
	err := cmd.Run()
	duration := time.Since(start)

	result := &Result{
		Stdout:   truncate(stdout.String(), maxOutputSize),
		Stderr:   truncate(stderr.String(), maxOutputSize),
		Duration: duration,
	}

	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			result.Error = fmt.Errorf("execution timed out after %s", e.Timeout)
		} else {
			result.Error = err
		}
		if exitErr, ok := err.(*exec.ExitError); ok {
			result.ExitCode = exitErr.ExitCode()
		} else {
			result.ExitCode = -1
		}
	}

	return result, nil
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "\n... [output truncated]"
}
