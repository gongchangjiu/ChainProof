// Package handover encodes and verifies the version 1 handover proof primitives.
package handover

import (
	"crypto/sha256"
	"errors"
	"math/big"
	"strings"
	"unicode/utf8"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"golang.org/x/text/unicode/norm"

	"chainproof/backend/internal/merkle"
)

type Domain struct {
	Name              string         `json:"name"`
	Version           string         `json:"version"`
	ChainID           string         `json:"chainId"`
	VerifyingContract common.Address `json:"verifyingContract"`
}

type Delivery struct {
	WorkID           common.Hash    `json:"workId"`
	VersionNo        string         `json:"versionNo"`
	ParentCommitment common.Hash    `json:"parentCommitment"`
	PDFSHA256        common.Hash    `json:"pdfSha256"`
	MetadataHash     common.Hash    `json:"metadataHash"`
	Sender           common.Address `json:"sender"`
	Receiver         common.Address `json:"receiver"`
}

type VersionProof struct {
	DeliveryDigest, ReceiptDigest, Commitment, Leaf common.Hash
}

var (
	metadataABI   = arguments("string", "string")
	domainABI     = arguments("bytes32", "bytes32", "bytes32", "uint256", "address")
	deliveryABI   = arguments("bytes32", "bytes32", "uint256", "bytes32", "bytes32", "bytes32", "address", "address")
	receiptABI    = arguments("bytes32", "bytes32")
	commitmentABI = arguments("bytes32", "bytes32", "bool", "bytes32")
	domainType    = hashText("EIP712Domain(string name,string version,uint256 chainId,address verifyingContract)")
	deliveryType  = hashText("Delivery(bytes32 workId,uint256 versionNo,bytes32 parentCommitment,bytes32 pdfSha256,bytes32 metadataHash,address sender,address receiver)")
	receiptType   = hashText("Receipt(bytes32 deliveryDigest)")
	lineEndings   = strings.NewReplacer("\r\n", "\n", "\r", "\n")
)

func arguments(types ...string) abi.Arguments {
	args := make(abi.Arguments, len(types))
	for i, name := range types {
		typ, err := abi.NewType(name, "", nil)
		if err != nil {
			panic(err)
		}
		args[i].Type = typ
	}
	return args
}

func hashText(text string) common.Hash {
	return crypto.Keccak256Hash([]byte(text))
}

func hashFields(args abi.Arguments, fields ...any) common.Hash {
	encoded, err := args.Pack(fields...)
	if err != nil {
		// All call sites use statically matched Go and ABI types.
		panic(err)
	}
	return crypto.Keccak256Hash(encoded)
}

func PDFHash(content []byte) common.Hash {
	return sha256.Sum256(content)
}

func NormalizeMetadata(title, changeNote string) (string, string, error) {
	if !utf8.ValidString(title) || !utf8.ValidString(changeNote) {
		return "", "", errors.New("handover metadata must be valid UTF-8")
	}
	return norm.NFC.String(lineEndings.Replace(title)), norm.NFC.String(lineEndings.Replace(changeNote)), nil
}

func EncodeMetadata(title, changeNote string) ([]byte, error) {
	normalizedTitle, normalizedNote, err := NormalizeMetadata(title, changeNote)
	if err != nil {
		return nil, err
	}
	if normalizedTitle != title || normalizedNote != changeNote {
		return nil, errors.New("noncanonical handover metadata")
	}
	return metadataABI.Pack(title, changeNote)
}

func MetadataHash(title, changeNote string) (common.Hash, error) {
	encoded, err := EncodeMetadata(title, changeNote)
	if err != nil {
		return common.Hash{}, err
	}
	return crypto.Keccak256Hash(encoded), nil
}

func positiveUint256(value string) (*big.Int, bool) {
	if len(value) == 0 || len(value) > 78 || value[0] == '0' || strings.Trim(value, "0123456789") != "" {
		return nil, false
	}
	parsed, ok := new(big.Int).SetString(value, 10)
	return parsed, ok && parsed.BitLen() <= 256
}

