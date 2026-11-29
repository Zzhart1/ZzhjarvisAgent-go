package rag

import (
	"math"
	"sort"
)

const candidateTop = 20

func (ix *Index) bm25All(q []string) []Hit {
	if len(q) == 0 {
		return nil
	}
	hits := make([]Hit, 0, len(ix.Chunks))
	for i := range ix.Chunks {
		c := &ix.Chunks[i]
		s := Score(q, c.TF, c.DocLen, ix.DF, ix.N, ix.AvgLen)
		if s <= 0 {
			continue
		}
		hits = append(hits, Hit{ID: c.ID, Problem: c.Problem, Title: c.Title, Text: c.Text, Score: s, Source: "bm25"})
	}
	sort.SliceStable(hits, func(a, b int) bool { return hits[a].Score > hits[b].Score })
	if len(hits) > candidateTop {
		hits = hits[:candidateTop]
	}
	return hits
}

// Score 是单块 BM25。k1 控制词频饱和，b 控制长度惩罚（1=完全按长度惩罚）。
func Score(q []string, tf map[string]int, docLen int, df map[string]int, n int, avgLen float64) float64 {
	const k1, b = 1.2, 0.75
	if avgLen <= 0 {
		avgLen = 1
	}
	var s float64
	for _, term := range q {
		f := float64(tf[term])
		if f == 0 {
			continue
		}
		// 加 1 是为了 df ≥ n 时 IDF 不为负：log(1 + x) 恒正。
		idf := math.Log(1 + (float64(n)-float64(df[term])+0.5)/(float64(df[term])+0.5))
		s += idf * f * (k1 + 1) / (f + k1*(1-b+b*float64(docLen)/avgLen))
	}
	return s
}
