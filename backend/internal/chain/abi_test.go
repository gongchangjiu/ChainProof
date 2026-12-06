package chain

import (
	"math/big"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
)

const testABI = `[
  {
    "type": "function",
    "name": "getStats",
    "inputs": [],
    "outputs": [
      {"name": "assignments", "type": "uint256"},
      {"name": "submissions", "type": "uint256"},
      {"name": "batches", "type": "uint256"},
      {"name": "duplicates", "type": "uint256"}
    ],
    "stateMutability": "view"
  },
  {
    "type": "function",
    "name": "getFirstSubmissionByHash",
    "inputs": [{"name": "fileHash", "type": "bytes32"}],
    "outputs": [
      {
        "name": "",
        "type": "tuple",
        "components": [
          {"name": "id", "type": "uint256"},
          {"name": "assignmentId", "type": "uint256"},
          {"name": "submitter", "type": "address"},
          {"name": "fileHash", "type": "bytes32"},
          {"name": "fileName", "type": "string"},
          {"name": "uri", "type": "string"},
          {"name": "timestamp", "type": "uint64"},
          {"name": "late", "type": "bool"},
          {"name": "duplicate", "type": "bool"}
        ]
      }
    ],
    "stateMutability": "view"
  },
  {
    "type": "function",
    "name": "getAllSubmissions",
    "inputs": [],
    "outputs": [
      {
        "name": "",
        "type": "tuple[]",
        "components": [
          {"name": "id", "type": "uint256"},
          {"name": "assignmentId", "type": "uint256"},
          {"name": "submitter", "type": "address"},
          {"name": "fileHash", "type": "bytes32"},
          {"name": "fileName", "type": "string"},
          {"name": "uri", "type": "string"},
          {"name": "timestamp", "type": "uint64"},
          {"name": "late", "type": "bool"},
          {"name": "duplicate", "type": "bool"}
        ]
      }
    ],
    "stateMutability": "view"
  }
]`

func TestABIUnpackSubmissionTuple(t *testing.T) {
	contract, err := abi.JSON(strings.NewReader(testABI))
	if err != nil {
		t.Fatal(err)
	}

	method := contract.Methods["getAllSubmissions"]
	expected := submissionTuple{
		ID:           big.NewInt(7),
		AssignmentID: big.NewInt(3),
		Submitter:    common.HexToAddress("0x70997970C51812dc3A010C7d01b50e0d17dc79C8"),
		FileHash:     common.HexToHash("0x1234"),
		FileName:     "论文.txt",
		URI:          "https://example.com",
		Timestamp:    1700000000,
		Late:         true,
		Duplicate:    false,
	}

	encoded, err := method.Outputs.Pack([]submissionTuple{expected})
	if err != nil {
		t.Fatal(err)
	}

	var decoded []submissionTuple
	if err := contract.UnpackIntoInterface(&decoded, "getAllSubmissions", encoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded) != 1 {
		t.Fatalf("expected 1 tuple, got %d", len(decoded))
	}
	if decoded[0].ID.Cmp(expected.ID) != 0 || decoded[0].FileName != expected.FileName {
		t.Fatalf("unexpected decoded tuple: %+v", decoded[0])
	}
}

func TestABIUnpackSingleTuple(t *testing.T) {
	contract, err := abi.JSON(strings.NewReader(testABI))
	if err != nil {
		t.Fatal(err)
	}

	expected := submissionTuple{
		ID:           big.NewInt(7),
		AssignmentID: big.NewInt(3),
		Submitter:    common.HexToAddress("0x70997970C51812dc3A010C7d01b50e0d17dc79C8"),
		FileHash:     common.HexToHash("0x1234"),
		FileName:     "论文.txt",
		URI:          "https://example.com",
		Timestamp:    1700000000,
		Late:         true,
	}

	method := contract.Methods["getFirstSubmissionByHash"]
	encoded, err := method.Outputs.Pack(expected)
	if err != nil {
		t.Fatal(err)
	}

	var wrapper struct {
		Value submissionTuple
	}
	if err := contract.UnpackIntoInterface(&wrapper, "getFirstSubmissionByHash", encoded); err != nil {
		t.Fatalf("unpack single tuple: %v", err)
	}
	if wrapper.Value.ID.Cmp(expected.ID) != 0 || wrapper.Value.FileName != expected.FileName {
		t.Fatalf("unexpected tuple: %+v", wrapper.Value)
	}
}

func TestABIUnpackStats(t *testing.T) {
	contract, err := abi.JSON(strings.NewReader(testABI))
	if err != nil {
		t.Fatal(err)
	}

	method := contract.Methods["getStats"]
	encoded, err := method.Outputs.Pack(big.NewInt(1), big.NewInt(2), big.NewInt(3), big.NewInt(4))
	if err != nil {
		t.Fatal(err)
	}

	var output struct {
		Assignments *big.Int `abi:"assignments"`
		Submissions *big.Int `abi:"submissions"`
		Batches     *big.Int `abi:"batches"`
		Duplicates  *big.Int `abi:"duplicates"`
	}
	if err := contract.UnpackIntoInterface(&output, "getStats", encoded); err != nil {
		t.Fatal(err)
	}
	if output.Assignments.Int64() != 1 || output.Duplicates.Int64() != 4 {
		t.Fatalf("unexpected stats: %+v", output)
	}
}
