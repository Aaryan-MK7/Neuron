package router

import (
	"errors"
	"testing"
	"time"

	"github.com/Aaryan-MK7/Neuron/internal/registry"
)

var observed = time.Date(2026, time.December, 8, 0, 0, 0, 0, time.UTC)

func fixture() (registry.Replica, Request) {
	identity := registry.ModelIdentity{
		Model: "test-model", Revision: "r1", Tokenizer: "t1",
		ChatTemplate: "template1", Variant: "cpu-f32", ContextWindow: 4096,
	}
	r := registry.Replica{
		ID: "a", Alias: "chat", Scope: "team-a", Identity: identity,
		Enabled: true, Ready: true, ObservedAt: observed, Capacity: 4,
		Capabilities: []registry.Capability{registry.TextGeneration},
		Labels:       map[string]string{"hardware": "cpu"},
	}
	q := Request{
		Alias: r.Alias, Scope: r.Scope, Identity: identity,
		RequiredCapabilities: []registry.Capability{registry.TextGeneration},
		RequiredLabels:       map[string]string{"hardware": "cpu"}, RequiredContextTokens: 100,
	}
	return r, q
}

func snapshot(t *testing.T, replicas ...registry.Replica) registry.Snapshot {
	t.Helper()
	s, err := registry.NewSnapshot(7, replicas)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestEligibilityRejectsUnsafeCandidates(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*registry.Replica)
	}{
		{"unauthorized-scope", func(r *registry.Replica) { r.Scope = "team-b" }},
		{"unknown-alias", func(r *registry.Replica) { r.Alias = "other" }},
		{"model", func(r *registry.Replica) { r.Identity.Model = "other" }},
		{"revision", func(r *registry.Replica) { r.Identity.Revision = "r2" }},
		{"tokenizer", func(r *registry.Replica) { r.Identity.Tokenizer = "t2" }},
		{"template", func(r *registry.Replica) { r.Identity.ChatTemplate = "t2" }},
		{"variant", func(r *registry.Replica) { r.Identity.Variant = "gpu-q4" }},
		{"context-identity", func(r *registry.Replica) { r.Identity.ContextWindow = 8192 }},
		{"disabled", func(r *registry.Replica) { r.Enabled = false }},
		{"unready", func(r *registry.Replica) { r.Ready = false }},
		{"draining", func(r *registry.Replica) { r.Draining = true }},
		{"unknown-observation", func(r *registry.Replica) { r.ObservedAt = time.Time{} }},
		{"stale", func(r *registry.Replica) { r.ObservedAt = observed.Add(-time.Minute) }},
		{"future-observation", func(r *registry.Replica) { r.ObservedAt = observed.Add(time.Nanosecond) }},
		{"full", func(r *registry.Replica) { r.Outstanding = r.Capacity }},
		{"overcommitted", func(r *registry.Replica) { r.Outstanding = r.Capacity + 1 }},
		{"open-circuit", func(r *registry.Replica) { r.CircuitOpenUntil = observed.Add(time.Second) }},
		{"missing-capability", func(r *registry.Replica) { r.Capabilities = nil }},
		{"missing-label", func(r *registry.Replica) { r.Labels = nil }},
		{"wrong-label", func(r *registry.Replica) { r.Labels["hardware"] = "gpu" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, q := fixture()
			tt.mutate(&r)
			if _, err := Select(snapshot(t, r), q, observed, 10*time.Second, 0); !errors.Is(err, ErrNoEligible) {
				t.Fatalf("unsafe replica selected: %v", err)
			}
		})
	}
}

func TestLeastOutstandingAndStableRotatingTies(t *testing.T) {
	a, q := fixture()
	b, _ := fixture()
	b.ID = "b"
	c, _ := fixture()
	c.ID, c.Outstanding = "c", 2
	s := snapshot(t, c, b, a)
	for rotation, want := range []registry.ReplicaID{"a", "b", "a", "b"} {
		decision, err := Select(s, q, observed.Add(10*time.Second), 10*time.Second, uint64(rotation))
		if err != nil || decision.Replica.ID != want || decision.Policy != Policy || decision.SnapshotRevision != 7 {
			t.Fatalf("rotation %d: %+v, %v", rotation, decision, err)
		}
		decision.Replica.Labels["hardware"] = "mutated"
	}
	// Selection is pure: it did not increment or reserve any capacity.
	if s.Replicas()[1].Outstanding != 0 || s.Replicas()[1].Labels["hardware"] != "cpu" {
		t.Fatal("selection mutated snapshot")
	}
	a.Outstanding, b.Outstanding = 3, 1
	decision, err := Select(snapshot(t, a, b, c), q, observed, time.Second, 0)
	if err != nil || decision.Replica.ID != "b" {
		t.Fatalf("least outstanding: %+v, %v", decision, err)
	}
}

func TestUnknownAndInvalidRequests(t *testing.T) {
	r, q := fixture()
	if _, err := Select(snapshot(t), q, observed, time.Second, 0); !errors.Is(err, ErrNoEligible) {
		t.Fatal(err)
	}
	for _, mutate := range []func(*Request){
		func(q *Request) { q.Scope = "" },
		func(q *Request) { q.Alias = "" },
		func(q *Request) { q.Identity.Revision = "" },
		func(q *Request) { q.RequiredContextTokens = -1 },
		func(q *Request) { q.RequiredContextTokens = 4097 },
	} {
		_, q := fixture()
		mutate(&q)
		if _, err := Select(snapshot(t, r), q, observed, time.Second, 0); !errors.Is(err, ErrInvalidRequest) {
			t.Fatalf("invalid request accepted: %v", err)
		}
	}
	for _, freshness := range []time.Duration{0, -time.Second} {
		if _, err := Select(snapshot(t, r), q, observed, freshness, 0); !errors.Is(err, ErrInvalidRequest) {
			t.Fatal(err)
		}
	}
	if _, err := Select(snapshot(t, r), q, time.Time{}, time.Second, 0); !errors.Is(err, ErrInvalidRequest) {
		t.Fatal(err)
	}
}
