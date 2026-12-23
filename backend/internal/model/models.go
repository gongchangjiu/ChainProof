package model

import "time"

// User 保存链下用户资料；链上只使用钱包地址，不保存姓名/学号/邮箱。
type User struct {
	ID            uint   `gorm:"primaryKey" json:"id"`
	WalletAddress string `gorm:"size:42;uniqueIndex;not null" json:"walletAddress"`
	StudentNo     string `gorm:"size:32" json:"studentNo,omitempty"`
	Name          string `gorm:"size:64" json:"name,omitempty"`
	Email         string `gorm:"size:128" json:"email,omitempty"`
	Department    string `gorm:"size:128" json:"department,omitempty"`
	Note          string `gorm:"size:255" json:"note,omitempty"`
	Role          string `gorm:"size:16;default:student;index" json:"role"`
	Status        string `gorm:"size:16;default:active" json:"status"`
	// ChainAuthorized 记录链上 STUDENT_ROLE 的当前状态；链上仍是提交权限的最终来源。
	ChainAuthorized bool      `gorm:"default:false;index" json:"chainAuthorized"`
	CreatedAt       time.Time `json:"createdAt"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

// AuthNonce 用于钱包签名登录的一次性 nonce。
type AuthNonce struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	Address   string     `gorm:"size:42;index;index:idx_auth_nonces_addr_exp,priority:1;not null" json:"address"`
	Nonce     string     `gorm:"size:64;uniqueIndex;not null" json:"nonce"`
	Message   string     `gorm:"type:text;not null" json:"message"`
	ExpiresAt time.Time  `gorm:"index;index:idx_auth_nonces_addr_exp,priority:3;not null" json:"expiresAt"`
	UsedAt    *time.Time `gorm:"index:idx_auth_nonces_addr_exp,priority:2" json:"usedAt,omitempty"`
	CreatedAt time.Time  `gorm:"index:idx_auth_nonces_addr_exp,priority:4" json:"createdAt"`
}

type Course struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Code      string    `gorm:"size:32;uniqueIndex" json:"code"`
	Name      string    `gorm:"size:128;not null" json:"name"`
	Term      string    `gorm:"size:32" json:"term"`
	TeacherID uint      `gorm:"index" json:"teacherId"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type Assignment struct {
	ID                uint       `gorm:"primaryKey" json:"id"`
	CourseID          uint       `gorm:"index" json:"courseId"`
	ChainAssignmentID uint64     `gorm:"uniqueIndex;not null" json:"chainAssignmentId"`
	Title             string     `gorm:"size:255;not null" json:"title"`
	Course            string     `gorm:"size:255;index" json:"course,omitempty"`
	Creator           string     `gorm:"size:42" json:"creator,omitempty"`
	Description       string     `gorm:"type:text" json:"description,omitempty"`
	Deadline          *time.Time `json:"deadline,omitempty"`
	Status            string     `gorm:"size:16;default:active;index" json:"status"`
	MetadataURI       string     `gorm:"size:512" json:"metadataUri,omitempty"`
	CreatedAt         time.Time  `json:"createdAt"`
	UpdatedAt         time.Time  `json:"updatedAt"`
}

type FileAsset struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	OwnerID     uint      `gorm:"index;not null" json:"ownerId"`
	FileName    string    `gorm:"size:255;not null" json:"fileName"`
	MimeType    string    `gorm:"size:128" json:"mimeType"`
	SizeBytes   int64     `json:"sizeBytes"`
	StoragePath string    `gorm:"size:512;not null" json:"-"`
	SHA256      string    `gorm:"size:66;index;not null" json:"sha256"`
	CreatedAt   time.Time `json:"createdAt"`
}

func (FileAsset) TableName() string { return "files" }

type Submission struct {
	ID                uint      `gorm:"primaryKey" json:"id"`
	ChainSubmissionID uint64    `gorm:"uniqueIndex;index:idx_submissions_assign_chain,priority:2;index:idx_submissions_user_chain,priority:2;index:idx_submissions_hash_chain,priority:2;not null" json:"chainSubmissionId"`
	ChainAssignmentID uint64    `gorm:"index" json:"chainAssignmentId"`
	AssignmentID      uint      `gorm:"index;index:idx_submissions_assign_chain,priority:1" json:"assignmentId"`
	UserID            uint      `gorm:"index;index:idx_submissions_user_chain,priority:1" json:"userId"`
	Submitter         string    `gorm:"size:42" json:"submitter"`
	FileID            *uint     `gorm:"index" json:"fileId,omitempty"`
	FileHash          string    `gorm:"size:66;index;index:idx_submissions_hash_chain,priority:1;not null" json:"fileHash"`
	FileName          string    `gorm:"size:255" json:"fileName"`
	URI               string    `gorm:"size:512" json:"uri,omitempty"`
	BlockNumber       uint64    `json:"blockNumber"`
	BlockTime         time.Time `json:"blockTime"`
	TxHash            string    `gorm:"size:66" json:"txHash"`
	Late              bool      `json:"late"`
	Duplicate         bool      `gorm:"index" json:"duplicate"`
	CreatedAt         time.Time `json:"createdAt"`
}

