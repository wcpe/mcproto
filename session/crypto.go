package session

import (
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/x509"
	"fmt"
	"math/big"
)

// AES/CFB8 流：Minecraft 加密段长固定 8 位，Go 标准库只提供
// CFB128（cipher.NewCFBEncrypter），段长不同密文就不同，因此自实现。
// CFB8 每字节都要重算一次分组加密（寄存器每字节移位一次），
// 与原版 JCE "AES/CFB8/NoPadding" 同复杂度。
type cfb8 struct {
	block   cipher.Block
	reg     [16]byte
	decrypt bool
}

func newCFB8(block cipher.Block, iv []byte, decrypt bool) *cfb8 {
	s := &cfb8{block: block, decrypt: decrypt}
	copy(s.reg[:], iv)
	return s
}

// XORKeyStream 原地/异地流变换（decrypt=false 加密，true 解密）。
func (s *cfb8) XORKeyStream(dst, src []byte) {
	var keystream [16]byte
	for i := range src {
		s.block.Encrypt(keystream[:], s.reg[:])
		in := src[i]
		out := in ^ keystream[0]
		dst[i] = out
		// 反馈字节是密文：加密时为输出，解密时为输入。
		feedback := in
		if !s.decrypt {
			feedback = out
		}
		copy(s.reg[:15], s.reg[1:])
		s.reg[15] = feedback
	}
}

// generateSharedSecret 生成 16 字节 AES 共享密钥（原版同长）。
func generateSharedSecret() ([]byte, error) {
	secret := make([]byte, 16)
	if _, err := rand.Read(secret); err != nil {
		return nil, fmt.Errorf("生成共享密钥失败: %w", err)
	}
	return secret, nil
}

// parseLoginPublicKey 解析登录加密请求里的 X.509 DER 公钥。
func parseLoginPublicKey(der []byte) (*rsa.PublicKey, error) {
	parsed, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return nil, fmt.Errorf("解析服务器公钥失败: %w", err)
	}
	pub, ok := parsed.(*rsa.PublicKey)
	if !ok {
		return nil, fmt.Errorf("服务器公钥类型 %T 不是 RSA", parsed)
	}
	return pub, nil
}

// rsaEncryptPKCS1v15 与原版 Crypt.encryptUsingKey 同构（PKCS#1 v1.5）。
func rsaEncryptPKCS1v15(pub *rsa.PublicKey, data []byte) ([]byte, error) {
	out, err := rsa.EncryptPKCS1v15(rand.Reader, pub, data)
	if err != nil {
		return nil, fmt.Errorf("RSA 加密失败: %w", err)
	}
	return out, nil
}

// minecraftServerHash 原版 serverId 哈希：SHA-1(serverId ‖ secret ‖ 公钥 DER)
// 按 Java BigInteger(byte[]) 的有符号补码解释后转十六进制。
// 首位字节最高位为 1 时结果带负号，且不补前导零——与 vanilla 完全一致。
func minecraftServerHash(serverID string, secret, publicKey []byte) string {
	digest := sha1.New()
	digest.Write([]byte(serverID))
	digest.Write(secret)
	digest.Write(publicKey)
	sum := digest.Sum(nil)
	value := new(big.Int).SetBytes(sum)
	if sum[0]&0x80 != 0 {
		value.Sub(value, new(big.Int).Lsh(big.NewInt(1), uint(len(sum))*8))
	}
	return value.Text(16)
}
