// Package serve implements `whatsapp-mcp serve`, the MCP server an MCP client talks to over stdio.
package serve

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/urfave/cli/v2"

	"github.com/swade1987/whatsapp-mcp/pkg/common"
	"github.com/swade1987/whatsapp-mcp/pkg/draft"
	"github.com/swade1987/whatsapp-mcp/pkg/store"
	"github.com/swade1987/whatsapp-mcp/pkg/transcribe"
)

// Run serves s on transport until the client disconnects or ctx ends. ctx ending is a clean stop,
// not an error: it is how Ctrl-C and SIGTERM (from an MCP client or launchd) shut serve down.
func Run(ctx context.Context, s *Server, transport mcp.Transport) error {
	srv := s.New()
	srv.AddReceivingMiddleware(cancelWith(ctx))
	err := srv.Run(ctx, transport)
	if ctx.Err() != nil && errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

// cancelWith cancels each request's context when stop ends. The SDK does not: when the server stops,
// it waits for requests in progress, so a long transcription would otherwise hold up Ctrl-C or SIGTERM
// until it finished.
func cancelWith(stop context.Context) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			ctx, cancel := context.WithCancel(ctx)
			defer cancel()
			defer context.AfterFunc(stop, cancel)()
			return next(ctx, method, req)
		}
	}
}

// Execute opens the real store, transcriber and drafter and serves over stdio.
// stdout carries the protocol; logs go to stderr. The first Ctrl-C or SIGTERM stops it cleanly; a
// second one ends it at once, in case stopping hangs.
func Execute(c *cli.Context) error {
	ctx, stop := common.SignalContextExitOnSecond(c.Context)
	defer stop()
	st, err := store.Open(c.String("container-dir"))
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	state := c.String("state-dir")
	tcfg := transcribe.DefaultConfig()
	tcfg.StateDir = state
	tcfg.Model = filepath.Join(state, "models", "ggml-large-v3-turbo.bin")
	tr, err := transcribe.New(tcfg)
	if err != nil {
		return fmt.Errorf("start transcriber: %w", err)
	}
	defer func() { _ = tr.Close() }()

	env := draft.DefaultEnv()
	env.LockPath = filepath.Join(state, "draft.lock")

	s := &Server{Store: st, Voice: tr, Drafter: draft.New(st, env)}
	return Run(ctx, s, &mcp.StdioTransport{})
}

func init() {
	common.RegisterCommand(&cli.Command{
		Name:        "serve",
		Usage:       "serve WhatsApp tools to an MCP client over stdio",
		Description: "Runs the MCP server. Your MCP client starts this command and talks to it over stdin and stdout.",
		Before:      common.Before,
		Flags: append(common.Flags(),
			&cli.StringFlag{Name: "container-dir", Usage: "WhatsApp's group container directory", Value: store.DefaultContainerDir()},
			&cli.StringFlag{Name: "state-dir", Usage: "where transcripts, models and the draft lock live",
				Value: transcribe.DefaultConfig().StateDir},
		),
		Action: Execute,
	})
}
