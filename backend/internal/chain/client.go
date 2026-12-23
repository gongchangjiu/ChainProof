package chain

import (
	"bytes"
	"context"
	"fmt"
	"math/big"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
)

type Reader interface {
	Stats(context.Context) (Stats, error)
	AllSubmissions(context.Context) ([]Submission, error)
	Assignments(context.Context) ([]Assignment, error)
	Batches(context.Context) ([]Batch, error)
	FirstSubmissionByHash(context.Context, string) (*Submission, error)
	SubmissionByID(context.Context, uint64) (*Submission, error)
	VerifyTxSubmitted(context.Context, string, string, string) (*Submission, error)
	VerifyTxBatch(context.Context, string, string) (*Batch, error)
	VerifyBatchProof(context.Context, uint64, string, []string) (bool, error)
	HasRole(context.Context, string, string) (bool, error)
	LatestBlock(context.Context) (uint64, error)
	BlockTime(context.Context, uint64) (time.Time, error)
	BlockHash(context.Context, uint64) (string, error)
	SubmittedEvents(context.Context, uint64, uint64) ([]SubmittedEvent, error)
	AssignmentEvents(context.Context, uint64, uint64) ([]Assignment, error)
	AssignmentStatusEvents(context.Context, uint64, uint64) ([]AssignmentStatusChange, error)
	StudentAuthorizedEvents(context.Context, uint64, uint64) ([]StudentAuthorization, error)
	BatchEvents(context.Context, uint64, uint64) ([]BatchEvent, error)
}

// AssignmentByIDReader 为可选单条查询接口，用于 O(1) 验证单个链上任务是否存在。
type AssignmentByIDReader interface {
	AssignmentByID(context.Context, uint64) (*Assignment, error)
}

// ChainIDReader 为可选链 ID 查询接口，用于校验部署清单与目标链身份一致。
type ChainIDReader interface {
	ChainID(context.Context) (*big.Int, error)
}

// IndexedEventKind 标识合并拉取后的链上事件类型。
type IndexedEventKind uint8

const (
	EventAssignmentCreated IndexedEventKind = iota + 1
	EventAssignmentStatusChanged
	EventStudentAuthorized
	EventSubmitted
	EventBatchAnchored
)

// IndexedEvent 表示按 (BlockNumber, LogIndex) 排序后的单条链上事件。
type IndexedEvent struct {
	Kind        IndexedEventKind
	BlockNumber uint64
	LogIndex    uint

	Assignment   Assignment
	StatusChange AssignmentStatusChange
	StudentAuth  StudentAuthorization
	Submitted    SubmittedEvent
	Batch        BatchEvent
}

// BatchEventReader 为可选高效事件读取接口：单次多 topic eth_getLogs + 单次 LatestHeader。
type BatchEventReader interface {
	LatestHeader(context.Context) (uint64, string, error)
	FetchEvents(context.Context, uint64, uint64) ([]IndexedEvent, error)
}

type Client struct {
	eth      *ethclient.Client
	contract abi.ABI
	address  common.Address
}

func NewClient(rpcURL, contractAddress string, abiJSON []byte) (*Client, error) {
	if !common.IsHexAddress(contractAddress) {
		return nil, fmt.Errorf("invalid contract address: %s", contractAddress)
	}

	contractABI, err := abi.JSON(bytes.NewReader(abiJSON))
	if err != nil {
		return nil, fmt.Errorf("parse contract abi: %w", err)
	}

	eth, err := ethclient.Dial(rpcURL)
	if err != nil {
		return nil, fmt.Errorf("dial chain rpc: %w", err)
	}

	return &Client{
		eth:      eth,
		contract: contractABI,
		address:  common.HexToAddress(contractAddress),
	}, nil
}

func (c *Client) ChainID(ctx context.Context) (*big.Int, error) {
	return c.eth.ChainID(ctx)
}

func (c *Client) Close() {
	if c != nil && c.eth != nil {
		c.eth.Close()
	}
}

func (c *Client) method(name string) (abi.Method, error) {
	method, ok := c.contract.Methods[name]
	if !ok {
		return abi.Method{}, fmt.Errorf("contract method not found: %s", name)
	}
	return method, nil
}

