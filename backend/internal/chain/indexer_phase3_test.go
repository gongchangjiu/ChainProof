package chain

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"

	"chainproof/backend/internal/model"
)

type stubBatchReader struct {
	latestBlock uint64
	blockHashes map[uint64]string
	events      map[[2]uint64][]IndexedEvent
	ranges      [][2]uint64

	latestHeaderCalls atomic.Int32
	blockHashCalls    atomic.Int32
}

func (s *stubBatchReader) Stats(context.Context) (Stats, error)                           { return Stats{}, nil }
func (s *stubBatchReader) AllSubmissions(context.Context) ([]Submission, error)           { return nil, nil }
func (s *stubBatchReader) Assignments(context.Context) ([]Assignment, error)              { return nil, nil }
func (s *stubBatchReader) Batches(context.Context) ([]Batch, error)                       { return nil, nil }
func (s *stubBatchReader) FirstSubmissionByHash(context.Context, string) (*Submission, error) {
	return nil, nil
}
func (s *stubBatchReader) SubmissionByID(context.Context, uint64) (*Submission, error) { return nil, nil }
func (s *stubBatchReader) VerifyTxSubmitted(context.Context, string, string, string) (*Submission, error) {
	return nil, nil
}
func (s *stubBatchReader) VerifyTxBatch(context.Context, string, string) (*Batch, error) { return nil, nil }
func (s *stubBatchReader) VerifyBatchProof(context.Context, uint64, string, []string) (bool, error) {
	return false, nil
}
func (s *stubBatchReader) HasRole(context.Context, string, string) (bool, error) { return false, nil }
func (s *stubBatchReader) LatestBlock(context.Context) (uint64, error)           { return s.latestBlock, nil }
func (s *stubBatchReader) BlockTime(context.Context, uint64) (time.Time, error)  { return time.Now(), nil }
func (s *stubBatchReader) BlockHash(_ context.Context, num uint64) (string, error) {
	s.blockHashCalls.Add(1)
	if h, ok := s.blockHashes[num]; ok {
		return h, nil
	}
	return common.BigToHash(common.Big1).Hex(), nil
}
func (s *stubBatchReader) SubmittedEvents(context.Context, uint64, uint64) ([]SubmittedEvent, error) {
	return nil, nil
}
func (s *stubBatchReader) AssignmentEvents(context.Context, uint64, uint64) ([]Assignment, error) {
	return nil, nil
}
func (s *stubBatchReader) AssignmentStatusEvents(context.Context, uint64, uint64) ([]AssignmentStatusChange, error) {
	return nil, nil
}
func (s *stubBatchReader) StudentAuthorizedEvents(context.Context, uint64, uint64) ([]StudentAuthorization, error) {
	return nil, nil
}
func (s *stubBatchReader) BatchEvents(context.Context, uint64, uint64) ([]BatchEvent, error) {
	return nil, nil
}

func (s *stubBatchReader) LatestHeader(context.Context) (uint64, string, error) {
	s.latestHeaderCalls.Add(1)
	return s.latestBlock, s.blockHashes[s.latestBlock], nil
}

func (s *stubBatchReader) FetchEvents(_ context.Context, from, to uint64) ([]IndexedEvent, error) {
	s.ranges = append(s.ranges, [2]uint64{from, to})
	return s.events[[2]uint64{from, to}], nil
}

