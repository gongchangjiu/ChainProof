package similarity

import "testing"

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
