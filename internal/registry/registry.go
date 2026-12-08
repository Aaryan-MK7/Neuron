// Package registry defines deployment identities and copy-safe observations.
// It does not register endpoints, probe runtimes, or publish a live registry.
package registry

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

type ReplicaID string
type AliasID string
type ScopeID string
type Capability string

const TextGeneration Capability = "text-generation"

// ModelIdentity deliberately distinguishes exact revisions, templates and
// variants. A shared marketing name is insufficient for routing equivalence.
type ModelIdentity struct {
	Model         string
	Revision      string
	Tokenizer     string
	ChatTemplate  string
	Variant       string
	ContextWindow int
}

func (m ModelIdentity) Validate() error {
	for _, value := range []string{m.Model, m.Revision, m.Tokenizer, m.ChatTemplate, m.Variant} {
		if strings.TrimSpace(value) == "" {
			return errors.New("model identity fields must be explicit")
		}
	}
	if m.ContextWindow <= 0 {
		return errors.New("model context window must be positive")
	}
	return nil
}

// Replica is an observation, not proof that a runtime will accept new work.
// Outstanding is local reservation accounting supplied by the caller.
type Replica struct {
	ID               ReplicaID
	Alias            AliasID
	Scope            ScopeID
	Identity         ModelIdentity
	Enabled          bool
	Ready            bool
	Draining         bool
	ObservedAt       time.Time
	CircuitOpenUntil time.Time
	Capacity         int
	Outstanding      int
	Capabilities     []Capability
	Labels           map[string]string
}

func (r Replica) Validate() error {
	if strings.TrimSpace(string(r.ID)) == "" || strings.TrimSpace(string(r.Alias)) == "" || strings.TrimSpace(string(r.Scope)) == "" {
		return errors.New("replica ID, alias and authorization scope are required")
	}
	if err := r.Identity.Validate(); err != nil {
		return err
	}
	if r.Capacity <= 0 || r.Outstanding < 0 {
		return errors.New("replica capacity must be positive and outstanding count nonnegative")
	}
	return nil
}

func clone(r Replica) Replica {
	r.Capabilities = append([]Capability(nil), r.Capabilities...)
	if r.Labels != nil {
		labels := make(map[string]string, len(r.Labels))
		for key, value := range r.Labels {
			labels[key] = value
		}
		r.Labels = labels
	}
	return r
}

// Snapshot owns deep copies on ingress and egress. It is safe for concurrent
// readers; publication and reservation updates are future integration work.
type Snapshot struct {
	revision uint64
	replicas []Replica
}

func NewSnapshot(revision uint64, replicas []Replica) (Snapshot, error) {
	if revision == 0 {
		return Snapshot{}, errors.New("snapshot revision must be positive")
	}
	s := Snapshot{revision: revision, replicas: make([]Replica, len(replicas))}
	seen := make(map[ReplicaID]bool, len(replicas))
	for i, r := range replicas {
		if err := r.Validate(); err != nil {
			return Snapshot{}, fmt.Errorf("invalid replica at index %d: %w", i, err)
		}
		if seen[r.ID] {
			return Snapshot{}, errors.New("duplicate replica ID")
		}
		seen[r.ID] = true
		s.replicas[i] = clone(r)
	}
	return s, nil
}

func (s Snapshot) Revision() uint64 { return s.revision }

func (s Snapshot) Replicas() []Replica {
	result := make([]Replica, len(s.replicas))
	for i, r := range s.replicas {
		result[i] = clone(r)
	}
	return result
}
