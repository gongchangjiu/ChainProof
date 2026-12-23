package chain

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

type submissionTuple struct {
	ID           *big.Int       `abi:"id"`
	AssignmentID *big.Int       `abi:"assignmentId"`
	Submitter    common.Address `abi:"submitter"`
	FileHash     [32]byte       `abi:"fileHash"`
	FileName     string         `abi:"fileName"`
	URI          string         `abi:"uri"`
	Timestamp    uint64         `abi:"timestamp"`
	Late         bool           `abi:"late"`
	Duplicate    bool           `abi:"duplicate"`
}

func (t submissionTuple) toSubmission() Submission {
	return Submission{
		ID:           bigToUint64(t.ID),
		AssignmentID: bigToUint64(t.AssignmentID),
		Submitter:    t.Submitter.Hex(),
		FileHash:     common.Hash(t.FileHash).Hex(),
		FileName:     t.FileName,
		URI:          t.URI,
		Timestamp:    t.Timestamp,
		Late:         t.Late,
		Duplicate:    t.Duplicate,
	}
}

type assignmentTuple struct {
	ID        *big.Int       `abi:"id"`
	Title     string         `abi:"title"`
	Course    string         `abi:"course"`
	Deadline  uint64         `abi:"deadline"`
	CreatedAt uint64         `abi:"createdAt"`
	Creator   common.Address `abi:"creator"`
	Active    bool           `abi:"active"`
}

func (t assignmentTuple) toAssignment() Assignment {
	return Assignment{
		ID:        bigToUint64(t.ID),
		Title:     t.Title,
		Course:    t.Course,
		Deadline:  t.Deadline,
		CreatedAt: t.CreatedAt,
		Creator:   t.Creator.Hex(),
		Active:    t.Active,
	}
}

type batchTuple struct {
	ID        *big.Int       `abi:"id"`
	Root      [32]byte       `abi:"root"`
	Count     uint32         `abi:"count"`
	Timestamp uint64         `abi:"timestamp"`
	Anchor    common.Address `abi:"anchor"`
}

func (t batchTuple) toBatch() Batch {
	return Batch{
		ID:        bigToUint64(t.ID),
		Root:      common.Hash(t.Root).Hex(),
		Count:     t.Count,
		Timestamp: t.Timestamp,
		Anchor:    t.Anchor.Hex(),
	}
}

func (c *Client) parseSubmittedLog(log types.Log) (Submission, error) {
	event, ok := c.contract.Events["Submitted"]
	if !ok {
		return Submission{}, errors.New("Submitted event not found in abi")
	}
	if len(log.Topics) < 4 {
		return Submission{}, errors.New("Submitted event has insufficient topics")
	}

	values, err := event.Inputs.NonIndexed().Unpack(log.Data)
	if err != nil {
		return Submission{}, fmt.Errorf("decode submitted data: %w", err)
	}
	if len(values) < 6 {
		return Submission{}, errors.New("Submitted event data has insufficient fields")
	}

	fileHash, ok := values[0].([32]byte)
	if !ok {
		return Submission{}, errors.New("invalid file hash field")
	}
	fileName, _ := values[1].(string)
	uri, _ := values[2].(string)
	timestamp, _ := values[3].(uint64)
	late, _ := values[4].(bool)
	duplicate, _ := values[5].(bool)

	return Submission{
		ID:           new(big.Int).SetBytes(log.Topics[1].Bytes()).Uint64(),
		AssignmentID: new(big.Int).SetBytes(log.Topics[2].Bytes()).Uint64(),
		Submitter:    common.BytesToAddress(log.Topics[3].Bytes()).Hex(),
		FileHash:     common.Hash(fileHash).Hex(),
		FileName:     fileName,
		URI:          uri,
		Timestamp:    timestamp,
		Late:         late,
		Duplicate:    duplicate,
		BlockNumber:  log.BlockNumber,
		TxHash:       log.TxHash.Hex(),
	}, nil
}

