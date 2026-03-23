package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/casariz/codeact-agent/internal/agent"
	"github.com/casariz/codeact-agent/internal/executor"
	"github.com/casariz/codeact-agent/internal/llm"
)

const version = "0.1.0"

// ANSI colour helpers.
const (
	reset  = "\033[0m"
	bold   = "\033[1m"
	red    = "\033[31m"
	green  = "\033[32m"
	yellow = "\033[33m"
	cyan   = "\033[36m"
	gray   = "\033[90m"
)

func main() {
	model := flag.String("model", "gemini-2.5-flash", "Gemini model ID")
	maxIter := flag.Int("max-iter", 10, "Maximum agent iterations")
	timeout := flag.Duration("timeout", 30*time.Second, "Per-execution timeout")
	workDir := flag.String("dir", ".", "Working directory for code execution")
	showVersion := flag.Bool("version", false, "Show version and exit")

	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "%s%sCodeAct Agent%s v%s\n\n", bold, cyan, reset, version)
		fmt.Fprintf(os.Stderr, "Usage:\n")
		fmt.Fprintf(os.Stderr, "  codeact [flags] [task]        Run a one-shot task\n")
		fmt.Fprintf(os.Stderr, "  codeact [flags]               Start interactive REPL\n\n")
		fmt.Fprintf(os.Stderr, "Flags:\n")
		flag.PrintDefaults()
		fmt.Fprintf(os.Stderr, "\nEnvironment:\n")
		fmt.Fprintf(os.Stderr, "  GEMINI_API_KEY    API key for Google Gemini (required)\n")
		fmt.Fprintf(os.Stderr, "\nREPL commands:\n")
		fmt.Fprintf(os.Stderr, "  /help             Show available commands\n")
		fmt.Fprintf(os.Stderr, "  /model [id]       Show or change the current model\n")
		fmt.Fprintf(os.Stderr, "  /clear            Clear conversation history\n")
		fmt.Fprintf(os.Stderr, "  /info             Show current configuration\n")
		fmt.Fprintf(os.Stderr, "  exit, quit        Exit the REPL\n")
	}

	flag.Parse()

	if *showVersion {
		fmt.Printf("codeact v%s\n", version)
		return
	}

	// Remaining positional args are treated as a one-shot task.
	task := strings.TrimSpace(strings.Join(flag.Args(), " "))

	client, err := llm.NewClient(*model)
	if err != nil {
		die(err)
	}

	absDir, err := filepath.Abs(*workDir)
	if err != nil {
		die(err)
	}

	exec := executor.New(absDir, *timeout)

	ag := agent.New(client, exec, *maxIter, func(e agent.Event) {
		switch e.Type {
		case agent.EventThinking:
			fmt.Fprintf(os.Stderr, "%s[agent] %s%s\n", gray, e.Content, reset)
		case agent.EventCodeGenerated:
			fmt.Fprintf(os.Stderr, "%s[code]%s\n%s%s%s\n", cyan, reset, gray, e.Content, reset)
		case agent.EventExecuting:
			fmt.Fprintf(os.Stderr, "%s[exec] %s%s\n", yellow, e.Content, reset)
		case agent.EventExecutionResult:
			fmt.Fprintf(os.Stderr, "%s[result]%s\n%s\n", green, reset, e.Content)
		case agent.EventError:
			fmt.Fprintf(os.Stderr, "%s[error] %s%s\n", red, e.Content, reset)
		case agent.EventAnswer:
			// printed by the caller
		}
	})

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	if task != "" {
		runTask(ctx, ag, task)
		return
	}

	// Interactive REPL.
	fmt.Printf("%s%sCodeAct Agent%s v%s — powered by %s%s%s\n", bold, cyan, reset, version, cyan, *model, reset)
	fmt.Printf("Type a task, or %s/help%s for commands.\n\n", bold, reset)

	scanner := bufio.NewScanner(os.Stdin)
	for {
		fmt.Printf("%s> %s", bold, reset)
		if !scanner.Scan() {
			break
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		// REPL commands.
		switch {
		case line == "exit" || line == "quit":
			return
		case line == "/help":
			printREPLHelp()
			continue
		case line == "/clear":
			ag.Reset()
			fmt.Printf("%sConversation cleared.%s\n\n", green, reset)
			continue
		case line == "/info":
			fmt.Printf("  model:    %s\n", client.Model())
			fmt.Printf("  dir:      %s\n", absDir)
			fmt.Printf("  max-iter: %d\n", *maxIter)
			fmt.Printf("  timeout:  %s\n\n", *timeout)
			continue
		case strings.HasPrefix(line, "/model"):
			args := strings.TrimSpace(strings.TrimPrefix(line, "/model"))
			if args == "" {
				fmt.Printf("  current model: %s\n\n", client.Model())
			} else {
				client.SetModel(args)
				fmt.Printf("  model changed to: %s%s%s\n\n", cyan, args, reset)
			}
			continue
		case strings.HasPrefix(line, "/"):
			fmt.Printf("%sUnknown command: %s (type /help)%s\n\n", yellow, line, reset)
			continue
		}

		runTask(ctx, ag, line)
		fmt.Println()
	}
}

func printREPLHelp() {
	fmt.Println()
	fmt.Printf("  %s/help%s             Show this help\n", bold, reset)
	fmt.Printf("  %s/model [id]%s       Show or change model\n", bold, reset)
	fmt.Printf("  %s/clear%s            Clear conversation history\n", bold, reset)
	fmt.Printf("  %s/info%s             Show current configuration\n", bold, reset)
	fmt.Printf("  %sexit%s, %squit%s        Exit the REPL\n", bold, reset, bold, reset)
	fmt.Println()
}

func runTask(ctx context.Context, ag *agent.Agent, task string) {
	answer, err := ag.Run(ctx, task)
	if err != nil {
		if llm.IsInsufficientCredits(err) {
			fmt.Fprintf(os.Stderr, "%s[error] Gemini API sin cuota/credito suficiente.%s\n", red, reset)
			fmt.Fprintln(os.Stderr, "Acciones recomendadas:")
			fmt.Fprintln(os.Stderr, "  1. Revisa tu cuota y facturacion en Google AI Studio / Google Cloud.")
			fmt.Fprintln(os.Stderr, "  2. Verifica que GEMINI_API_KEY pertenezca a la cuenta correcta.")
			fmt.Fprintln(os.Stderr, "  3. Exporta nuevamente la clave y vuelve a ejecutar.")
			fmt.Fprintln(os.Stderr, "")
			fmt.Fprintf(os.Stderr, "%s[detalle] %s%s\n", gray, err, reset)
			return
		}
		fmt.Fprintf(os.Stderr, "%s[error] %s%s\n", red, err, reset)
		return
	}
	fmt.Printf("\n%s%s=== Respuesta ===%s\n%s\n", bold, green, reset, answer)
}

func die(err error) {
	fmt.Fprintf(os.Stderr, "%serror: %s%s\n", red, err, reset)
	os.Exit(1)
}
