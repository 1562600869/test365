package tfidf

import (
	"math"
	"runtime"
	"sort"
	"strings"
	"sync"
	"unicode"
)

type SparseVector map[string]float64

type IndexedParagraph struct {
	ParagraphID int64
	DocumentID  int64
	Content     string
	TF          SparseVector
	TFIDF       SparseVector
	WordCount   int
}

type VectorIndex struct {
	mu         sync.RWMutex
	paragraphs []IndexedParagraph
	idf        map[string]float64
	vocabSize  int
	docCount   int
}

func NewVectorIndex() *VectorIndex {
	return &VectorIndex{
		paragraphs: make([]IndexedParagraph, 0),
		idf:        make(map[string]float64),
	}
}

func tokenize(text string) []string {
	text = strings.ToLower(text)
	var tokens []string
	var current strings.Builder

	for _, r := range text {
		if isASCII(r) && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_') {
			current.WriteRune(r)
		} else {
			if current.Len() > 0 {
				token := current.String()
				if len(token) > 1 {
					tokens = append(tokens, token)
				}
				current.Reset()
			}
			if isChinese(r) {
				tokens = append(tokens, string(r))
			}
		}
	}
	if current.Len() > 0 {
		token := current.String()
		if len(token) > 1 {
			tokens = append(tokens, token)
		}
	}

	if len(tokens) > 2 {
		var ngrams []string
		for i := 0; i < len(tokens); i++ {
			ngrams = append(ngrams, tokens[i])
			if i < len(tokens)-1 {
				if isChineseRune(tokens[i]) && isChineseRune(tokens[i+1]) {
					ngrams = append(ngrams, tokens[i]+tokens[i+1])
				}
			}
		}
		return ngrams
	}

	return tokens
}

func isASCII(r rune) bool {
	return r < 128
}

func isChinese(r rune) bool {
	return r >= 0x4e00 && r <= 0x9fff
}

func isChineseRune(s string) bool {
	for _, r := range s {
		return isChinese(r)
	}
	return false
}

func (vi *VectorIndex) AddParagraph(paraID, docID int64, content string) {
	vi.mu.Lock()
	defer vi.mu.Unlock()

	tokens := tokenize(content)
	wordCount := len(tokens)
	if wordCount == 0 {
		wordCount = 1
	}

	tf := make(map[string]float64)
	for _, token := range tokens {
		tf[token]++
	}
	for word := range tf {
		tf[word] = tf[word] / float64(wordCount)
	}

	vi.paragraphs = append(vi.paragraphs, IndexedParagraph{
		ParagraphID: paraID,
		DocumentID:  docID,
		Content:     content,
		TF:          tf,
		TFIDF:       make(SparseVector),
		WordCount:   wordCount,
	})
	vi.docCount = len(vi.paragraphs)
	vi.recomputeIDFAndVectors()
}

func (vi *VectorIndex) recomputeIDFAndVectors() {
	docFreq := make(map[string]int)

	for _, para := range vi.paragraphs {
		seen := make(map[string]bool)
		for word := range para.TF {
			if !seen[word] {
				docFreq[word]++
				seen[word] = true
			}
		}
	}

	N := float64(len(vi.paragraphs))
	idf := make(map[string]float64)
	for word, df := range docFreq {
		idf[word] = math.Log((N + 1) / (float64(df) + 1))
	}

	vi.idf = idf
	vi.vocabSize = len(idf)

	for i := range vi.paragraphs {
		tfidf := make(SparseVector)
		for word, freq := range vi.paragraphs[i].TF {
			if idfVal, ok := idf[word]; ok {
				tfidf[word] = freq * idfVal
			}
		}
		vi.paragraphs[i].TFIDF = tfidf
	}
}

func cosineSimilarity(a, b SparseVector) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}

	var dotProduct float64
	var normA float64
	var normB float64

	for word, valA := range a {
		normA += valA * valA
		if valB, ok := b[word]; ok {
			dotProduct += valA * valB
		}
	}
	for _, valB := range b {
		normB += valB * valB
	}

	normA = math.Sqrt(normA)
	normB = math.Sqrt(normB)

	if normA == 0 || normB == 0 {
		return 0
	}
	return dotProduct / (normA * normB)
}

