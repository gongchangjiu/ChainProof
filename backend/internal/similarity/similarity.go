package similarity

import (
	"math"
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

type ShingleProvider struct{}

func (ShingleProvider) Name() string { return "shingle-jaccard-v1" }

func (ShingleProvider) Compare(textA, textB string) Result { return Compare(textA, textB) }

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

func normalize(text string) []rune {
	result := make([]rune, 0, len(text))
	for _, r := range []rune(strings.ToLower(text)) {
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) {
			continue
		}
		result = append(result, r)
		if len(result) >= maxRunes {
			break
		}
	}
	return result
}

func shingles(runes []rune) map[string]struct{} {
	set := make(map[string]struct{})
	if len(runes) == 0 {
		return set
	}
	if len(runes) <= shingleSize {
		set[string(runes)] = struct{}{}
		return set
	}
	for i := 0; i <= len(runes)-shingleSize; i++ {
		set[string(runes[i:i+shingleSize])] = struct{}{}
	}
	return set
}

func Compare(textA, textB string) Result {
	normalizedA := normalize(textA)
	normalizedB := normalize(textB)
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
		Identical:     string(normalizedA) == string(normalizedB) && len(normalizedA) > 0,
		CharCountA:    len(normalizedA),
		CharCountB:    len(normalizedB),
		ShingleCountA: len(setA),
		ShingleCountB: len(setB),
	}
}

func roundPercent(value float64) float64 {
	return math.Round(value*1000) / 10
}
