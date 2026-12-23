package similarity

import (
	"strings"
	"testing"
)

func TestCompareIdentical(t *testing.T) {
	text := "区块链存证系统将文件哈希与区块时间绑定，任何第三方都可以验证。"
	result := Compare(text, text)
	if !result.Identical || result.Jaccard != 100 || result.Containment != 100 {
		t.Fatalf("unexpected result: %+v", result)
	}
}

func TestComparePartial(t *testing.T) {
	textA := "区块链存证系统将文件哈希与区块时间绑定，任何第三方都可以验证提交记录。"
	textB := "区块链存证系统将文件哈希与时间绑定，第三方可以验证提交记录是否被修改。"
	result := Compare(textA, textB)
	if result.Jaccard <= 0 || result.Jaccard >= 100 {
		t.Fatalf("expected partial similarity, got %+v", result)
	}
	if result.CharCountA == 0 || result.CharCountB == 0 {
		t.Fatalf("expected non-empty character counts, got %+v", result)
	}
}

func TestCompareDifferent(t *testing.T) {
	result := Compare("区块链存证", "天气预报明天有雨")
	if result.Jaccard != 0 {
		t.Fatalf("expected zero similarity, got %+v", result)
	}
}

func TestCompareReadersEquivalenceAndShortNullBoundary(t *testing.T) {
	cases := [][2]string{
		{"abc", "abc\x00"},
		{"a", "a\x00\x00"},
		{"Hello, World! 123", "hello world 123"},
		{"区块链存证系统将文件哈希与区块时间绑定", "区块链存证系统将文件哈希与时间绑定"},
	}
	for _, tc := range cases {
		resStr := Compare(tc[0], tc[1])
		resRdr, err := CompareReaders(strings.NewReader(tc[0]), strings.NewReader(tc[1]))
		if err != nil {
			t.Fatalf("CompareReaders failed: %v", err)
		}
		if resStr != resRdr {
			t.Fatalf("mismatch for %q vs %q: str=%+v rdr=%+v", tc[0], tc[1], resStr, resRdr)
		}
	}

	// 短文本含 \x00 不应与不含 \x00 发生补零碰撞
	if res := Compare("abc", "abc\x00"); res.Jaccard != 0 || res.Identical {
		t.Fatalf("expected no zero-pad collision between 'abc' and 'abc\\x00', got %+v", res)
	}
}

func TestCompareTruncatedNotIdentical(t *testing.T) {
	prefix := strings.Repeat("a", maxRunes)
	textA := prefix + "x"
	textB := prefix + "y"
	res := Compare(textA, textB)
	if res.Identical {
		t.Fatalf("truncated inputs with different tails must not be marked Identical: %+v", res)
	}
	resRdr, err := CompareReaders(strings.NewReader(textA), strings.NewReader(textB))
	if err != nil {
		t.Fatal(err)
	}
	if resRdr.Identical || resRdr != res {
		t.Fatalf("CompareReaders truncated mismatch: str=%+v rdr=%+v", res, resRdr)
	}
}

func TestIsTextFile(t *testing.T) {
	if !IsTextFile("notes.md", "") {
		t.Fatal("md should be text")
	}
	if !IsTextFile("data.bin", "text/plain") {
		t.Fatal("text/plain should be text")
	}
	if IsTextFile("paper.pdf", "application/pdf") {
		t.Fatal("pdf should not be text in demo")
	}
}