func domainSeparator(domain Domain) (common.Hash, error) {
	chainID, ok := positiveUint256(domain.ChainID)
	if !ok || domain.Name != "ChainProof Handover" || domain.Version != "1" || domain.VerifyingContract == (common.Address{}) {
		return common.Hash{}, errors.New("invalid handover domain")
	}
	return hashFields(domainABI, domainType, hashText(domain.Name), hashText(domain.Version), chainID, domain.VerifyingContract), nil
}

func deliveryDigest(separator common.Hash, delivery Delivery) (common.Hash, error) {
	versionNo, ok := positiveUint256(delivery.VersionNo)
	if !ok || delivery.WorkID == (common.Hash{}) ||
		(delivery.ParentCommitment == (common.Hash{})) != (delivery.VersionNo == "1") ||
		delivery.Sender == (common.Address{}) || delivery.Receiver == (common.Address{}) || delivery.Sender == delivery.Receiver {
		return common.Hash{}, errors.New("invalid delivery fields")
	}
	structHash := hashFields(deliveryABI, deliveryType, delivery.WorkID, versionNo, delivery.ParentCommitment,
		delivery.PDFSHA256, delivery.MetadataHash, delivery.Sender, delivery.Receiver)
	return crypto.Keccak256Hash([]byte{0x19, 0x01}, separator[:], structHash[:]), nil
}

func DeliveryDigest(domain Domain, delivery Delivery) (common.Hash, error) {
	separator, err := domainSeparator(domain)
	if err != nil {
		return common.Hash{}, err
	}
	return deliveryDigest(separator, delivery)
}

func ReceiptDigest(domain Domain, digest common.Hash) (common.Hash, error) {
	separator, err := domainSeparator(domain)
	if err != nil {
		return common.Hash{}, err
	}
	structHash := hashFields(receiptABI, receiptType, digest)
	return crypto.Keccak256Hash([]byte{0x19, 0x01}, separator[:], structHash[:]), nil
}

func verifiedSignatureHash(digest common.Hash, signature []byte, signer common.Address) (common.Hash, error) {
	if len(signature) != crypto.SignatureLength || (signature[64] != 27 && signature[64] != 28) {
		return common.Hash{}, errors.New("noncanonical ECDSA signature")
	}
	recoveryID := signature[64] - 27
	r := new(big.Int).SetBytes(signature[:32])
	s := new(big.Int).SetBytes(signature[32:64])
	if !crypto.ValidateSignatureValues(recoveryID, r, s, true) {
		return common.Hash{}, errors.New("noncanonical ECDSA signature values")
	}
	compact := [crypto.SignatureLength]byte{}
	copy(compact[:], signature)
	compact[64] = recoveryID
	key, err := crypto.SigToPub(digest[:], compact[:])
	if err != nil || crypto.PubkeyToAddress(*key) != signer {
		return common.Hash{}, errors.New("handover signature does not match the expected signer")
	}
	return crypto.Keccak256Hash(signature), nil
}

// VerifyVersion checks signature integrity. The caller supplies the trusted
// deployment and checks institution authorization, parent proofs and anchoring.
func VerifyVersion(domain Domain, delivery Delivery, senderSignature, receiverSignature []byte) (VersionProof, error) {
	separator, err := domainSeparator(domain)
	if err != nil {
		return VersionProof{}, err
	}
	digest, err := deliveryDigest(separator, delivery)
	if err != nil {
		return VersionProof{}, err
	}
	senderHash, err := verifiedSignatureHash(digest, senderSignature, delivery.Sender)
	if err != nil {
		return VersionProof{}, err
	}
	receipt := hashFields(receiptABI, receiptType, digest)
	receiptDigest := crypto.Keccak256Hash([]byte{0x19, 0x01}, separator[:], receipt[:])
	hasReceipt := receiverSignature != nil
	var receiverHash common.Hash
	if hasReceipt {
		receiverHash, err = verifiedSignatureHash(receiptDigest, receiverSignature, delivery.Receiver)
		if err != nil {
			return VersionProof{}, err
		}
	}
	commitment := hashFields(commitmentABI, digest, senderHash, hasReceipt, receiverHash)
	return VersionProof{digest, receiptDigest, commitment, crypto.Keccak256Hash(commitment[:])}, nil
}

func ProofRoot(leaf common.Hash, proof []common.Hash) common.Hash {
	return merkle.ProofRoot(leaf, proof)
}