func (c *Client) call(ctx context.Context, name string, args ...interface{}) ([]byte, error) {
	method, err := c.method(name)
	if err != nil {
		return nil, err
	}

	data, err := method.Inputs.Pack(args...)
	if err != nil {
		return nil, fmt.Errorf("pack %s: %w", name, err)
	}

	callData := make([]byte, 0, len(method.ID)+len(data))
	callData = append(callData, method.ID...)
	callData = append(callData, data...)

	message := ethereum.CallMsg{
		To:   &c.address,
		Data: callData,
	}
	return c.eth.CallContract(ctx, message, nil)
}

func (c *Client) Stats(ctx context.Context) (Stats, error) {
	if _, err := c.method("getStats"); err != nil {
		return Stats{}, err
	}
	data, err := c.call(ctx, "getStats")
	if err != nil {
		return Stats{}, err
	}

	var output struct {
		Assignments *big.Int `abi:"assignments"`
		Submissions *big.Int `abi:"submissions"`
		Batches     *big.Int `abi:"batches"`
		Duplicates  *big.Int `abi:"duplicates"`
	}
	if err := c.contract.UnpackIntoInterface(&output, "getStats", data); err != nil {
		return Stats{}, fmt.Errorf("decode getStats: %w", err)
	}

	return Stats{
		Assignments: bigToUint64(output.Assignments),
		Submissions: bigToUint64(output.Submissions),
		Batches:     bigToUint64(output.Batches),
		Duplicates:  bigToUint64(output.Duplicates),
	}, nil
}

func (c *Client) AllSubmissions(ctx context.Context) ([]Submission, error) {
	if _, err := c.method("getAllSubmissions"); err != nil {
		return nil, err
	}
	data, err := c.call(ctx, "getAllSubmissions")
	if err != nil {
		return nil, err
	}

	var tuples []submissionTuple
	if err := c.contract.UnpackIntoInterface(&tuples, "getAllSubmissions", data); err != nil {
		return nil, fmt.Errorf("decode getAllSubmissions: %w", err)
	}

	result := make([]Submission, len(tuples))
	for i, tuple := range tuples {
		result[i] = tuple.toSubmission()
	}
	return result, nil
}

func (c *Client) Assignments(ctx context.Context) ([]Assignment, error) {
	if _, err := c.method("getAssignments"); err != nil {
		return nil, err
	}
	data, err := c.call(ctx, "getAssignments")
	if err != nil {
		return nil, err
	}

	var tuples []assignmentTuple
	if err := c.contract.UnpackIntoInterface(&tuples, "getAssignments", data); err != nil {
		return nil, fmt.Errorf("decode getAssignments: %w", err)
	}

	result := make([]Assignment, len(tuples))
	for i, tuple := range tuples {
		result[i] = tuple.toAssignment()
	}
	return result, nil
}

// AssignmentByID 调用合约现有 getAssignment(uint256) 实现 O(1) 单任务查询。
func (c *Client) AssignmentByID(ctx context.Context, id uint64) (*Assignment, error) {
	if _, err := c.method("getAssignment"); err != nil {
		return nil, err
	}
	data, err := c.call(ctx, "getAssignment", new(big.Int).SetUint64(id))
	if err != nil {
		return nil, err
	}

	var wrapper struct {
		Value assignmentTuple
	}
	if err := c.contract.UnpackIntoInterface(&wrapper, "getAssignment", data); err != nil {
		return nil, fmt.Errorf("decode getAssignment: %w", err)
	}

	assignment := wrapper.Value.toAssignment()
	if assignment.ID == 0 {
		return nil, nil
	}
	return &assignment, nil
}

func (c *Client) Batches(ctx context.Context) ([]Batch, error) {
	if _, err := c.method("getBatches"); err != nil {
		return nil, err
	}
	data, err := c.call(ctx, "getBatches")
	if err != nil {
		return nil, err
	}

	var tuples []batchTuple
	if err := c.contract.UnpackIntoInterface(&tuples, "getBatches", data); err != nil {
		return nil, fmt.Errorf("decode getBatches: %w", err)
	}

	result := make([]Batch, len(tuples))
	for i, tuple := range tuples {
		result[i] = tuple.toBatch()
	}
	return result, nil
}

