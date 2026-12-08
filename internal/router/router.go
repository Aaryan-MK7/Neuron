// Package router provides pure selection foundations, not an atomic reservation
// or runtime routing implementation. Callers must authenticate scopes and later
// reserve capacity atomically before any dispatch.
package router

import (
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/Aaryan-MK7/Neuron/internal/registry"
)

var (
	ErrNoEligible     = errors.New("no eligible replica")
	ErrInvalidRequest = errors.New("invalid selection request")
)

const Policy = "least-outstanding/v0"

// Request must contain an already-authorized scope and resolved identity.
// RequiredContextTokens is an optional verified count, not a text-length estimate.
type Request struct {
	Alias                 registry.AliasID
	Scope                 registry.ScopeID
	Identity              registry.ModelIdentity
	RequiredCapabilities  []registry.Capability
	RequiredLabels        map[string]string
	RequiredContextTokens int
}

type Decision struct {
	Replica          registry.Replica
	SnapshotRevision uint64
	Policy           string
}

// Select filters before ranking. rotation is a caller-owned deterministic
// tie-break cursor; Select itself has no mutable state and makes no reservation.
func Select(snapshot registry.Snapshot, request Request, now time.Time, freshness time.Duration, rotation uint64) (Decision, error) {
	if snapshot.Revision() == 0 || now.IsZero() || freshness <= 0 ||
		strings.TrimSpace(string(request.Scope)) == "" || strings.TrimSpace(string(request.Alias)) == "" ||
		request.Identity.Validate() != nil || request.RequiredContextTokens < 0 ||
		request.RequiredContextTokens > request.Identity.ContextWindow {
		return Decision{}, ErrInvalidRequest
	}
	var candidates []registry.Replica
	for _, r := range snapshot.Replicas() {
		if !eligible(r, request, now, freshness) {
			continue
		}
		if len(candidates) == 0 || r.Outstanding < candidates[0].Outstanding {
			candidates = []registry.Replica{r}
		} else if r.Outstanding == candidates[0].Outstanding {
			candidates = append(candidates, r)
		}
	}
	if len(candidates) == 0 {
		return Decision{}, ErrNoEligible
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].ID < candidates[j].ID })
	return Decision{
		Replica:          candidates[rotation%uint64(len(candidates))],
		SnapshotRevision: snapshot.Revision(),
		Policy:           Policy,
	}, nil
}

func eligible(r registry.Replica, request Request, now time.Time, freshness time.Duration) bool {
	if r.Validate() != nil || r.Alias != request.Alias || r.Scope != request.Scope || r.Identity != request.Identity ||
		!r.Enabled || !r.Ready || r.Draining || r.CircuitOpenUntil.After(now) ||
		r.ObservedAt.IsZero() || r.ObservedAt.After(now) || now.Sub(r.ObservedAt) > freshness ||
		r.Outstanding >= r.Capacity {
		return false
	}
	for _, required := range request.RequiredCapabilities {
		found := false
		for _, available := range r.Capabilities {
			if available == required {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	for key, value := range request.RequiredLabels {
		if actual, ok := r.Labels[key]; !ok || actual != value {
			return false
		}
	}
	return true
}
