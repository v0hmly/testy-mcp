package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/v0hmly/testy-mcp/internal/mcpserver"
	"github.com/v0hmly/testy-mcp/internal/session"
	"github.com/v0hmly/testy-mcp/internal/testy"
)

const usage = "Usage: testy-mcp-server [init URL | login [--username USER --password-stdin]]"

func run(ctx context.Context, args []string) error {
	if len(args) > 0 {
		switch args[0] {
		case "init":
			if len(args) != 2 {
				return errors.New(usage)
			}
			if err := session.Init(args[1]); err != nil {
				return err
			}
			fmt.Fprintln(os.Stderr, "TestY address saved. Run testy-mcp-server login.")
			return nil
		case "login":
			return session.Login(ctx, args[1:], os.Stdin, os.Stderr)
		case "-h", "--help", "help":
			fmt.Fprintln(os.Stderr, usage)
			return nil
		default:
			return errors.New(usage)
		}
	}
	baseURL, token, err := session.Current()
	if err != nil {
		return err
	}
	return mcpserver.New(testy.New(baseURL, token)).Run(ctx, &mcp.StdioTransport{})
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
