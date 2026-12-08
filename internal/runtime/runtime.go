// Package runtime defines future adapter contracts. No adapter, network probe,
// inference engine, stream parser, or cancellation guarantee is implemented.
package runtime

import (
	"context"
	"errors"
	"time"

	"github.com/Aaryan-MK7/Neuron/internal/registry"
)

var ErrNotImplemented = errors.New("runtime adapter not implemented")

type Message struct {
	Role    string
	Content string
}

type Request struct {
	Identity        registry.ModelIdentity
	Messages        []Message
	MaxOutputTokens int
}

type Observation struct {
	Identity     registry.ModelIdentity
	Ready        bool
	ObservedAt   time.Time
	Capabilities []registry.Capability
}

type Event struct {
	Content string
	Final   bool
}

// Stream must return io.EOF only after the adapter has verified completion.
// Close must terminate local resources; upstream termination may remain unknown.
type Stream interface {
	Next(context.Context) (Event, error)
	Close() error
}

// Adapter implementations must honor cancellation and verify deployment identity.
// Replica endpoints/credentials will be resolved from operator-approved config,
// never from inference request fields. These are internal, provisional contracts.
type Adapter interface {
	Probe(context.Context, registry.ReplicaID) (Observation, error)
	Generate(context.Context, registry.ReplicaID, Request) (Stream, error)
}
