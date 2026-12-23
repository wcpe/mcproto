package session

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/wcpe/mcproto/version"
)

func appendMetadataFloat(body []byte, key uint8, value float32) []byte {
	body = append(body, key, 3)
	var bits [4]byte
	binary.BigEndian.PutUint32(bits[:], math.Float32bits(value))
	return append(body, bits[:]...)
}

func TestDecodeEntityMetadataHealth(t *testing.T) {
	for _, protocol := range []int32{763, 768, 774} {
		reg, err := version.NewRegistry().Load(protocol)
		if err != nil {
			t.Fatalf("协议 %d 装载失败: %v", protocol, err)
		}
		body := []byte{42}
		body = append(body, 0, 0, 1) // key=0, type=byte, flags=1
		body = appendMetadataFloat(body, 9, 14.5)
		body = append(body, 255)

		conn := &VersionedConn{Reg: reg, Protocol: protocol}
		vals, ok, err := conn.DecodeClientbound("entity_metadata", body)
		if err != nil || !ok {
			t.Fatalf("协议 %d 解码失败: ok=%v err=%v", protocol, ok, err)
		}
		if vals["entityId"] != int32(42) {
			t.Errorf("协议 %d entityId=%#v", protocol, vals["entityId"])
		}
		entries, ok := vals["metadata"].([]any)
		if !ok || len(entries) != 2 {
			t.Fatalf("协议 %d metadata=%#v", protocol, vals["metadata"])
		}
		health := entries[1].(map[string]any)
		if health["key"] != uint8(9) || health["type"] != "float" || health["value"] != float32(14.5) {
			t.Errorf("协议 %d 生命值条目解析错误: %#v", protocol, health)
		}
	}
}