func (c *Client) parseBatchLog(log types.Log) (Batch, error) {
	event, ok := c.contract.Events["BatchAnchored"]
	if !ok {
		return Batch{}, errors.New("BatchAnchored event not found in abi")
	}
	if len(log.Topics) < 3 {
		return Batch{}, errors.New("BatchAnchored event has insufficient topics")
	}

	values, err := event.Inputs.NonIndexed().Unpack(log.Data)
	if err != nil {
		return Batch{}, fmt.Errorf("decode batch data: %w", err)
	}
	if len(values) < 3 {
		return Batch{}, errors.New("BatchAnchored event data has insufficient fields")
	}

	root, ok := values[0].([32]byte)
	if !ok {
		return Batch{}, errors.New("invalid merkle root field")
	}
	count, _ := values[1].(uint32)
	timestamp, _ := values[2].(uint64)

	return Batch{
		ID:          new(big.Int).SetBytes(log.Topics[1].Bytes()).Uint64(),
		Root:        common.Hash(root).Hex(),
		Count:       count,
		Timestamp:   timestamp,
		Anchor:      common.BytesToAddress(log.Topics[2].Bytes()).Hex(),
		BlockNumber: log.BlockNumber,
		TxHash:      log.TxHash.Hex(),
	}, nil
}

func (c *Client) parseAssignmentLog(log types.Log) (Assignment, error) {
	event, ok := c.contract.Events["AssignmentCreated"]
	if !ok {
		return Assignment{}, errors.New("AssignmentCreated event not found in abi")
	}
	if len(log.Topics) < 3 {
		return Assignment{}, errors.New("AssignmentCreated event has insufficient topics")
	}

	values, err := event.Inputs.NonIndexed().Unpack(log.Data)
	if err != nil {
		return Assignment{}, fmt.Errorf("decode assignment data: %w", err)
	}
	if len(values) < 3 {
		return Assignment{}, errors.New("AssignmentCreated event data has insufficient fields")
	}

	title, _ := values[0].(string)
	course, _ := values[1].(string)
	deadline, _ := values[2].(uint64)

	return Assignment{
		ID:       new(big.Int).SetBytes(log.Topics[1].Bytes()).Uint64(),
		Title:    title,
		Course:   course,
		Deadline: deadline,
		Creator:  common.BytesToAddress(log.Topics[2].Bytes()).Hex(),
		Active:   true,
	}, nil
}

func (c *Client) parseAssignmentStatusLog(log types.Log) (AssignmentStatusChange, error) {
	event, ok := c.contract.Events["AssignmentStatusChanged"]
	if !ok {
		return AssignmentStatusChange{}, errors.New("AssignmentStatusChanged event not found in abi")
	}
	if len(log.Topics) < 2 {
		return AssignmentStatusChange{}, errors.New("AssignmentStatusChanged event has insufficient topics")
	}

	values, err := event.Inputs.NonIndexed().Unpack(log.Data)
	if err != nil {
		return AssignmentStatusChange{}, fmt.Errorf("decode assignment status data: %w", err)
	}
	if len(values) < 1 {
		return AssignmentStatusChange{}, errors.New("AssignmentStatusChanged event data has insufficient fields")
	}

	active, _ := values[0].(bool)
	return AssignmentStatusChange{
		AssignmentID: new(big.Int).SetBytes(log.Topics[1].Bytes()).Uint64(),
		Active:       active,
		BlockNumber:  log.BlockNumber,
		TxHash:       log.TxHash.Hex(),
	}, nil
}

func (c *Client) parseStudentAuthorizedLog(log types.Log) (StudentAuthorization, error) {
	event, ok := c.contract.Events["StudentAuthorized"]
	if !ok {
		return StudentAuthorization{}, errors.New("StudentAuthorized event not found in abi")
	}
	if len(log.Topics) < 2 {
		return StudentAuthorization{}, errors.New("StudentAuthorized event has insufficient topics")
	}

	values, err := event.Inputs.NonIndexed().Unpack(log.Data)
	if err != nil {
		return StudentAuthorization{}, fmt.Errorf("decode student authorization data: %w", err)
	}
	if len(values) < 1 {
		return StudentAuthorization{}, errors.New("StudentAuthorized event data has insufficient fields")
	}

	allowed, _ := values[0].(bool)
	return StudentAuthorization{
		Student:     common.BytesToAddress(log.Topics[1].Bytes()).Hex(),
		Allowed:     allowed,
		BlockNumber: log.BlockNumber,
		TxHash:      log.TxHash.Hex(),
	}, nil
}

