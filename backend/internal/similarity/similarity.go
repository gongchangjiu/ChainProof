package similarity

import (
	"bufio"
	"io"
	"math"
	"slices"
	"strings"
	"unicode"
)

const (
	shingleSize = 5
	maxRunes    = 300000
)

// Provider 抽象查重实现，便于后续替换为学校或第三方查重 API。
type Provider interface {
	Name() string
	Compare(textA, textB string) Result
}

// ReaderProvider 为可选流式查重接口，避免把数十 MB 文本文件一次性读入内存。
type ReaderProvider interface {
	Provider
	CompareReaders(rA, rB io.Reader) (Result, error)
}

type ShingleProvider struct{}

func (ShingleProvider) Name() string { return "shingle-jaccard-v1" }

func (ShingleProvider) Compare(textA, textB string) Result { return Compare(textA, textB) }

func (ShingleProvider) CompareReaders(rA, rB io.Reader) (Result, error) {
	return CompareReaders(rA, rB)
}

var DefaultProvider Provider = ShingleProvider{}

type Result struct {
	Jaccard       float64 `json:"jaccard"`
	Containment   float64 `json:"containment"`
	Identical     bool    `json:"identical"`
	CharCountA    int     `json:"charCountA"`
	CharCountB    int     `json:"charCountB"`
	ShingleCountA int     `json:"shingleCountA"`
	ShingleCountB int     `json:"shingleCountB"`
}

// shingleKey 使用带长度的定长值类型，既避免每次建集合的短字符串堆分配，又消除 len<=5 含零值的碰撞。
type shingleKey struct {
	n uint8
	r [shingleSize]rune
}

func IsTextFile(fileName, mimeType string) bool {
	if strings.HasPrefix(strings.ToLower(mimeType), "text/") {
		return true
	}
	if strings.EqualFold(mimeType, "application/json") {
		return true
	}

	lower := strings.ToLower(fileName)
	index := strings.LastIndex(lower, ".")
	if index < 0 {
		return false
	}

	switch lower[index+1:] {
	case "txt", "md", "markdown", "csv", "json", "js", "jsx", "ts", "tsx", "py", "java",
		"c", "cpp", "h", "hpp", "html", "css", "scss", "sol", "sql", "xml", "yml", "yaml",
		"log", "tex":
		return true
	default:
		return false
	}
}

func isIgnoredRune(r rune) bool {
	return unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r)
}

func normalizeString(text string) ([]rune, bool) {
	capHint := len(text)
	if capHint > maxRunes {
		capHint = maxRunes
	}
	result := make([]rune, 0, capHint)
	for _, r := range text {
		r = unicode.ToLower(r)
		if isIgnoredRune(r) {
			continue
		}
		if len(result) >= maxRunes {
			return result, true
		}
		result = append(result, r)
	}
	return result, false
}

func normalizeReader(r io.Reader) ([]rune, bool, error) {
	br := bufio.NewReaderSize(r, 32*1024)
	result := make([]rune, 0, 1024)
	for {
		ch, _, err := br.ReadRune()
		if err != nil {
			if err == io.EOF {
				return result, false, nil
			}
			return nil, false, err
		}
		ch = unicode.ToLower(ch)
		if isIgnoredRune(ch) {
			continue
		}
		if len(result) >= maxRunes {
			return result, true, nil
		}
		result = append(result, ch)
	}
}

func shingles(runes []rune) map[shingleKey]struct{} {
	if len(runes) == 0 {
		return make(map[shingleKey]struct{})
	}
	if len(runes) <= shingleSize {
		set := make(map[shingleKey]struct{}, 1)
		var key shingleKey
		key.n = uint8(len(runes))
		copy(key.r[:], runes)
		set[key] = struct{}{}
		return set
	}

	count := len(runes) - shingleSize + 1
	initCap := count
	if initCap > 16384 {
		initCap = 16384
	}
	set := make(map[shingleKey]struct{}, initCap)
	var key shingleKey
	key.n = shingleSize
	for i := 0; i < count; i++ {
		key.r = [shingleSize]rune{runes[i], runes[i+1], runes[i+2], runes[i+3], runes[i+4]}
		set[key] = struct{}{}
	}
	return set
}

func compareNormalized(normalizedA []rune, truncatedA bool, normalizedB []rune, truncatedB bool) Result {
	setA := shingles(normalizedA)
	setB := shingles(normalizedB)

	intersection := 0
	small, large := setA, setB
	if len(setB) < len(setA) {
		small, large = setB, setA
	}
	for item := range small {
		if _, ok := large[item]; ok {
			intersection++
		}
	}

	union := len(setA) + len(setB) - intersection
	jaccard := 0.0
	if union > 0 {
		jaccard = float64(intersection) / float64(union)
	}

	minSize := len(setA)
	if len(setB) < minSize {
		minSize = len(setB)
	}
	containment := 0.0
	if minSize > 0 {
		containment = float64(intersection) / float64(minSize)
	}

	return Result{
		Jaccard:       roundPercent(jaccard),
		Containment:   roundPercent(containment),
		Identical:     !truncatedA && !truncatedB && len(normalizedA) > 0 && slices.Equal(normalizedA, normalizedB),
		CharCountA:    len(normalizedA),
		CharCountB:    len(normalizedB),
		ShingleCountA: len(setA),
		ShingleCountB: len(setB),
	}
}

func Compare(textA, textB string) Result {
	normalizedA, truncatedA := normalizeString(textA)
	normalizedB, truncatedB := normalizeString(textB)
	return compareNormalized(normalizedA, truncatedA, normalizedB, truncatedB)
}

func CompareReaders(rA, rB io.Reader) (Result, error) {
	normalizedA, truncatedA, err := normalizeReader(rA)
	if err != nil {
		return Result{}, err
	}
	normalizedB, truncatedB, err := normalizeReader(rB)
	if err != nil {
		return Result{}, err
	}
	return compareNormalized(normalizedA, truncatedA, normalizedB, truncatedB), nil
}

func roundPercent(value float64) float64 {
	return math.Round(value*1000) / 10
}
