package registry

import (
	"sync"
	"testing"
)

func validReplica() Replica {
	return Replica{
		ID: "replica-a", Alias: "chat", Scope: "team-a", Capacity: 2,
		Identity:     ModelIdentity{Model: "test-model", Revision: "r1", Tokenizer: "t1", ChatTemplate: "c1", Variant: "cpu", ContextWindow: 4096},
		Capabilities: []Capability{TextGeneration}, Labels: map[string]string{"hardware": "cpu"},
	}
}

func TestSnapshotCopyIsolation(t *testing.T) {
	input := []Replica{validReplica()}
	snapshot, err := NewSnapshot(1, input)
	if err != nil {
		t.Fatal(err)
	}
	input[0].ID = "changed"
	input[0].Labels["hardware"] = "changed"
	input[0].Capabilities[0] = "changed"
	output := snapshot.Replicas()
	if output[0].ID != "replica-a" || output[0].Labels["hardware"] != "cpu" || output[0].Capabilities[0] != TextGeneration {
		t.Fatal("snapshot aliases input memory")
	}
	output[0].Labels["hardware"] = "changed-again"
	output[0].Capabilities[0] = "changed-again"
	if next := snapshot.Replicas()[0]; next.Labels["hardware"] != "cpu" || next.Capabilities[0] != TextGeneration {
		t.Fatal("snapshot aliases output memory")
	}
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 100 {
				copy := snapshot.Replicas()
				copy[0].Labels["hardware"] = "private"
			}
		}()
	}
	wg.Wait()
}

func TestSnapshotValidation(t *testing.T) {
	if _, err := NewSnapshot(0, nil); err == nil {
		t.Fatal("zero revision accepted")
	}
	if _, err := NewSnapshot(1, []Replica{validReplica(), validReplica()}); err == nil {
		t.Fatal("duplicate identity accepted")
	}
	for _, mutate := range []func(*Replica){
		func(r *Replica) { r.ID = "" },
		func(r *Replica) { r.Scope = "" },
		func(r *Replica) { r.Alias = "" },
		func(r *Replica) { r.Identity.Revision = "" },
		func(r *Replica) { r.Identity.ContextWindow = 0 },
		func(r *Replica) { r.Capacity = 0 },
		func(r *Replica) { r.Outstanding = -1 },
	} {
		replica := validReplica()
		mutate(&replica)
		if _, err := NewSnapshot(1, []Replica{replica}); err == nil {
			t.Fatal("invalid replica accepted")
		}
	}
}