func (c *Client) VerifyTxSubmitted(ctx context.Context, txHash, fileHash, submitter string) (*Submission, error) {
	receipt, err := c.eth.TransactionReceipt(ctx, common.HexToHash(txHash))
	if err != nil {
		return nil, fmt.Errorf("get transaction receipt: %w", err)
	}
	if receipt.Status != types.ReceiptStatusSuccessful {
		return nil, errors.New("transaction failed")
	}

	for _, log := range receipt.Logs {
		if log.Address != c.address {
			continue
		}
		event, ok := c.contract.Events["Submitted"]
		if !ok || len(log.Topics) == 0 || log.Topics[0] != event.ID {
			continue
		}

		submission, err := c.parseSubmittedLog(*log)
		if err != nil {
			return nil, err
		}
		if !strings.EqualFold(submission.FileHash, fileHash) {
			continue
		}
		if !strings.EqualFold(submission.Submitter, submitter) {
			continue
		}

		blockTime, err := c.BlockTime(ctx, submission.BlockNumber)
		if err == nil {
			submission.BlockTime = blockTime
		}
		return &submission, nil
	}

	return nil, errors.New("Submitted event not found in transaction")
}

func (c *Client) VerifyTxBatch(ctx context.Context, txHash, root string) (*Batch, error) {
	receipt, err := c.eth.TransactionReceipt(ctx, common.HexToHash(txHash))
	if err != nil {
		return nil, fmt.Errorf("get transaction receipt: %w", err)
	}
	if receipt.Status != types.ReceiptStatusSuccessful {
		return nil, errors.New("transaction failed")
	}

	for _, log := range receipt.Logs {
		if log.Address != c.address {
			continue
		}
		event, ok := c.contract.Events["BatchAnchored"]
		if !ok || len(log.Topics) == 0 || log.Topics[0] != event.ID {
			continue
		}

		batch, err := c.parseBatchLog(*log)
		if err != nil {
			return nil, err
		}
		if root != "" && !strings.EqualFold(batch.Root, root) {
			continue
		}

		blockTime, err := c.BlockTime(ctx, batch.BlockNumber)
		if err == nil {
			batch.BlockTime = blockTime
		}
		return &batch, nil
	}

	return nil, errors.New("BatchAnchored event not found in transaction")
}

// FetchEvents 通过单次多 topic eth_getLogs 合并拉取 5 类合约事件，过滤 Removed 日志并按 (BlockNumber, Index) 稳定排序。
func (c *Client) FetchEvents(ctx context.Context, fromBlock, toBlock uint64) ([]IndexedEvent, error) {
	if fromBlock > toBlock {
		return nil, nil
	}

	evAssign, okAssign := c.contract.Events["AssignmentCreated"]
	evStatus, okStatus := c.contract.Events["AssignmentStatusChanged"]
	evAuth, okAuth := c.contract.Events["StudentAuthorized"]
	evSub, okSub := c.contract.Events["Submitted"]
	evBatch, okBatch := c.contract.Events["BatchAnchored"]
	if !okAssign || !okStatus || !okAuth || !okSub || !okBatch {
		return nil, errors.New("required contract events not found in abi")
	}

	logs, err := c.eth.FilterLogs(ctx, ethereum.FilterQuery{
		FromBlock: new(big.Int).SetUint64(fromBlock),
		ToBlock:   new(big.Int).SetUint64(toBlock),
		Addresses: []common.Address{c.address},
		Topics: [][]common.Hash{{
			evAssign.ID,
			evStatus.ID,
			evAuth.ID,
			evSub.ID,
			evBatch.ID,
		}},
	})
	if err != nil {
		return nil, err
	}

	return c.decodeMergedLogs(ctx, logs)
}