func (Submission) TableName() string { return "submissions" }

type SimilarityReport struct {
	ID            uint      `gorm:"primaryKey" json:"id"`
	SubmissionAID *uint     `gorm:"index" json:"submissionAId,omitempty"`
	SubmissionBID *uint     `gorm:"index" json:"submissionBId,omitempty"`
	FileAID       uint      `gorm:"index" json:"fileAId"`
	FileBID       uint      `gorm:"index" json:"fileBId"`
	Jaccard       float64   `json:"jaccard"`
	Containment   float64   `json:"containment"`
	Identical     bool      `json:"identical"`
	Provider      string    `gorm:"size:64" json:"provider"`
	RawJSON       string    `gorm:"type:text" json:"-"`
	CreatedAt     time.Time `json:"createdAt"`
}

type Batch struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	ChainBatchID uint64    `gorm:"uniqueIndex;not null" json:"chainBatchId"`
	Root         string    `gorm:"size:66;not null" json:"root"`
	Count        int       `json:"count"`
	BlockNumber  uint64    `json:"blockNumber"`
	BlockTime    time.Time `json:"blockTime"`
	TxHash       string    `gorm:"size:66" json:"txHash"`
	Anchor       string    `gorm:"size:42" json:"anchor"`
	CreatedAt    time.Time `json:"createdAt"`
}

func (Batch) TableName() string { return "batches" }

type BatchManifest struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	BatchID      uint      `gorm:"uniqueIndex;not null" json:"batchId"`
	ManifestJSON string    `gorm:"type:text;not null" json:"-"`
	CreatedAt    time.Time `json:"createdAt"`
}

func (BatchManifest) TableName() string { return "batch_manifests" }

// BatchManifestEntry 把清单条目展开为可索引行，避免 proof/receipt 全表扫描并反序列化全部清单。
type BatchManifestEntry struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	BatchID      uint      `gorm:"uniqueIndex:idx_batch_submission;index:idx_bme_submission_batch,priority:2;not null" json:"batchId"`
	SubmissionID uint64    `gorm:"uniqueIndex:idx_batch_submission;index;index:idx_bme_submission_batch,priority:1;not null" json:"submissionId"`
	AssignmentID uint64    `json:"assignmentId"`
	FileName     string    `gorm:"size:255" json:"fileName"`
	FileHash     string    `gorm:"size:66" json:"fileHash"`
	Submitter    string    `gorm:"size:42" json:"submitter"`
	Timestamp    uint64    `json:"timestamp"`
	Leaf         string    `gorm:"size:66" json:"leaf"`
	ProofJSON    string    `gorm:"type:text" json:"-"`
	CreatedAt    time.Time `json:"createdAt"`
}

func (BatchManifestEntry) TableName() string { return "batch_manifest_entries" }

type AuditLog struct {
	ID         uint      `gorm:"primaryKey;index:idx_audit_logs_action_id,priority:2" json:"id"`
	ActorID    uint      `gorm:"index" json:"actorId"`
	Action     string    `gorm:"size:64;index;index:idx_audit_logs_action_id,priority:1" json:"action"`
	TargetType string    `gorm:"size:32" json:"targetType"`
	TargetID   string    `gorm:"size:64" json:"targetId"`
	DetailJSON string    `gorm:"type:text" json:"detail,omitempty"`
	IP         string    `gorm:"size:64" json:"ip,omitempty"`
	CreatedAt  time.Time `gorm:"index" json:"createdAt"`
}

type Appeal struct {
	ID           uint      `gorm:"primaryKey;index:idx_appeals_status_id,priority:2;index:idx_appeals_user_id_id,priority:2" json:"id"`
	SubmissionID uint      `gorm:"index;not null" json:"submissionId"`
	UserID       uint      `gorm:"index:idx_appeals_user_id_id,priority:1;not null" json:"userId"`
	Reason       string    `gorm:"type:text" json:"reason"`
	Status       string    `gorm:"size:16;default:pending;index:idx_appeals_status_id,priority:1" json:"status"`
	Resolution   string    `gorm:"type:text" json:"resolution,omitempty"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

type Notification struct {
	ID        uint       `gorm:"primaryKey;index:idx_notifications_user_id_id,priority:2" json:"id"`
	UserID    uint       `gorm:"index:idx_notifications_user_id_id,priority:1;index:idx_notifications_user_read,priority:1;not null" json:"userId"`
	Type      string     `gorm:"size:32" json:"type"`
	Title     string     `gorm:"size:128" json:"title"`
	Body      string     `gorm:"type:text" json:"body"`
	ReadAt    *time.Time `gorm:"index:idx_notifications_user_read,priority:2" json:"readAt,omitempty"`
	CreatedAt time.Time  `json:"createdAt"`
}

type SyncState struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Key       string    `gorm:"size:64;uniqueIndex;not null" json:"key"`
	Value     string    `gorm:"type:text" json:"value"`
	UpdatedAt time.Time `json:"updatedAt"`
}
