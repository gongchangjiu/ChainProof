package merkle

import (
	"testing"

	"github.com/ethereum/go-ethereum/common"
)

func entry(id uint64) Entry {
	return Entry{
		SubmissionID: id,
		AssignmentID: 1,
		FileHash:     common.HexToHash("0x" + "11"),
		Submitter:    common.HexToAddress("0x70997970C51812dc3A010C7d01b50e0d17dc79C8"),
		Timestamp:    1700000000 + id,
	}
}

func TestBuildAndVerifyProof(t *testing.T) {
	for _, size := range []int{1, 2, 3, 4, 5, 8} {
		entries := make([]Entry, size)
		for i := range entries {
			entries[i] = entry(uint64(i + 1))
		}

		root, layers, err := Build(entries)
		if err != nil {
			t.Fatalf("size %d: %v", size, err)
		}

		for i := range entries {
			proof := Proof(layers, i)
			if !Verify(root, Leaf(entries[i]), proof) {
				t.Fatalf("size %d index %d: proof should verify", size, i)
			}
		}
	}
}

func TestTamperedProofFails(t *testing.T) {
	entries := []Entry{entry(1), entry(2), entry(3), entry(4)}
	root, layers, err := Build(entries)
	if err != nil {
		t.Fatal(err)
	}

	proof := Proof(layers, 1)
	tampered := append([]common.Hash{}, proof...)
	tampered[0] = common.HexToHash("0xdeadbeef")
	if Verify(root, Leaf(entries[1]), tampered) {
		t.Fatal("tampered proof should not verify")
	}

	if Verify(root, Leaf(entry(99)), proof) {
		t.Fatal("wrong leaf should not verify")
	}
}

func TestBuildRejectsEmpty(t *testing.T) {
	if _, _, err := Build(nil); err == nil {
		t.Fatal("expected error for empty entries")
	}
}
