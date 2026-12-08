package config

import (
	"strings"
	"testing"
	"time"
)

func TestDefaultsAndEnvironment(t *testing.T) {
	c, err := FromEnv(func(string) (string, bool) { return "", false })
	if err != nil || c.ListenAddress != "127.0.0.1:8080" {
		t.Fatalf("defaults: %+v, %v", c, err)
	}
	values := map[string]string{
		"NEURON_LISTEN": "[::1]:8081", "NEURON_WRITE_TIMEOUT": "2s",
	}
	c, err = FromEnv(func(key string) (string, bool) { v, ok := values[key]; return v, ok })
	if err != nil || c.ListenAddress != "[::1]:8081" || c.WriteTimeout != 2*time.Second {
		t.Fatalf("environment: %+v, %v", c, err)
	}
}

func TestLoopbackOnly(t *testing.T) {
	for _, address := range []string{"127.0.0.1:8080", "[::1]:8080", "127.1.2.3:9999"} {
		if err := ValidateLoopbackAddress(address); err != nil {
			t.Errorf("%s should be accepted: %v", address, err)
		}
	}
	for _, address := range []string{
		"", ":8080", "0.0.0.0:8080", "[::]:8080", "192.168.1.1:8080",
		"localhost:8080", "127.0.0.1", "127.0.0.1:0", "127.0.0.1:65536",
		"127.0.0.1:http", "[::1%lo0]:8080", "https://127.0.0.1:8080",
	} {
		t.Run(address, func(t *testing.T) {
			if err := ValidateLoopbackAddress(address); err == nil {
				t.Fatal("unsafe or invalid address was accepted")
			}
		})
	}
}

func TestRejectInvalidTimeoutsWithoutEchoingValues(t *testing.T) {
	for _, key := range []string{
		"NEURON_READ_HEADER_TIMEOUT", "NEURON_READ_TIMEOUT", "NEURON_WRITE_TIMEOUT",
		"NEURON_IDLE_TIMEOUT", "NEURON_SHUTDOWN_TIMEOUT",
	} {
		for _, value := range []string{"", "not-a-duration-sensitive", "0s", "-1s", "6m"} {
			t.Run(key+"/"+value, func(t *testing.T) {
				_, err := FromEnv(func(name string) (string, bool) { return value, name == key })
				if err == nil {
					t.Fatal("invalid timeout accepted")
				}
				if strings.Contains(err.Error(), "not-a-duration-sensitive") {
					t.Fatal("raw environment value leaked")
				}
			})
		}
	}
	c := Default()
	c.ReadHeaderTimeout = c.ReadTimeout + time.Second
	if c.Validate() == nil {
		t.Fatal("header deadline cannot exceed total read deadline")
	}
}
