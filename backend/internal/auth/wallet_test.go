package auth

import (
	"encoding/hex"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/accounts"
	"github.com/ethereum/go-ethereum/crypto"
)

func TestVerifyPersonalSignature(t *testing.T) {
	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}

	address := crypto.PubkeyToAddress(key.PublicKey).Hex()
	now := time.Now()
	message := LoginMessage(address, "test-nonce", now, now.Add(5*time.Minute))

	signature, err := crypto.Sign(accounts.TextHash([]byte(message)), key)
	if err != nil {
		t.Fatal(err)
	}

	if !VerifyPersonalSignature(address, message, "0x"+hex.EncodeToString(signature)) {
		t.Fatal("expected signature to be valid")
	}
	if VerifyPersonalSignature(address, message+"x", "0x"+hex.EncodeToString(signature)) {
		t.Fatal("expected tampered message to be invalid")
	}

	otherKey, _ := crypto.GenerateKey()
	otherAddress := crypto.PubkeyToAddress(otherKey.PublicKey).Hex()
	if VerifyPersonalSignature(otherAddress, message, "0x"+hex.EncodeToString(signature)) {
		t.Fatal("expected wrong address to be invalid")
	}
}

func TestRandomNonce(t *testing.T) {
	first, err := RandomNonce()
	if err != nil {
		t.Fatal(err)
	}
	second, err := RandomNonce()
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 32 || first == second {
		t.Fatalf("unexpected nonces: %q %q", first, second)
	}
}
