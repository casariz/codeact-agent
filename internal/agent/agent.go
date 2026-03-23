package agent

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/casariz/codeact-agent/internal/executor"
	"github.com/casariz/codeact-agent/internal/llm"
)

// EventType identifies what happened in the agent loop.
type EventType int

const (
	EventThinking        EventType = iota // LLM is being called
	EventCodeGenerated                    // code block was extracted
	EventExecuting                        // code is being run
	EventExecutionResult                  // execution finished
	EventAnswer                           // final text answer (no code blocks)
	EventError                            // something went wrong
)

// Event is emitted during the agent loop so the caller can render progress.
type Event struct {
	Type    EventType
	Content string
}

// codeBlock is a fenced code block parsed from the LLM response.
type codeBlock struct {
	Language string
	Code     string
}

// Agent orchestrates the CodeAct loop: LLM → code → execute → feedback.
type Agent struct {
	llm      *llm.Client
	exec     *executor.Executor
	maxIter  int
	onEvent  func(Event)
	sytemPmt string
}

// New creates an Agent.
func New(client *llm.Client, exec *executor.Executor, maxIter int, onEvent func(Event)) *Agent {
	return &Agent{
		llm:      client,
		exec:     exec,
		maxIter:  maxIter,
		onEvent:  onEvent,
		sytemPmt: buildSystemPrompt(exec.WorkDir),
	}
}

// Reset clears the agent's conversation state so a fresh task can begin.
func (a *Agent) Reset() {
	// The agent currently builds messages per-Run call, so Reset is a no-op
	// placeholder. It exists so the REPL can signal a "clear" intent.
}

// Run executes the CodeAct loop for the given task and returns the final answer.
func (a *Agent) Run(ctx context.Context, task string) (string, error) {
	messages := []llm.Message{
		{Role: "user", Content: task},
	}

	for i := 0; i < a.maxIter; i++ {
		a.emit(Event{Type: EventThinking, Content: fmt.Sprintf("Iteration %d/%d — calling LLM", i+1, a.maxIter)})

		response, err := a.llm.SendMessage(ctx, a.sytemPmt, messages)
		if err != nil {
			return "", fmt.Errorf("LLM call failed: %w", err)
		}

		messages = append(messages, llm.Message{Role: "assistant", Content: response})

		blocks := extractCodeBlocks(response)

		// No code blocks → the agent is done, this is the final answer.
		if len(blocks) == 0 {
			a.emit(Event{Type: EventAnswer, Content: response})
			return response, nil
		}

		// Execute every code block and collect results.
		var results strings.Builder
		for j, block := range blocks {
			a.emit(Event{Type: EventCodeGenerated, Content: fmt.Sprintf("[%s] block %d:\n%s", block.Language, j+1, block.Code)})
			a.emit(Event{Type: EventExecuting, Content: fmt.Sprintf("Running %s block %d ...", block.Language, j+1)})

			var res *executor.Result
			var execErr error

			switch block.Language {
			case "go":
				res, execErr = a.exec.RunGoCode(block.Code)
			case "bash", "sh":
				res, execErr = a.exec.RunBashCode(block.Code)
			default:
				results.WriteString(fmt.Sprintf("[block %d] unsupported language: %s\n", j+1, block.Language))
				continue
			}

			if execErr != nil {
				msg := fmt.Sprintf("[block %d] could not execute: %s", j+1, execErr)
				a.emit(Event{Type: EventError, Content: msg})
				results.WriteString(msg + "\n")
				continue
			}

			output := formatResult(res)
			a.emit(Event{Type: EventExecutionResult, Content: output})
			results.WriteString(fmt.Sprintf("[block %d] %s\n", j+1, output))
		}

		// Feed execution output back so the LLM can iterate.
		messages = append(messages, llm.Message{
			Role:    "user",
			Content: "Execution results:\n" + results.String(),
		})
	}

	return "", fmt.Errorf("reached maximum iterations (%d) without a final answer", a.maxIter)
}

func (a *Agent) emit(e Event) {
	if a.onEvent != nil {
		a.onEvent(e)
	}
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

var codeBlockRe = regexp.MustCompile("(?s)```(go|bash|sh)\n(.*?)```")

func extractCodeBlocks(text string) []codeBlock {
	matches := codeBlockRe.FindAllStringSubmatch(text, -1)
	blocks := make([]codeBlock, 0, len(matches))
	for _, m := range matches {
		blocks = append(blocks, codeBlock{Language: m[1], Code: strings.TrimSpace(m[2])})
	}
	return blocks
}

func formatResult(r *executor.Result) string {
	var parts []string
	if r.Stdout != "" {
		parts = append(parts, "stdout:\n"+r.Stdout)
	}
	if r.Stderr != "" {
		parts = append(parts, "stderr:\n"+r.Stderr)
	}
	if r.Error != nil {
		parts = append(parts, fmt.Sprintf("error: %s", r.Error))
	}
	parts = append(parts, fmt.Sprintf("(exit code: %d, duration: %s)", r.ExitCode, r.Duration))
	return strings.Join(parts, "\n")
}

func buildSystemPrompt(workDir string) string {
	fence := "```"
	return `You are a CodeAct agent — a developer assistant that uses executable code as its action mechanism.

Instead of describing actions in plain text, you WRITE AND EXECUTE code to accomplish tasks.

## How it works

1. The user gives you a task.
2. You write a fenced code block to execute.
3. You receive the execution output.
4. You iterate if needed, or provide your final answer in plain text (no code blocks).

## Supported languages

### Go — for data processing, file analysis, complex logic
` + fence + `go
package main

import "fmt"

func main() {
    fmt.Println("result")
}
` + fence + `

### Bash — for quick commands, system operations
` + fence + `bash
echo "result"
` + fence + `

## Rules

- Each Go block must be a COMPLETE runnable program (package main + func main).
- Bash blocks run with bash -e (exit on first error).
- You may use the entire Go standard library.
- Working directory: ` + workDir + `
- Output is limited to 10 000 characters; keep your printed output concise.
- When the task is complete, respond in plain text WITHOUT any code blocks. That signals "done".
- If execution fails, read the error carefully and fix your code in the next iteration.
- Prefer bash for simple file/system operations and Go for anything more involved.
- Do NOT ask the user for clarification — make reasonable assumptions.
- Keep iterating until the task is fully complete.
`
}
