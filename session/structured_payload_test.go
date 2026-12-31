package session

import (
	"bytes"
	"errors"
	"testing"
)

func TestStructuredPayloadIndependentRounds(t *testing.T) {
	v, peer := payloadPair(t, 763)
	peer.success(763, peer.login(v.Conn, LoginRequest{ProtocolVersion: 763}))
	v.OnCustomPayload = func(channel string, data []byte) bool { return channel == "demo:structured" && len(data) > 0 }
	const channel = "demo:structured"
	requests := [][]byte{{1, 0x42, 0xac, 0x02, 3, 0xaa, 0xbb, 0xcc}, {1, 0x43, 0x07, 2, 0xca, 0xfe}}
	responses := [][]byte{{1, 0x52, 0xac, 0x02, 2, 0x10, 0x11}, {1, 0x53, 0x07, 0, 0}}
	for round := range requests {
		if err := v.SendCustomPayload(channel, requests[round]); err != nil {
			t.Fatal(err)
		}
		peer.expect(pluginFrame(0x0d, channel, requests[round]...))
		name, consumed, err := v.HandleFrame(pluginFrame(0x17, channel, responses[round]...))
		if err != nil || !consumed || name != "custom_payload" {
			t.Fatalf("round %d dispatch: %s %v", round, name, err)
		}
	}
	if _, consumed, err := v.HandleFrame(pluginFrame(0x17, "other:channel", 1, 2)); err != nil || consumed {
		t.Fatal("unknown channel was auto-consumed")
	}
	if err := v.SendCustomPayload(channel, requests[0]); err != nil {
		t.Fatal(err)
	}
	peer.expect(pluginFrame(0x0d, channel, requests[0]...))
	if _, _, err := v.HandleFrame([]byte{0x17, byte(len(channel)), channel[0]}); !errors.Is(err, ErrPayloadMalformed) {
		t.Fatalf("truncated payload returned %v", err)
	}
	if !bytes.Equal(requests[0], []byte{1, 0x42, 0xac, 0x02, 3, 0xaa, 0xbb, 0xcc}) {
		t.Fatal("reference request changed")
	}
}
