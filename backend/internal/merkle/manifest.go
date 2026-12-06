package merkle

import "time"

type ManifestEntry struct {
	SubmissionID uint64   `json:"submissionId"`
	AssignmentID uint64   `json:"assignmentId"`
	FileName     string   `json:"fileName,omitempty"`
	FileHash     string   `json:"fileHash,omitempty"`
	Submitter    string   `json:"submitter,omitempty"`
	Timestamp    uint64   `json:"timestamp,omitempty"`
	Leaf         string   `json:"leaf"`
	Proof        []string `json:"proof"`
}

type Manifest struct {
	Version   int             `json:"version"`
	BatchID   uint64          `json:"batchId,omitempty"`
	Root      string          `json:"root"`
	Count     int             `json:"count"`
	CreatedAt time.Time       `json:"createdAt"`
	Entries   []ManifestEntry `json:"entries"`
}