func TestIndexerChunkedBatchSyncIdleAndResetCallback(t *testing.T) {
	db, _ := newIndexerTestDB(t)
	reader := &stubBatchReader{
		latestBlock: 15,
		blockHashes: map[uint64]string{
			12: "0x0000000000000000000000000000000000000000000000000000000000000012",
			15: "0x0000000000000000000000000000000000000000000000000000000000000015",
		},
		events: map[[2]uint64][]IndexedEvent{
			{10, 12}: {
				{
					Kind:        EventAssignmentCreated,
					BlockNumber: 10,
					LogIndex:    0,
					Assignment:  Assignment{ID: 1, Title: "T1", Course: "C1", Creator: "0x0000000000000000000000000000000000000001"},
				},
				{
					Kind:         EventAssignmentStatusChanged,
					BlockNumber:  11,
					LogIndex:     1,
					StatusChange: AssignmentStatusChange{AssignmentID: 1, Active: false},
				},
			},
			{13, 15}: {
				{
					Kind:        EventSubmitted,
					BlockNumber: 14,
					LogIndex:    0,
					Submitted: SubmittedEvent{
						Submission: Submission{
							ID:           101,
							AssignmentID: 1,
							Submitter:    "0x0000000000000000000000000000000000000002",
							FileHash:     "0x1111111111111111111111111111111111111111111111111111111111111111",
							FileName:     "a.pdf",
							BlockNumber:  14,
							BlockTime:    time.Unix(1700000000, 0),
						},
					},
				},
			},
		},
	}

	idx := NewIndexer(reader, db, time.Second)
	idx.SetStartBlock(10)
	idx.SetChunkSize(3)
	var resetCalls atomic.Int32
	idx.SetOnReset(func() { resetCalls.Add(1) })

	if err := idx.sync(context.Background()); err != nil {
		t.Fatalf("first sync failed: %v", err)
	}
	if len(reader.ranges) != 2 || reader.ranges[0] != [2]uint64{10, 12} || reader.ranges[1] != [2]uint64{13, 15} {
		t.Fatalf("unexpected chunk ranges: %+v", reader.ranges)
	}

	var assign model.Assignment
	if err := db.Where("chain_assignment_id = ?", 1).First(&assign).Error; err != nil {
		t.Fatal(err)
	}
	if assign.Status != "closed" {
		t.Fatalf("expected status=closed after ordered events, got %q", assign.Status)
	}
	var sub model.Submission
	if err := db.Where("chain_submission_id = ?", 101).First(&sub).Error; err != nil {
		t.Fatal(err)
	}
	if sub.AssignmentID != assign.ID {
		t.Fatalf("expected linked assignmentId=%d, got %d", assign.ID, sub.AssignmentID)
	}

	// 空转再次 sync：应仅调 LatestHeader，不再调 BlockHash
	beforeHashCalls := reader.blockHashCalls.Load()
	if err := idx.sync(context.Background()); err != nil {
		t.Fatalf("idle sync failed: %v", err)
	}
	if reader.blockHashCalls.Load() != beforeHashCalls {
		t.Fatalf("expected zero BlockHash calls on idle sync, got %d -> %d", beforeHashCalls, reader.blockHashCalls.Load())
	}

	// 模拟链重置（同高度哈希变更）：应触发 onReset 回调并重建
	// 模拟链重置：块 15 哈希变化，新链最新高度 12，块 6 创建 assignment #1、块 11 关闭 assignment #1。
	// 若 resetIndex 未清 startBlock=10，将永久漏扫块 6 并在块 11 报 assignment 1 not indexed yet 卡死。
	reader.latestBlock = 12
	reader.blockHashes[3] = "0x0000000000000000000000000000000000000000000000000000000000000081"
	reader.blockHashes[6] = "0x0000000000000000000000000000000000000000000000000000000000000082"
	reader.blockHashes[9] = "0x0000000000000000000000000000000000000000000000000000000000000083"
	reader.blockHashes[12] = "0x0000000000000000000000000000000000000000000000000000000000000088"
	reader.blockHashes[15] = "0x0000000000000000000000000000000000000000000000000000000000000099"
	reader.events = map[[2]uint64][]IndexedEvent{
		{4, 6}: {
			{
				Kind:        EventAssignmentCreated,
				BlockNumber: 6,
				LogIndex:    0,
				Assignment:  Assignment{ID: 1, Title: "Reset Assignment", Course: "CS", Active: true, Creator: "0x0000000000000000000000000000000000000001"},
			},
		},
		{10, 12}: {
			{
				Kind:         EventAssignmentStatusChanged,
				BlockNumber:  11,
				LogIndex:     0,
				StatusChange: AssignmentStatusChange{AssignmentID: 1, Active: false},
			},
		},
	}
	if err := idx.sync(context.Background()); err != nil {
		t.Fatalf("reset sync failed: %v", err)
	}
	if resetCalls.Load() != 1 {
		t.Fatalf("expected onReset to be called once, got %d", resetCalls.Load())
	}
	var indexed model.Assignment
	if err := db.Where("chain_assignment_id = ?", 1).First(&indexed).Error; err != nil {
		t.Fatalf("expected block-6 assignment to be indexed after reset, got err: %v", err)
	}
	if indexed.Status != "closed" {
		t.Fatalf("expected block-11 assignment status=closed, got %q", indexed.Status)
	}
}