func (c *Client) decodeMergedLogs(ctx context.Context, logs []types.Log) ([]IndexedEvent, error) {
	evAssign := c.contract.Events["AssignmentCreated"]
	evStatus := c.contract.Events["AssignmentStatusChanged"]
	evAuth := c.contract.Events["StudentAuthorized"]
	evSub := c.contract.Events["Submitted"]
	evBatch := c.contract.Events["BatchAnchored"]

	// 过滤链重组撤回的日志（KI-17）并按 (BlockNumber, Index) 稳定排序。
	filtered := make([]types.Log, 0, len(logs))
	for _, entry := range logs {
		if entry.Removed || len(entry.Topics) == 0 {
			continue
		}
		filtered = append(filtered, entry)
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		if filtered[i].BlockNumber != filtered[j].BlockNumber {
			return filtered[i].BlockNumber < filtered[j].BlockNumber
		}
		return filtered[i].Index < filtered[j].Index
	})

	blockTimes := make(map[uint64]time.Time)
	resolveBlockTime := func(blockNum uint64, eventTS uint64) (time.Time, error) {
		if eventTS > 0 {
			return time.Unix(int64(eventTS), 0), nil
		}
		if cached, exists := blockTimes[blockNum]; exists {
			return cached, nil
		}
		bt, err := c.BlockTime(ctx, blockNum)
		if err != nil {
			return time.Time{}, err
		}
		blockTimes[blockNum] = bt
		return bt, nil
	}

	result := make([]IndexedEvent, 0, len(filtered))
	for _, entry := range filtered {
		topic0 := entry.Topics[0]
		switch topic0 {
		case evAssign.ID:
			assignment, err := c.parseAssignmentLog(entry)
			if err != nil {
				return nil, err
			}
			result = append(result, IndexedEvent{
				Kind:        EventAssignmentCreated,
				BlockNumber: entry.BlockNumber,
				LogIndex:    entry.Index,
				Assignment:  assignment,
			})
		case evStatus.ID:
			change, err := c.parseAssignmentStatusLog(entry)
			if err != nil {
				return nil, err
			}
			result = append(result, IndexedEvent{
				Kind:         EventAssignmentStatusChanged,
				BlockNumber:  entry.BlockNumber,
				LogIndex:     entry.Index,
				StatusChange: change,
			})
		case evAuth.ID:
			authorization, err := c.parseStudentAuthorizedLog(entry)
			if err != nil {
				return nil, err
			}
			result = append(result, IndexedEvent{
				Kind:        EventStudentAuthorized,
				BlockNumber: entry.BlockNumber,
				LogIndex:    entry.Index,
				StudentAuth: authorization,
			})
		case evSub.ID:
			submission, err := c.parseSubmittedLog(entry)
			if err != nil {
				return nil, err
			}
			bt, err := resolveBlockTime(entry.BlockNumber, submission.Timestamp)
			if err != nil {
				return nil, err
			}
			submission.BlockTime = bt
			result = append(result, IndexedEvent{
				Kind:        EventSubmitted,
				BlockNumber: entry.BlockNumber,
				LogIndex:    entry.Index,
				Submitted:   SubmittedEvent{Submission: submission},
			})
		case evBatch.ID:
			batch, err := c.parseBatchLog(entry)
			if err != nil {
				return nil, err
			}
			bt, err := resolveBlockTime(entry.BlockNumber, batch.Timestamp)
			if err != nil {
				return nil, err
			}
			batch.BlockTime = bt
			result = append(result, IndexedEvent{
				Kind:        EventBatchAnchored,
				BlockNumber: entry.BlockNumber,
				LogIndex:    entry.Index,
				Batch:       BatchEvent{Batch: batch},
			})
		}
	}
	return result, nil
}

func (c *Client) SubmittedEvents(ctx context.Context, fromBlock, toBlock uint64) ([]SubmittedEvent, error) {
	if fromBlock > toBlock {
		return nil, nil
	}

	event, ok := c.contract.Events["Submitted"]
	if !ok {
		return nil, errors.New("Submitted event not found in abi")
	}

	logs, err := c.eth.FilterLogs(ctx, ethereum.FilterQuery{
		FromBlock: new(big.Int).SetUint64(fromBlock),
		ToBlock:   new(big.Int).SetUint64(toBlock),
		Addresses: []common.Address{c.address},
		Topics:    [][]common.Hash{{event.ID}},
	})
	if err != nil {
		return nil, err
	}

	blockTimes := make(map[uint64]time.Time)
	result := make([]SubmittedEvent, 0, len(logs))
	for _, entry := range logs {
		if entry.Removed {
			continue
		}
		submission, err := c.parseSubmittedLog(entry)
		if err != nil {
			return nil, err
		}

		if submission.Timestamp > 0 {
			submission.BlockTime = time.Unix(int64(submission.Timestamp), 0)
		} else {
			blockTime, exists := blockTimes[entry.BlockNumber]
			if !exists {
				blockTime, err = c.BlockTime(ctx, entry.BlockNumber)
				if err != nil {
					return nil, err
				}
				blockTimes[entry.BlockNumber] = blockTime
			}
			submission.BlockTime = blockTime
		}

		result = append(result, SubmittedEvent{Submission: submission})
	}
	return result, nil
}