func (c *Client) FirstSubmissionByHash(ctx context.Context, fileHash string) (*Submission, error) {
	if _, err := c.method("getFirstSubmissionByHash"); err != nil {
		return nil, err
	}
	data, err := c.call(ctx, "getFirstSubmissionByHash", common.HexToHash(fileHash))
	if err != nil {
		return nil, err
	}

	var wrapper struct {
		Value submissionTuple
	}
	if err := c.contract.UnpackIntoInterface(&wrapper, "getFirstSubmissionByHash", data); err != nil {
		return nil, fmt.Errorf("decode getFirstSubmissionByHash: %w", err)
	}

	submission := wrapper.Value.toSubmission()
	if submission.ID == 0 {
		return nil, nil
	}
	return &submission, nil
}

func (c *Client) SubmissionByID(ctx context.Context, id uint64) (*Submission, error) {
	if _, err := c.method("getSubmission"); err != nil {
		return nil, err
	}
	data, err := c.call(ctx, "getSubmission", new(big.Int).SetUint64(id))
	if err != nil {
		return nil, err
	}

	var wrapper struct {
		Value submissionTuple
	}
	if err := c.contract.UnpackIntoInterface(&wrapper, "getSubmission", data); err != nil {
		return nil, fmt.Errorf("decode getSubmission: %w", err)
	}

	submission := wrapper.Value.toSubmission()
	if submission.ID == 0 {
		return nil, nil
	}
	return &submission, nil
}

func (c *Client) VerifyBatchProof(ctx context.Context, batchID uint64, leaf string, proof []string) (bool, error) {
	if _, err := c.method("verifyBatchProof"); err != nil {
		return false, err
	}

	proofHashes := make([][32]byte, len(proof))
	for i, item := range proof {
		proofHashes[i] = common.HexToHash(item)
	}

	data, err := c.call(
		ctx,
		"verifyBatchProof",
		new(big.Int).SetUint64(batchID),
		common.HexToHash(leaf),
		proofHashes,
	)
	if err != nil {
		return false, err
	}

	var valid bool
	if err := c.contract.UnpackIntoInterface(&valid, "verifyBatchProof", data); err != nil {
		return false, fmt.Errorf("decode verifyBatchProof: %w", err)
	}
	return valid, nil
}

func StudentRoleHash() string {
	return crypto.Keccak256Hash([]byte("STUDENT_ROLE")).Hex()
}

func TeacherRoleHash() string {
	return crypto.Keccak256Hash([]byte("TEACHER_ROLE")).Hex()
}

func (c *Client) HasRole(ctx context.Context, roleHash, account string) (bool, error) {
	if _, err := c.method("hasRole"); err != nil {
		return false, err
	}

	data, err := c.call(
		ctx,
		"hasRole",
		common.HexToHash(roleHash),
		common.HexToAddress(account),
	)
	if err != nil {
		return false, err
	}

	var allowed bool
	if err := c.contract.UnpackIntoInterface(&allowed, "hasRole", data); err != nil {
		return false, fmt.Errorf("decode hasRole: %w", err)
	}
	return allowed, nil
}

func (c *Client) LatestBlock(ctx context.Context) (uint64, error) {
	number, err := c.eth.BlockNumber(ctx)
	if err != nil {
		return 0, err
	}
	return number, nil
}

// LatestHeader 通过单次 eth_getBlockByNumber("latest") 同时获取最新高度与区块哈希。
func (c *Client) LatestHeader(ctx context.Context) (uint64, string, error) {
	header, err := c.eth.HeaderByNumber(ctx, nil)
	if err != nil {
		return 0, "", err
	}
	if header == nil || header.Number == nil {
		return 0, "", fmt.Errorf("latest block header is nil")
	}
	return header.Number.Uint64(), header.Hash().Hex(), nil
}

func (c *Client) BlockTime(ctx context.Context, number uint64) (time.Time, error) {
	header, err := c.eth.HeaderByNumber(ctx, new(big.Int).SetUint64(number))
	if err != nil {
		return time.Time{}, err
	}
	return time.Unix(int64(header.Time), 0), nil
}

func (c *Client) BlockHash(ctx context.Context, number uint64) (string, error) {
	header, err := c.eth.HeaderByNumber(ctx, new(big.Int).SetUint64(number))
	if err != nil {
		return "", err
	}
	return header.Hash().Hex(), nil
}

func bigToUint64(value *big.Int) uint64 {
	if value == nil {
		return 0
	}
	return value.Uint64()
}
