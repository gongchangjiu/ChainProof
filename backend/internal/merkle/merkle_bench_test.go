package merkle

import (
	"fmt"
	"testing"

	"github.com/ethereum/go-ethereum/common"
)

func BenchmarkBuild1000Leaves(b *testing.B) {
	entries := make([]Entry, 1000)
	for i := range entries {
		entries[i] = Entry{
			SubmissionID: uint64(i + 1),
			AssignmentID: uint64(i%10 + 1),
			FileHash:     common.HexToHash(fmt.Sprintf("0x%064x", i+1)),
			Submitter:    common.HexToAddress("0x70997970C51812dc3A010C7d01b50e0d17dc79C8"),
			Timestamp:    1700000000 + uint64(i),
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		root, _, err := Build(entries)
		if err != nil || root == (common.Hash{}) {
			b.Fatalf("build failed: %v", err)
		}
	}
}
