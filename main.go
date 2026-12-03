// Command fsb is a Telegram bot that turns files sent to it into HTTP stream links.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/r014nd-dot/fsb/internal/bot"
	"github.com/r014nd-dot/fsb/internal/config"
	"github.com/r014nd-dot/fsb/internal/stream"
)

var version = "dev"

const usage = `fsb - Telegram file stream bot

Usage:
  fsb run [--config fsb.env] [--port N]   start the bot and HTTP server
  fsb version                             print the version
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	switch os.Args[1] {
	case "run":
		if err := run(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "fsb:", err)
			os.Exit(1)
		}
	case "version", "--version", "-v":
		fmt.Println(version)
	case "help", "--help", "-h":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", os.Args[1], usage)
		os.Exit(2)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	configPath := fs.String("config", "fsb.env", "env file to load")
	port := fs.Int("port", 0, "HTTP port (overrides PORT)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := config.Load(*configPath)
	if err != nil {
		return err
	}
	if *port > 0 {
		cfg.Port = *port
	}

	level, tdLevel := slog.LevelInfo, slog.LevelWarn
	if cfg.Dev {
		level, tdLevel = slog.LevelDebug, slog.LevelInfo
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
	tdLogger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: tdLevel})).With("component", "telegram")

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	baseURL, err := resolveBaseURL(ctx, cfg)
	if err != nil {
		return err
	}
	logger.Info("starting fsb", "version", version, "port", cfg.Port, "host", baseURL)

	b := bot.New(cfg, baseURL, logger, tdLogger)
	srv := stream.NewServer(b, stream.Options{
		HashLength:  cfg.HashLength,
		Concurrency: cfg.StreamConcurrency,
		BufferCount: cfg.StreamBufferCount,
		Timeout:     cfg.StreamTimeout,
		MaxRetries:  cfg.StreamMaxRetries,
		Logger:      logger,
	})
	httpServer := &http.Server{
		Addr:              ":" + strconv.Itoa(cfg.Port),
		Handler:           srv,
		ReadHeaderTimeout: 10 * time.Second,
	}

	err = b.Run(ctx, func(ctx context.Context) error {
		go func() {
			<-ctx.Done()
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			httpServer.Shutdown(shutdownCtx)
		}()
		logger.Info("http server listening", "addr", httpServer.Addr)
		if err := httpServer.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return ctx.Err()
	})
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

func resolveBaseURL(ctx context.Context, cfg *config.Config) (string, error) {
	if cfg.Host != "" {
		return cfg.Host, nil
	}
	if !cfg.UsePublicIP {
		return "http://localhost:" + strconv.Itoa(cfg.Port), nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.ipify.org", nil)
	if err != nil {
		return "", err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("get public IP: %w", err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 64))
	ip := net.ParseIP(strings.TrimSpace(string(body)))
	if err != nil || res.StatusCode != http.StatusOK || ip == nil {
		return "", fmt.Errorf("get public IP: unexpected response %d %q", res.StatusCode, body)
	}
	return "http://" + net.JoinHostPort(ip.String(), strconv.Itoa(cfg.Port)), nil
}
