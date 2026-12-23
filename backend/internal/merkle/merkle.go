package merkle

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash"

	"github.com/ethereum/go-ethereum/common"
	"golang.org/x/crypto/sha3"
)

// Entry 必须与前端/合约文档中的叶子公式一致：
// keccak256(keccak256(abi.encode(submissionId, assignmentId, fileHash, submitter, timestamp)))
type Entry struct {
	SubmissionID uint64
	AssignmentID uint64
	FileHash     [32]byte
	Submitter    common.Address
	Timestamp    uint64
}

type keccakScratch struct {
	h       hash.Hash
	encoded [160]byte
	pair    [64]byte
	digest  [32]byte
}

func newKeccakScratch() *keccakScratch {
	return &keccakScratch{h: sha3.NewLegacyKeccak256()}
}

func (k *keccakScratch) leaf(entry Entry) common.Hash {
	clear(k.encoded[:])
	binary.BigEndian.PutUint64(k.encoded[24:32], entry.SubmissionID)
	binary.BigEndian.PutUint64(k.encoded[56:64], entry.AssignmentID)
	copy(k.encoded[64:96], entry.FileHash[:])
	copy(k.encoded[108:128], entry.Submitter[:])
	binary.BigEndian.PutUint64(k.encoded[152:160], entry.Timestamp)

	k.h.Reset()
	_, _ = k.h.Write(k.encoded[:])
	k.h.Sum(k.digest[:0])

	var out common.Hash
	k.h.Reset()
	_, _ = k.h.Write(k.digest[:])
	k.h.Sum(out[:0])
	return out
}

func (k *keccakScratch) hashPair(a, b common.Hash) common.Hash {
	if bytes.Compare(a[:], b[:]) <= 0 {
		copy(k.pair[:32], a[:])
		copy(k.pair[32:], b[:])
	} else {
		copy(k.pair[:32], b[:])
		copy(k.pair[32:], a[:])
	}
	var out common.Hash
	k.h.Reset()
	_, _ = k.h.Write(k.pair[:])
	k.h.Sum(out[:0])
	return out
}

func Leaf(entry Entry) common.Hash {
	return newKeccakScratch().leaf(entry)
}

// Build 构造 Merkle 树；奇数节点时复制最后一个节点。
func Build(entries []Entry) (common.Hash, [][]common.Hash, error) {
	if len(entries) == 0 {
		return common.Hash{}, nil, errors.New("empty merkle tree")
	}

	scratch := newKeccakScratch()
	leaves := make([]common.Hash, len(entries))
	for i, entry := range entries {
		leaves[i] = scratch.leaf(entry)
	}

	layers := [][]common.Hash{leaves}
	for len(layers[len(layers)-1]) > 1 {
		previous := layers[len(layers)-1]
		next := make([]common.Hash, 0, (len(previous)+1)/2)
		for i := 0; i < len(previous); i += 2 {
			right := previous[i]
			if i+1 < len(previous) {
				right = previous[i+1]
			}
			next = append(next, scratch.hashPair(previous[i], right))
		}
		layers = append(layers, next)
	}

	return layers[len(layers)-1][0], layers, nil
}

func Proof(layers [][]common.Hash, index int) []common.Hash {
	if len(layers) == 0 || index < 0 || index >= len(layers[0]) {
		return nil
	}

	proof := make([]common.Hash, 0, len(layers)-1)
	cursor := index
	for level := 0; level < len(layers)-1; level++ {
		layer := layers[level]
		sibling := cursor + 1
		if cursor%2 == 1 {
			sibling = cursor - 1
		}
		if sibling >= len(layer) {
			sibling = cursor
		}
		proof = append(proof, layer[sibling])
		cursor /= 2
	}
	return proof
}

func Verify(root, leaf common.Hash, proof []common.Hash) bool {
	return root == ProofRoot(leaf, proof)
}

// ProofRoot folds a proof using the same sorted-pair rule as Build.
func ProofRoot(leaf common.Hash, proof []common.Hash) common.Hash {
	if len(proof) == 0 {
		return leaf
	}
	scratch := newKeccakScratch()
	current := leaf
	for _, sibling := range proof {
		current = scratch.hashPair(current, sibling)
	}
	return current
}
