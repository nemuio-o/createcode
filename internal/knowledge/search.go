package knowledge

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
)

const (
	bm25K1 = 1.2
	bm25B  = 0.75
	// headingWeight makes heading terms count more than body terms.
	headingWeight = 2
	snippetRunes  = 240
	snippetBefore = 80
)

// LocalSearcher ranks chunks with a BM25 score over a local index.
type LocalSearcher struct {
	Index *Index
}

func (*LocalSearcher) Name() string { return "local" }

// Search implements Searcher.
func (s *LocalSearcher) Search(ctx context.Context, query string, limit int) ([]Result, error) {
	if s.Index == nil {
		return nil, fmt.Errorf("knowledge: no index loaded")
	}
	terms := uniqueTokens(query)
	if len(terms) == 0 {
		return nil, fmt.Errorf("knowledge: query has no searchable terms")
	}
	if limit <= 0 {
		limit = DefaultLimit
	}
	if limit > MaxLimit {
		limit = MaxLimit
	}

	type doc struct {
		chunk    Chunk
		tf       map[string]int
		length   int
		position int
	}
	docs := make([]doc, 0, len(s.Index.Chunks))
	df := make(map[string]int, len(terms))
	totalLen := 0
	for i, chunk := range s.Index.Chunks {
		if i%512 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		body := tokenize(chunk.Text)
		heading := tokenize(chunk.Heading)
		tf := make(map[string]int, len(body)+len(heading))
		for _, tok := range body {
			tf[tok]++
		}
		for _, tok := range heading {
			tf[tok] += headingWeight
		}
		length := len(body) + len(heading)*headingWeight
		docs = append(docs, doc{chunk: chunk, tf: tf, length: length, position: i})
		totalLen += length
		for _, term := range terms {
			if tf[term] > 0 {
				df[term]++
			}
		}
	}
	if len(docs) == 0 {
		return nil, nil
	}
	avgdl := float64(totalLen) / float64(len(docs))
	if avgdl == 0 {
		avgdl = 1
	}

	idf := make(map[string]float64, len(terms))
	for _, term := range terms {
		n := df[term]
		idf[term] = math.Log(1 + (float64(len(docs))-float64(n)+0.5)/(float64(n)+0.5))
	}

	type scored struct {
		result   Result
		position int
	}
	ranked := make([]scored, 0, len(docs))
	for _, d := range docs {
		score := 0.0
		for _, term := range terms {
			f := d.tf[term]
			if f == 0 {
				continue
			}
			denom := float64(f) + bm25K1*(1-bm25B+bm25B*float64(d.length)/avgdl)
			score += idf[term] * (float64(f) * (bm25K1 + 1)) / denom
		}
		if score <= 0 {
			continue
		}
		ranked = append(ranked, scored{
			position: d.position,
			result: Result{
				Path:      d.chunk.Path,
				StartLine: d.chunk.StartLine,
				Heading:   d.chunk.Heading,
				Snippet:   makeSnippet(d.chunk.Text, terms),
				Score:     score,
			},
		})
	}

	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].result.Score != ranked[j].result.Score {
			return ranked[i].result.Score > ranked[j].result.Score
		}
		if ranked[i].result.Path != ranked[j].result.Path {
			return ranked[i].result.Path < ranked[j].result.Path
		}
		if ranked[i].result.StartLine != ranked[j].result.StartLine {
			return ranked[i].result.StartLine < ranked[j].result.StartLine
		}
		return ranked[i].position < ranked[j].position
	})
	if len(ranked) > limit {
		ranked = ranked[:limit]
	}
	results := make([]Result, len(ranked))
	for i, r := range ranked {
		results[i] = r.result
	}
	return results, nil
}

// makeSnippet flattens a chunk and centres it on the first query term.
func makeSnippet(text string, terms []string) string {
	flat := strings.Join(strings.Fields(text), " ")
	if flat == "" {
		return ""
	}
	lower := strings.ToLower(flat)
	start := 0
	found := false
	for _, term := range terms {
		if term == "" {
			continue
		}
		if idx := strings.Index(lower, term); idx >= 0 {
			start = len([]rune(flat[:idx]))
			found = true
			break
		}
	}
	runes := []rune(flat)
	if !found {
		start = 0
	}
	start -= snippetBefore
	if start < 0 {
		start = 0
	}
	end := start + snippetRunes
	if end > len(runes) {
		end = len(runes)
	}
	return string(runes[start:end])
}
