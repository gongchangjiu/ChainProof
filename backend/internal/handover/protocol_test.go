package handover

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
)

func TestProtocolVectors(t *testing.T) {
	var vectors struct {
		Domain   Domain
		Root     common.Hash
		Versions []struct {
			PDF, Title, ChangeNote, MetadataBytes string
			Message                               Delivery
			DeliveryDigest, ReceiptDigest         common.Hash
			Commitment, Leaf                      common.Hash
			SenderSignature                       hexutil.Bytes
			ReceiverSignature                     *hexutil.Bytes
			Proof                                 []common.Hash
		}
	}
	data, err := os.ReadFile("../../../test/fixtures/handover-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &vectors); err != nil {
		t.Fatal(err)
	}
	for _, version := range vectors.Versions {
		t.Run(version.Message.VersionNo, func(t *testing.T) {
			if PDFHash([]byte(version.PDF)) != version.Message.PDFSHA256 {
				t.Fatal("PDF hash differs from fixture")
			}
			encoded, err := EncodeMetadata(version.Title, version.ChangeNote)
			if err != nil || hexutil.Encode(encoded) != version.MetadataBytes {
				t.Fatalf("metadata encoding differs from fixture: %v", err)
			}
			if hash, err := MetadataHash(version.Title, version.ChangeNote); err != nil || hash != version.Message.MetadataHash {
				t.Fatalf("metadata hash differs from fixture: %v", err)
			}
			var receipt []byte
			if version.ReceiverSignature != nil {
				receipt = *version.ReceiverSignature
			}
			result, err := VerifyVersion(vectors.Domain, version.Message, version.SenderSignature, receipt)
			if err != nil {
				t.Fatal(err)
			}
			if result.DeliveryDigest != version.DeliveryDigest || result.ReceiptDigest != version.ReceiptDigest || result.Commitment != version.Commitment || result.Leaf != version.Leaf {
				t.Fatalf("protocol values differ from fixture: %+v", result)
			}
			if ProofRoot(result.Leaf, version.Proof) != vectors.Root || ProofRoot(result.Leaf, nil) != result.Leaf || ProofRoot(result.Leaf, []common.Hash{result.Leaf}) == vectors.Root {
				t.Fatal("unexpected proof roots")
			}
		})
	}
	v2 := vectors.Versions[1]
	wrongDomain := vectors.Domain
	wrongDomain.ChainID = "31338"
	changed := v2.Message
	changed.PDFSHA256 = PDFHash([]byte(v2.PDF + "x"))
	if _, err := VerifyVersion(wrongDomain, v2.Message, v2.SenderSignature, *v2.ReceiverSignature); err == nil {
		t.Error("accepted signature on a different chain")
	}
	if _, err := VerifyVersion(vectors.Domain, changed, v2.SenderSignature, *v2.ReceiverSignature); err == nil {
		t.Error("accepted altered PDF hash")
	}
	if _, err := VerifyVersion(vectors.Domain, v2.Message, v2.SenderSignature, v2.SenderSignature); err == nil {
		t.Error("accepted sender signature as receipt")
	}
	invalidSignature := append([]byte(nil), v2.SenderSignature...)
	invalidSignature[64] = 0
	if _, err := VerifyVersion(vectors.Domain, v2.Message, invalidSignature, nil); err == nil {
		t.Error("accepted noncanonical signature")
	}
	if result, err := VerifyVersion(vectors.Domain, v2.Message, v2.SenderSignature, nil); err != nil || result.Commitment == v2.Commitment {
		t.Error("a missing receipt must change the commitment")
	}
	if _, err := VerifyVersion(vectors.Domain, v2.Message, v2.SenderSignature, []byte{}); err == nil {
		t.Error("accepted a malformed receipt as absent")
	}
	for _, invalid := range []string{"0", "01", "2\n", "+2", "", "1"} {
		changed := v2.Message
		changed.VersionNo = invalid
		if _, err := VerifyVersion(vectors.Domain, changed, v2.SenderSignature, nil); err == nil {
			t.Errorf("accepted invalid version %q", invalid)
		}
	}
}

func TestMetadataNormalization(t *testing.T) {
	title, note, err := NormalizeMetadata("ChainProof Cafe\u0301", "row 1\r\nrow 2\rrow 3")
	if err != nil || title != "ChainProof Café" || note != "row 1\nrow 2\nrow 3" {
		t.Fatalf("unexpected canonical metadata: %q %q %v", title, note, err)
	}
	if _, err := EncodeMetadata("Cafe\u0301", ""); err == nil {
		t.Error("accepted noncanonical metadata")
	}
	if _, _, err := NormalizeMetadata("\xff", ""); err == nil {
		t.Error("accepted invalid UTF-8")
	}
}
