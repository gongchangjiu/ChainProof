package model

type HandoverVersion struct {
	ID               uint64 `gorm:"primaryKey"`
	Scope            string `gorm:"uniqueIndex:handover_scope_version;not null"`
	Number           uint64 `gorm:"uniqueIndex:handover_scope_version;not null"`
	WorkID           string `gorm:"not null"`
	Title            string
	ChangeNote       string
	ParentCommitment string
	PDFSHA256        string
	MetadataHash     string
	PDF              []byte `gorm:"not null"`
	SenderSignature  []byte
	ReceiptSignature []byte
	Commitment       string
	Leaf             string
}

type HandoverBatch struct {
	ID         uint64 `gorm:"primaryKey"`
	Scope      string `gorm:"uniqueIndex;not null"`
	VersionOne uint64
	VersionTwo uint64
	Root       string
	TxHash     string `gorm:"not null;default:''"`
	Evidence   string
}
