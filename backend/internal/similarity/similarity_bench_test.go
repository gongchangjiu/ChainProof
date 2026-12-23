package similarity

import (
	"strings"
	"testing"
)

func buildLargeSampleText(byteLen int, variant byte) string {
	var b strings.Builder
	b.Grow(byteLen + 64)
	chunk := "ChainProof 区块链存证平台将文件哈希与区块时间戳绑定，用于学术成果与实验记录优先权存证。"
	if variant != 0 {
		chunk = "ChainProof 区块链存证系统将文件摘要与区块时间戳绑定，用于学术论文与实验数据优先权证明。"
	}
	for b.Len() < byteLen {
		b.WriteString(chunk)
		b.WriteByte('\n')
	}
	return b.String()
}

func BenchmarkCompareLarge10MB(b *testing.B) {
	textA := buildLargeSampleText(10<<20, 0)
	textB := buildLargeSampleText(10<<20, 1)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res := Compare(textA, textB)
		if res.CharCountA == 0 {
			b.Fatal("empty normalized result")
		}
	}
}

func BenchmarkCompareReadersLarge10MB(b *testing.B) {
	textA := buildLargeSampleText(10<<20, 0)
	textB := buildLargeSampleText(10<<20, 1)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := CompareReaders(strings.NewReader(textA), strings.NewReader(textB))
		if err != nil || res.CharCountA == 0 {
			b.Fatalf("CompareReaders failed: %v", err)
		}
	}
}