func (c *Client) AssignmentEvents(ctx context.Context, fromBlock, toBlock uint64) ([]Assignment, error) {
	if fromBlock > toBlock {
		return nil, nil
	}

	event, ok := c.contract.Events["AssignmentCreated"]
	if !ok {
		return nil, errors.New("AssignmentCreated event not found in abi")
	}

	logs, err := c.eth.FilterLogs(ctx, ethereum.FilterQuery{
		FromBlock: new(big.Int).SetUint64(fromBlock),
		ToBlock:   new(big.Int).SetUint64(toBlock),
		Addresses: []common.Address{c.address},
		Topics:    [][]common.Hash{{event.ID}},
	})
	if err != nil {
		return nil, err
	}

	result := make([]Assignment, 0, len(logs))
	for _, entry := range logs {
		if entry.Removed {
			continue
		}
		assignment, err := c.parseAssignmentLog(entry)
		if err != nil {
			return nil, err
		}
		result = append(result, assignment)
	}
	return result, nil
}

func (c *Client) AssignmentStatusEvents(ctx context.Context, fromBlock, toBlock uint64) ([]AssignmentStatusChange, error) {
	if fromBlock > toBlock {
		return nil, nil
	}

	event, ok := c.contract.Events["AssignmentStatusChanged"]
	if !ok {
		return nil, errors.New("AssignmentStatusChanged event not found in abi")
	}

	logs, err := c.eth.FilterLogs(ctx, ethereum.FilterQuery{
		FromBlock: new(big.Int).SetUint64(fromBlock),
		ToBlock:   new(big.Int).SetUint64(toBlock),
		Addresses: []common.Address{c.address},
		Topics:    [][]common.Hash{{event.ID}},
	})
	if err != nil {
		return nil, err
	}

	result := make([]AssignmentStatusChange, 0, len(logs))
	for _, entry := range logs {
		if entry.Removed {
			continue
		}
		change, err := c.parseAssignmentStatusLog(entry)
		if err != nil {
			return nil, err
		}
		result = append(result, change)
	}
	return result, nil
}

func (c *Client) StudentAuthorizedEvents(ctx context.Context, fromBlock, toBlock uint64) ([]StudentAuthorization, error) {
	if fromBlock > toBlock {
		return nil, nil
	}

	event, ok := c.contract.Events["StudentAuthorized"]
	if !ok {
		return nil, errors.New("StudentAuthorized event not found in abi")
	}

	logs, err := c.eth.FilterLogs(ctx, ethereum.FilterQuery{
		FromBlock: new(big.Int).SetUint64(fromBlock),
		ToBlock:   new(big.Int).SetUint64(toBlock),
		Addresses: []common.Address{c.address},
		Topics:    [][]common.Hash{{event.ID}},
	})
	if err != nil {
		return nil, err
	}

	result := make([]StudentAuthorization, 0, len(logs))
	for _, entry := range logs {
		if entry.Removed {
			continue
		}
		authorization, err := c.parseStudentAuthorizedLog(entry)
		if err != nil {
			return nil, err
		}
		result = append(result, authorization)
	}
	return result, nil
}

func (c *Client) BatchEvents(ctx context.Context, fromBlock, toBlock uint64) ([]BatchEvent, error) {
	if fromBlock > toBlock {
		return nil, nil
	}

	event, ok := c.contract.Events["BatchAnchored"]
	if !ok {
		return nil, errors.New("BatchAnchored event not found in abi")
	}

	logs, err := c.eth.FilterLogs(ctx, ethereum.FilterQuery{
		FromBlock: new(big.Int).SetUint64(fromBlock),
		ToBlock:   new(big.Int).SetUint64(toBlock),
		Addresses: []common.Address{c.address},
		Topics:    [][]common.Hash{{event.ID}},
	})
	if err != nil {
		return nil, err
	}

	blockTimes := make(map[uint64]time.Time)
	result := make([]BatchEvent, 0, len(logs))
	for _, entry := range logs {
		if entry.Removed {
			continue
		}
		batch, err := c.parseBatchLog(entry)
		if err != nil {
			return nil, err
		}

		if batch.Timestamp > 0 {
			batch.BlockTime = time.Unix(int64(batch.Timestamp), 0)
		} else {
			blockTime, exists := blockTimes[entry.BlockNumber]
			if !exists {
				blockTime, err = c.BlockTime(ctx, entry.BlockNumber)
				if err != nil {
					return nil, err
				}
				blockTimes[entry.BlockNumber] = blockTime
			}
			batch.BlockTime = blockTime
		}

		result = append(result, BatchEvent{Batch: batch})
	}
	return result, nil
}
