package session

import (
	"bytes"
	"crypto/aes"
	"encoding/hex"
	"testing"
)

// TestCFB8KnownAnswer 用 OpenSSL（Node aes-128-cfb8）独立实现生成的
// 向量钉死段长语义：Go 标准库只有 CFB128，若误用密文完全不同。
func TestCFB8KnownAnswer(t *testing.T) {
	key := mustHex(t, "000102030405060708090a0b0c0d0e0f")
	iv := mustHex(t, "0f0e0d0c0b0a09080706050403020100")
	plain := mustHex(t, "6bc1bee22e409f96e93d7e117393172aae2d8a571e03ac9c9eb76fac45af8e51")
	want := mustHex(t, "4be45316a070d36b92605fe816693b1eeb2aa5ba011c307f726d2b66292cc967")

	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	got := make([]byte, len(plain))
	newCFB8(block, iv, false).XORKeyStream(got, plain)
	if !bytes.Equal(got, want) {
		t.Fatalf("CFB8 加密不符:\n got %x\nwant %x", got, want)
	}
	back := make([]byte, len(want))
	newCFB8(block, iv, true).XORKeyStream(back, want)
	if !bytes.Equal(back, plain) {
		t.Fatalf("CFB8 解密不符: got %x", back)
	}
}

// TestCFB8ChunkedEquivalence 分片喂入等价整段（TCP 任意切分）。
func TestCFB8ChunkedEquivalence(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 16)
	iv := bytes.Repeat([]byte{9}, 16)
	data := []byte("the quick brown fox jumps over the lazy dog")
	block, _ := aes.NewCipher(key)
	whole := make([]byte, len(data))
	newCFB8(block, iv, false).XORKeyStream(whole, data)

	chunked := make([]byte, len(data))
	stream := newCFB8(block, iv, false)
	for off, step := 0, 1; off < len(data); step = step%7 + 1 {
		end := min(off+step, len(data))
		stream.XORKeyStream(chunked[off:end], data[off:end])
		off = end
	}
	if !bytes.Equal(chunked, whole) {
		t.Fatalf("分片加密 != 整段:\n %x\n %x", chunked, whole)
	}
}

// TestMinecraftServerHash 向量由 Java BigInteger 语义的独立实现生成
// （Node BigInt 模拟有符号补码），覆盖普通、前导零与负数三种形态。
func TestMinecraftServerHash(t *testing.T) {
	publicKey := mustHex(t, "30819f300d06092a864886f70d010101050003818d0030818902818100")
	secret := mustHex(t, "000102030405060708090a0b0c0d0e0f")
	if got, want := minecraftServerHash("", secret, publicKey), "5b6c0a6b257b1d808fcf42de344cc9816af027f1"; got != want {
		t.Errorf("普通向量: got %s want %s", got, want)
	}

	// 摘要首字节为 0：Java 不补前导零，长度 39。
	zeroPrefix := make([]byte, 16)
	zeroPrefix[12], zeroPrefix[13], zeroPrefix[14], zeroPrefix[15] = 0, 0, 1, 131 // 387
	if got, want := minecraftServerHash("", zeroPrefix, publicKey), "75e64b05fa54034aa8b6834cbd90fed2b3a06"; got != want {
		t.Errorf("前导零向量: got %s want %s", got, want)
	}

	// 最高位为 1：按有符号补码带负号。
	negative := make([]byte, 16)
	if got, want := minecraftServerHash("", negative, publicKey), "-213db0bedafbc5965fee5330194f446d721c7c30"; got != want {
		t.Errorf("负数向量: got %s want %s", got, want)
	}
}

func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	out, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return out
}
