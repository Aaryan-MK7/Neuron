// Package store defines a future durable configuration boundary. There is no
// database, migration runner, or in-memory adapter pretending to be durable.
package store

import (
	"context"
	"errors"

	"github.com/Aaryan-MK7/Neuron/internal/registry"
)

var (
	ErrNotImplemented = errors.New("durable store not implemented")
	ErrConflict       = errors.New("configuration revision conflict")
)

// ReplicaRecord excludes ephemeral health and local reservation observations.
type ReplicaRecord struct {
	ID            registry.ReplicaID
	Alias         registry.AliasID
	Scope         registry.ScopeID
	Identity      registry.ModelIdentity
	Endpoint      string
	Adapter       string
	CredentialRef string
	Capacity      int
	Enabled       bool
	Draining      bool
	Capabilities  []registry.Capability
	Labels        map[string]string
}

type Configuration struct {
	Revision uint64
	Replicas []ReplicaRecord
}

// Repository writes must validate endpoints and atomically commit the expected
// revision before publishing a new registry snapshot. Returned data must be owned
// by the caller. A nil error may only acknowledge durable storage.
type Repository interface {
	Load(context.Context) (Configuration, error)
	Save(ctx context.Context, expectedRevision uint64, next Configuration) error
	Close() error
}
