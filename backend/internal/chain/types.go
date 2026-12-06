package chain

import "time"

type Stats struct {
	Assignments uint64 `json:"assignments"`
	Submissions uint64 `json:"submissions"`
	Batches     uint64 `json:"batches"`
	Duplicates  uint64 `json:"duplicates"`
}

type Assignment struct {
	ID          uint64 `json:"id"`
	Title       string `json:"title"`
	Course      string `json:"course"`
	Deadline    uint64 `json:"deadline"`
	CreatedAt   uint64 `json:"createdAt"`
	Creator     string `json:"creator"`
	Active      bool   `json:"active"`
	BlockNumber uint64 `json:"blockNumber,omitempty"`
	TxHash      string `json:"txHash,omitempty"`
}

type Submission struct {
	ID           uint64    `json:"id"`
	AssignmentID uint64    `json:"assignmentId"`
	Submitter    string    `json:"submitter"`
	FileHash     string    `json:"fileHash"`
	FileName     string    `json:"fileName"`
	URI          string    `json:"uri"`
	Timestamp    uint64    `json:"timestamp"`
	Late         bool      `json:"late"`
	Duplicate    bool      `json:"duplicate"`
	BlockNumber  uint64    `json:"blockNumber,omitempty"`
	BlockTime    time.Time `json:"blockTime,omitempty"`
	TxHash       string    `json:"txHash,omitempty"`
}

type Batch struct {
	ID          uint64    `json:"id"`
	Root        string    `json:"root"`
	Count       uint32    `json:"count"`
	Timestamp   uint64    `json:"timestamp"`
	Anchor      string    `json:"anchor"`
	BlockNumber uint64    `json:"blockNumber,omitempty"`
	BlockTime   time.Time `json:"blockTime,omitempty"`
	TxHash      string    `json:"txHash,omitempty"`
}

type AssignmentStatusChange struct {
	AssignmentID uint64 `json:"assignmentId"`
	Active       bool   `json:"active"`
	BlockNumber  uint64 `json:"blockNumber,omitempty"`
	TxHash       string `json:"txHash,omitempty"`
}

type StudentAuthorization struct {
	Student     string `json:"student"`
	Allowed     bool   `json:"allowed"`
	BlockNumber uint64 `json:"blockNumber,omitempty"`
	TxHash      string `json:"txHash,omitempty"`
}

type SubmittedEvent struct {
	Submission
}

type BatchEvent struct {
	Batch
}
