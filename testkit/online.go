package testkit

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/x509"
	"encoding/binary"
	"math/big"
	"net"

	"github.com/wcpe/mcproto/profile"
)

// cfb8Ref 假服务器侧 AES/CFB8 参考实现（与客户端实现相互独立验证）。
type cfb8Ref struct {
	block   cipher.Block
	reg     [16]byte
	decrypt bool
}

func newCFB8Ref(block cipher.Block, iv []byte, decrypt bool) *cfb8Ref {
	s := &cfb8Ref{block: block, decrypt: decrypt}
	copy(s.reg[:], iv)
	return s
}

func (s *cfb8Ref) XORKeyStream(dst, src []byte) {
	var ks [16]byte
	for i := range src {
		s.block.Encrypt(ks[:], s.reg[:])
		in := src[i]
		out := in ^ ks[0]
		dst[i] = out
		feedback := in
		if !s.decrypt {
			feedback = out
		}
		copy(s.reg[:15], s.reg[1:])
		s.reg[15] = feedback
	}
}

// encryptedConn 把已完成密钥交换的 TCP 连接包装为密文流：
// 读解密、写加密，上层 readFrame/writeFrame 无需感知。
type encryptedConn struct {
	net.Conn
	enc *cfb8Ref
	dec *cfb8Ref
}

func (c *encryptedConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.dec.XORKeyStream(p[:n], p[:n])
	}
	return n, err
}

func (c *encryptedConn) Write(p []byte) (int, error) {
	out := make([]byte, len(p))
	c.enc.XORKeyStream(out, p)
	return c.Conn.Write(out)
}

// serverHashRef 原版 serverId 哈希（Java BigInteger 有符号十六进制）。
func serverHashRef(serverID string, secret, publicKey []byte) string {
	h := sha1.New()
	h.Write([]byte(serverID))
	h.Write(secret)
	h.Write(publicKey)
	sum := h.Sum(nil)
	v := new(big.Int).SetBytes(sum)
	if sum[0]&0x80 != 0 {
		v.Sub(v, new(big.Int).Lsh(big.NewInt(1), uint(len(sum))*8))
	}
	return v.Text(16)
}

// doEncryption 模拟正版验证登录：发送 RSA 加密请求、校验应答、
// 完成 session join 后把连接切换为 AES/CFB8 密文。
// 返回 nil 表示握手失败（连接应关闭）。
func (s *MockServer) doEncryption(c net.Conn, protocol int32) net.Conn {
	if profile.For(protocol).LoginOptions {
		s.encryptionFail.Add(1)
		return nil
	}
	appendLength := func(buf []byte, n int) []byte {
		if protocol <= 5 {
			return binary.BigEndian.AppendUint16(buf, uint16(n))
		}
		return appendVarint(buf, n)
	}
	length := func(buf []byte) (int, int) {
		if protocol <= 5 {
			if len(buf) < 2 {
				return 0, 0
			}
			return int(binary.BigEndian.Uint16(buf)), 2
		}
		return consumeVarint(buf)
	}
	key, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		return nil
	}
	publicKey, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return nil
	}
	token := make([]byte, 4)
	if _, err := rand.Read(token); err != nil {
		return nil
	}
	// login encryption request 0x01：serverId + 公钥 + verifyToken
	body := []byte{0x01}
	body = appendVarint(body, 0)
	body = appendLength(body, len(publicKey))
	body = append(body, publicKey...)
	body = appendLength(body, len(token))
	body = append(body, token...)
	if profile.AuthenticationFlag(protocol) {
		body = append(body, 1)
	}
	writeFrame(c, body)

	resp, err := readFrame(c)
	if err != nil || len(resp) == 0 || resp[0] != 0x01 {
		s.encryptionFail.Add(1)
		return nil
	}
	rest := resp[1:]
	secretLen, n := length(rest)
	if n <= 0 || len(rest) < n+secretLen {
		s.encryptionFail.Add(1)
		return nil
	}
	encSecret := rest[n : n+secretLen]
	rest = rest[n+secretLen:]
	if profile.For(protocol).LoginSignature {
		if len(rest) == 0 || rest[0] != 1 {
			s.encryptionFail.Add(1)
			return nil
		}
		rest = rest[1:]
	}
	tokenLen, n := length(rest)
	if n <= 0 || len(rest) != n+tokenLen {
		s.encryptionFail.Add(1)
		return nil
	}
	encToken := rest[n : n+tokenLen]
	secret, err := rsa.DecryptPKCS1v15(rand.Reader, key, encSecret)
	if err != nil || len(secret) != 16 {
		s.encryptionFail.Add(1)
		return nil
	}
	gotToken, err := rsa.DecryptPKCS1v15(rand.Reader, key, encToken)
	if err != nil || !bytes.Equal(gotToken, token) {
		s.encryptionFail.Add(1)
		return nil
	}
	hash := serverHashRef("", secret, publicKey)
	if s.OnSessionJoin != nil {
		s.OnSessionJoin(hash)
	}
	block, err := aes.NewCipher(secret)
	if err != nil {
		s.encryptionFail.Add(1)
		return nil
	}
	s.encryptionPass.Add(1)
	return &encryptedConn{
		Conn: c,
		enc:  newCFB8Ref(block, secret, false),
		dec:  newCFB8Ref(block, secret, true),
	}
}

// EncryptionStats 加密握手通过/失败计数。
func (s *MockServer) EncryptionStats() (pass, fail int64) {
	return s.encryptionPass.Load(), s.encryptionFail.Load()
}

// 编译期确认包装类型仍是 net.Conn。
var _ net.Conn = (*encryptedConn)(nil)
