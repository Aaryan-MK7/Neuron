package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"testing"
)

func noEnv(string) (string, bool) { return "", false }

func TestVersionAndConfigCheck(t *testing.T) {
	for _, args := range [][]string{{"version"}, {"config", "check"}} {
		var stdout bytes.Buffer
		if err := run(context.Background(), args, noEnv, &stdout, io.Discard); err != nil {
			t.Fatal(err)
		}
		var result map[string]any
		if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if result["service"] != "neuron" || result["version"] != version {
			t.Fatal(result)
		}
	}
}

func TestInvalidCommandsAndConfig(t *testing.T) {
	for _, args := range [][]string{{"unknown"}, {"config"}, {"serve", "--host", "0.0.0.0"}, {"version", "extra"}} {
		if err := run(context.Background(), args, noEnv, io.Discard, io.Discard); err == nil {
			t.Fatalf("invalid command accepted: %v", args)
		}
	}
	if err := run(context.Background(), []string{"config", "check"}, func(key string) (string, bool) {
		return "0.0.0.0:8080", key == "NEURON_LISTEN"
	}, io.Discard, io.Discard); err == nil {
		t.Fatal("unsafe config accepted")
	}
}