type SearchResult struct {
	ParagraphID int64   `json:"paragraph_id"`
	DocumentID  int64   `json:"document_id"`
	Content     string  `json:"content"`
	Score       float64 `json:"score"`
}

type scoredResult struct {
	idx   int
	score float64
}

func (vi *VectorIndex) Search(query string, topK int) []SearchResult {
	vi.mu.RLock()
	defer vi.mu.RUnlock()

	queryTokens := tokenize(query)
	if len(queryTokens) == 0 {
		return nil
	}

	queryTF := make(map[string]float64)
	for _, token := range queryTokens {
		queryTF[token]++
	}
	for word := range queryTF {
		queryTF[word] = queryTF[word] / float64(len(queryTokens))
	}

	queryVec := make(SparseVector)
	for word, freq := range queryTF {
		if idfVal, ok := vi.idf[word]; ok {
			queryVec[word] = freq * idfVal
		}
	}

	if len(vi.paragraphs) == 0 {
		return nil
	}

	numWorkers := runtime.NumCPU()
	if numWorkers <= 0 {
		numWorkers = 1
	}
	if numWorkers > len(vi.paragraphs) {
		numWorkers = len(vi.paragraphs)
	}

	batchSize := len(vi.paragraphs) / numWorkers
	results := make(chan []scoredResult, numWorkers)

	for w := 0; w < numWorkers; w++ {
		start := w * batchSize
		end := start + batchSize
		if w == numWorkers-1 {
			end = len(vi.paragraphs)
		}

		go func(start, end int) {
			var localResults []scoredResult
			for i := start; i < end; i++ {
				sim := cosineSimilarity(queryVec, vi.paragraphs[i].TFIDF)
				if sim > 0 {
					localResults = append(localResults, scoredResult{idx: i, score: sim})
				}
			}
			results <- localResults
		}(start, end)
	}

	var allResults []scoredResult
	for w := 0; w < numWorkers; w++ {
		local := <-results
		allResults = append(allResults, local...)
	}
	close(results)

	sort.Slice(allResults, func(i, j int) bool {
		return allResults[i].score > allResults[j].score
	})

	if topK > len(allResults) {
		topK = len(allResults)
	}

	var topResults []SearchResult
	for i := 0; i < topK; i++ {
		r := allResults[i]
		para := vi.paragraphs[r.idx]
		topResults = append(topResults, SearchResult{
			ParagraphID: para.ParagraphID,
			DocumentID:  para.DocumentID,
			Content:     para.Content,
			Score:       r.score,
		})
	}
	return topResults
}

func (vi *VectorIndex) RemoveByDocument(docID int64) {
	vi.mu.Lock()
	defer vi.mu.Unlock()

	var remaining []IndexedParagraph
	for _, p := range vi.paragraphs {
		if p.DocumentID != docID {
			remaining = append(remaining, p)
		}
	}
	vi.paragraphs = remaining
	vi.docCount = len(remaining)
	vi.recomputeIDFAndVectors()
}

func (vi *VectorIndex) RemoveByParagraph(paraID int64) {
	vi.mu.Lock()
	defer vi.mu.Unlock()

	var remaining []IndexedParagraph
	for _, p := range vi.paragraphs {
		if p.ParagraphID != paraID {
			remaining = append(remaining, p)
		}
	}
	vi.paragraphs = remaining
	vi.docCount = len(remaining)
	vi.recomputeIDFAndVectors()
}

func (vi *VectorIndex) Size() int {
	vi.mu.RLock()
	defer vi.mu.RUnlock()
	return len(vi.paragraphs)
}

func (vi *VectorIndex) VocabSize() int {
	vi.mu.RLock()
	defer vi.mu.RUnlock()
	return vi.vocabSize
}

func (vi *VectorIndex) GetParagraph(paraID int64) *IndexedParagraph {
	vi.mu.RLock()
	defer vi.mu.RUnlock()

	for _, p := range vi.paragraphs {
		if p.ParagraphID == paraID {
			return &p
		}
	}
	return nil
}

func (vi *VectorIndex) RecomputeAll() {
	vi.mu.Lock()
	defer vi.mu.Unlock()
	vi.recomputeIDFAndVectors()
}
