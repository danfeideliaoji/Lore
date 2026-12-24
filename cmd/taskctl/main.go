// taskctl is the mTLS command-line client for the task platform's management RPCs.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

const (
	outputText = "text"
	outputJSON = "json"
)

type connectionOptions struct {
	Address    string
	CAFile     string
	CertFile   string
	KeyFile    string
	ServerName string
	RPCTimeout time.Duration
	Output     string
}

type command struct {
	Name           string
	Connection     connectionOptions
	Type           string
	IdempotencyKey string
	Payload        []byte
	MaxAttempts    uint64
	TaskID         string
	WatchTimeout   time.Duration
	WatchInterval  time.Duration
}

func main() {
	exitCode, err := run(context.Background(), os.Args[1:], os.Stdout)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
	os.Exit(exitCode)
}

func run(ctx context.Context, args []string, output io.Writer) (int, error) {
	command, err := parseCommand(args, os.ReadFile)
	if err != nil {
		return 2, err
	}
	dialContext, cancel := context.WithTimeout(ctx, command.Connection.RPCTimeout)
	defer cancel()
	connection, service, err := dial(dialContext, command.Connection)
	if err != nil {
		return 1, err
	}
	defer connection.Close()
	task, exitCode, err := execute(ctx, service, command, waitContext)
	if err != nil {
		return exitCode, err
	}
	return exitCode, renderTask(output, command.Connection.Output, task)
}

func parseCommand(args []string, readFile func(string) ([]byte, error)) (command, error) {
	global := flag.NewFlagSet("taskctl", flag.ContinueOnError)
	global.SetOutput(io.Discard)
	result := command{Connection: connectionOptions{Address: "127.0.0.1:18443", ServerName: "localhost", RPCTimeout: 5 * time.Second, Output: outputText}}
	global.StringVar(&result.Connection.Address, "addr", result.Connection.Address, "Coordinator address")
	global.StringVar(&result.Connection.CAFile, "ca-file", "", "CA certificate")
	global.StringVar(&result.Connection.CertFile, "cert-file", "", "client certificate")
	global.StringVar(&result.Connection.KeyFile, "key-file", "", "client private key")
	global.StringVar(&result.Connection.ServerName, "server-name", result.Connection.ServerName, "TLS server name")
	global.DurationVar(&result.Connection.RPCTimeout, "rpc-timeout", result.Connection.RPCTimeout, "per RPC timeout")
	global.StringVar(&result.Connection.Output, "output", result.Connection.Output, "text or json")
	if err := global.Parse(args); err != nil {
		return command{}, fmt.Errorf("parse global flags: %w", err)
	}
	if strings.TrimSpace(result.Connection.CAFile) == "" || strings.TrimSpace(result.Connection.CertFile) == "" || strings.TrimSpace(result.Connection.KeyFile) == "" || result.Connection.RPCTimeout <= 0 || (result.Connection.Output != outputText && result.Connection.Output != outputJSON) {
		return command{}, errors.New("valid mTLS files, positive --rpc-timeout, and --output text|json are required")
	}
	remaining := global.Args()
	if len(remaining) == 0 {
		return command{}, errors.New("command is required: submit, get, cancel, or watch")
	}
	result.Name = remaining[0]
	if err := parseSubcommand(&result, remaining[1:], readFile); err != nil {
		return command{}, err
	}
	return result, nil
}

func parseSubcommand(result *command, args []string, readFile func(string) ([]byte, error)) error {
	flags := flag.NewFlagSet(result.Name, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	switch result.Name {
	case "submit":
		var inlinePayload, payloadFile string
		flags.StringVar(&result.Type, "type", "", "task type")
		flags.StringVar(&result.IdempotencyKey, "idempotency-key", "", "idempotency key")
		flags.StringVar(&inlinePayload, "payload", "", "raw payload")
		flags.StringVar(&payloadFile, "payload-file", "", "payload file")
		flags.Uint64Var(&result.MaxAttempts, "max-attempts", 1, "maximum attempts")
		if err := flags.Parse(args); err != nil {
			return fmt.Errorf("parse submit flags: %w", err)
		}
		payloadSet, payloadFileSet := false, false
		flags.Visit(func(item *flag.Flag) {
			payloadSet = payloadSet || item.Name == "payload"
			payloadFileSet = payloadFileSet || item.Name == "payload-file"
		})
		if flags.NArg() != 0 || strings.TrimSpace(result.Type) == "" || strings.TrimSpace(result.IdempotencyKey) == "" || result.MaxAttempts == 0 || payloadSet == payloadFileSet {
			return errors.New("submit requires --type, --idempotency-key, exactly one of --payload or --payload-file, and positive --max-attempts")
		}
		if payloadFile != "" {
			if readFile == nil {
				return errors.New("payload file reader is required")
			}
			payload, err := readFile(payloadFile)
			if err != nil {
				return fmt.Errorf("read payload file: %w", err)
			}
			result.Payload = payload
		} else {
			result.Payload = []byte(inlinePayload)
		}
	case "get", "cancel", "watch":
		if result.Name == "watch" {
			flags.DurationVar(&result.WatchTimeout, "timeout", 5*time.Minute, "total watch timeout")
			flags.DurationVar(&result.WatchInterval, "interval", time.Second, "watch interval")
		}
		if err := flags.Parse(args); err != nil {
			return fmt.Errorf("parse %s flags: %w", result.Name, err)
		}
		if flags.NArg() != 1 || strings.TrimSpace(flags.Arg(0)) == "" || (result.Name == "watch" && (result.WatchTimeout <= 0 || result.WatchInterval <= 0)) {
			return fmt.Errorf("%s requires a task ID%s", result.Name, map[bool]string{true: " and positive watch limits", false: ""}[result.Name == "watch"])
		}
		result.TaskID = flags.Arg(0)
	default:
		return fmt.Errorf("unknown command %q", result.Name)
	}
	return nil
}