func TestDecodeMergedLogsSkipsRemovedAndSortsByBlockAndIndex(t *testing.T) {
	const minimalABI = `[
		{"type":"event","name":"AssignmentCreated","inputs":[{"name":"id","type":"uint256","indexed":true},{"name":"creator","type":"address","indexed":true},{"name":"title","type":"string","indexed":false},{"name":"course","type":"string","indexed":false},{"name":"deadline","type":"uint64","indexed":false}]},
		{"type":"event","name":"AssignmentStatusChanged","inputs":[{"name":"assignmentId","type":"uint256","indexed":true},{"name":"active","type":"bool","indexed":false}]},
		{"type":"event","name":"StudentAuthorized","inputs":[{"name":"student","type":"address","indexed":true},{"name":"allowed","type":"bool","indexed":false}]},
		{"type":"event","name":"Submitted","inputs":[{"name":"id","type":"uint256","indexed":true},{"name":"assignmentId","type":"uint256","indexed":true},{"name":"submitter","type":"address","indexed":true},{"name":"fileHash","type":"bytes32","indexed":false},{"name":"fileName","type":"string","indexed":false},{"name":"uri","type":"string","indexed":false},{"name":"timestamp","type":"uint64","indexed":false},{"name":"late","type":"bool","indexed":false},{"name":"duplicate","type":"bool","indexed":false}]},
		{"type":"event","name":"BatchAnchored","inputs":[{"name":"id","type":"uint256","indexed":true},{"name":"anchor","type":"address","indexed":true},{"name":"root","type":"bytes32","indexed":false},{"name":"count","type":"uint32","indexed":false},{"name":"timestamp","type":"uint64","indexed":false}]}
	]`
	parsed, err := abi.JSON(strings.NewReader(minimalABI))
	if err != nil {
		t.Fatal(err)
	}
	client := &Client{contract: parsed}

	statusEv := parsed.Events["AssignmentStatusChanged"]
	authEv := parsed.Events["StudentAuthorized"]
	statusData, _ := statusEv.Inputs.NonIndexed().Pack(false)
	authData, _ := authEv.Inputs.NonIndexed().Pack(true)

	logs := []types.Log{
		{
			BlockNumber: 20,
			Index:       2,
			Topics:      []common.Hash{statusEv.ID, common.BigToHash(common.Big1)},
			Data:        statusData,
		},
		{
			BlockNumber: 20,
			Index:       1,
			Removed:     true, // 重组撤回，必须忽略
			Topics:      []common.Hash{authEv.ID, common.BytesToHash(common.HexToAddress("0x1").Bytes())},
			Data:        authData,
		},
		{
			BlockNumber: 19,
			Index:       5,
			Topics:      []common.Hash{authEv.ID, common.BytesToHash(common.HexToAddress("0x2").Bytes())},
			Data:        authData,
		},
	}

	events, err := client.decodeMergedLogs(context.Background(), logs)
	if err != nil {
		t.Fatalf("decodeMergedLogs failed: %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("expected 2 non-removed events, got %d", len(events))
	}
	if events[0].BlockNumber != 19 || events[0].Kind != EventStudentAuthorized {
		t.Fatalf("unexpected first event: %+v", events[0])
	}
	if events[1].BlockNumber != 20 || events[1].Kind != EventAssignmentStatusChanged {
		t.Fatalf("unexpected second event: %+v", events[1])
	}
}
