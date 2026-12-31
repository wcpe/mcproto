package modproto

import "testing"

func TestHandshakeObservationDoesNotConfuseBrandWithModHandshake(t *testing.T) {
	fabric := NewFabricNegotiation(SimProfile{Loader: LoaderFabric, Channels: []string{"demo:sync"}})
	if got := fabric.Observation(); got.Status != HandshakeSkipped || got.Loader != LoaderFabric {
		t.Fatalf("Fabric observation = %+v", got)
	}
	forge := NewForgeHandshake(SimProfile{Loader: LoaderForge})
	if got := forge.Observation(); got.Status != HandshakeNotAttempted {
		t.Fatalf("Forge before request = %+v", got)
	}
	forge.HandleLoginWrapper(ForgeWrapper{Channel: ForgeHandshakeChannel, Body: []byte{1}})
	if got := forge.Observation(); got.Status != HandshakeInProgress {
		t.Fatalf("Forge after request = %+v", got)
	}
	forge.MarkCompleted()
	if got := forge.Observation(); got.Status != HandshakeCompleted {
		t.Fatalf("Forge completed = %+v", got)
	}
}

func TestNeoForgeObservationRequiresNegotiationSignal(t *testing.T) {
	state := NewNeoForgeNegotiation(SimProfile{Loader: LoaderNeoForge})
	if got := state.Observation(); got.Status != HandshakeNotAttempted {
		t.Fatalf("initial = %+v", got)
	}
	state.HandleConfigPayloads("minecraft:register", []byte("demo:sync\x00"))
	if got := state.Observation(); got.Status != HandshakeInProgress {
		t.Fatalf("register = %+v", got)
	}
	state.HandleConfigPayloads(NeoForgeNetwork, nil)
	if got := state.Observation(); got.Status != HandshakeCompleted {
		t.Fatalf("network = %+v", got)
	}
}
