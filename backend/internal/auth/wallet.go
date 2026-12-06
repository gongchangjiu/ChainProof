package auth

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/accounts"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// IsAddress 校验 0x 开头的 20 字节地址。
func IsAddress(value string) bool {
	return common.IsHexAddress(strings.TrimSpace(value))
}

func NormalizeAddress(value string) string {
	return common.HexToAddress(strings.TrimSpace(value)).Hex()
}

// RandomNonce 生成一次性登录随机数。
func RandomNonce() (string, error) {
	buffer := make([]byte, 16)
	if _, err := rand.Read(buffer); err != nil {
		return "", err
	}
	return hex.EncodeToString(buffer), nil
}

// LoginMessage 是钱包 personal_sign 的原文，包含用途、地址、nonce 和有效期。
func LoginMessage(address, nonce string, issuedAt, expiresAt time.Time) string {
	return fmt.Sprintf(
		"ChainProof 登录\n地址: %s\nNonce: %s\n签发时间: %s\n过期时间: %s",
		NormalizeAddress(address),
		nonce,
		issuedAt.Format(time.RFC3339),
		expiresAt.Format(time.RFC3339),
	)
}

// VerifyPersonalSignature 验证 MetaMask personal_sign 签名。
func VerifyPersonalSignature(address, message, signatureHex string) bool {
	signature, err := hex.DecodeString(strings.TrimPrefix(strings.TrimSpace(signatureHex), "0x"))
	if err != nil || len(signature) != 65 {
		return false
	}

	// MetaMask 返回 v=27/28，go-ethereum 的 SigToPub 使用 v=0/1。
	if signature[64] >= 27 {
		signature[64] -= 27
	}

	hash := accounts.TextHash([]byte(message))
	publicKey, err := crypto.SigToPub(hash, signature)
	if err != nil {
		return false
	}

	recovered := crypto.PubkeyToAddress(*publicKey)
	return strings.EqualFold(recovered.Hex(), NormalizeAddress(address))
}
