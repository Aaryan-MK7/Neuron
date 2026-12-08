package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/Aaryan-MK7/Neuron/internal/config"
	"github.com/Aaryan-MK7/Neuron/internal/gateway"
	"github.com/Aaryan-MK7/Neuron/internal/telemetry"
)

const version = "0.2.0-dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.LookupEnv, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "neuron:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, lookup func(string) (string, bool), stdout, stderr io.Writer) error {
	if len(args) == 1 && args[0] == "version" {
		return json.NewEncoder(stdout).Encode(struct {
			Service string `json:"service"`
			Version string `json:"version"`
		}{gateway.Service, version})
	}
	check := len(args) == 2 && args[0] == "config" && args[1] == "check"
	if !check && !(len(args) == 0 || len(args) == 1 && args[0] == "serve") {
		return errors.New("usage: neuron [serve | version | config check]")
	}
	c, err := config.FromEnv(lookup)
	if err != nil {
		return fmt.Errorf("invalid configuration: %w", err)
	}
	if check {
		return json.NewEncoder(stdout).Encode(struct {
			Service string `json:"service"`
			Version string `json:"version"`
			Valid   bool   `json:"valid"`
			Listen  string `json:"listen"`
		}{gateway.Service, version, true, c.ListenAddress})
	}
	server, err := gateway.NewServer(c, version, telemetry.NewLogger(stderr))
	if err != nil {
		return err
	}
	return server.Run(ctx)
}
