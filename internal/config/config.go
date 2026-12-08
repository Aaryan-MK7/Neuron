// Package config validates the development service's finite resource limits.
package config

import (
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

// Config contains only non-secret development listener settings.
type Config struct {
	ListenAddress     string
	ReadHeaderTimeout time.Duration
	ReadTimeout       time.Duration
	WriteTimeout      time.Duration
	IdleTimeout       time.Duration
	ShutdownTimeout   time.Duration
}

func Default() Config {
	return Config{
		ListenAddress:     "127.0.0.1:8080",
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       30 * time.Second,
		ShutdownTimeout:   5 * time.Second,
	}
}

// FromEnv reads only documented NEURON_ variables. Errors never include values.
func FromEnv(lookup func(string) (string, bool)) (Config, error) {
	c := Default()
	if value, ok := lookup("NEURON_LISTEN"); ok {
		c.ListenAddress = value
	}
	durations := []struct {
		name string
		dst  *time.Duration
	}{
		{"NEURON_READ_HEADER_TIMEOUT", &c.ReadHeaderTimeout},
		{"NEURON_READ_TIMEOUT", &c.ReadTimeout},
		{"NEURON_WRITE_TIMEOUT", &c.WriteTimeout},
		{"NEURON_IDLE_TIMEOUT", &c.IdleTimeout},
		{"NEURON_SHUTDOWN_TIMEOUT", &c.ShutdownTimeout},
	}
	for _, field := range durations {
		if value, ok := lookup(field.name); ok {
			d, err := time.ParseDuration(value)
			if err != nil {
				return Config{}, fmt.Errorf("%s must be a duration", field.name)
			}
			*field.dst = d
		}
	}
	if err := c.Validate(); err != nil {
		return Config{}, err
	}
	return c, nil
}

// ValidateLoopbackAddress requires a literal loopback IP and an explicit port.
// Hostnames are intentionally rejected to avoid DNS/rebinding ambiguity.
func ValidateLoopbackAddress(address string) error {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("listen address must be a loopback IP and port")
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() || strings.Contains(host, "%") {
		return fmt.Errorf("listen address must use a literal loopback IP; transport authentication is not implemented")
	}
	number, err := strconv.Atoi(port)
	if err != nil || number < 1 || number > 65535 {
		return fmt.Errorf("listen port must be between 1 and 65535")
	}
	return nil
}

func (c Config) Validate() error {
	if err := ValidateLoopbackAddress(c.ListenAddress); err != nil {
		return err
	}
	for _, field := range []struct {
		name  string
		value time.Duration
	}{
		{"read header timeout", c.ReadHeaderTimeout},
		{"read timeout", c.ReadTimeout},
		{"write timeout", c.WriteTimeout},
		{"idle timeout", c.IdleTimeout},
		{"shutdown timeout", c.ShutdownTimeout},
	} {
		if field.value <= 0 || field.value > 5*time.Minute {
			return fmt.Errorf("%s must be positive and at most 5m", field.name)
		}
	}
	if c.ReadHeaderTimeout > c.ReadTimeout {
		return fmt.Errorf("read header timeout must not exceed read timeout")
	}
	return nil
}
