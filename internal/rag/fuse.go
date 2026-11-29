package rag

import "sort"

// Fuse 用 RRF 融合两路：score = Σ 1/(k + rank)，k=60。
// 只用名次不用分数，因为 BM25 无上界、余弦 0~1，量纲不同，直接加权必须先归一化。
func Fuse(bm25, vec []Hit, topK int) []Hit {
	const rrfK = 60
	score := map[string]float64{}
	keep := map[string]Hit{}

	for rank, h := range bm25 {
		score[h.ID] += 1.0 / float64(rrfK+rank+1)
		keep[h.ID] = h
	}
	for rank, h := range vec {
		score[h.ID] += 1.0 / float64(rrfK+rank+1)
		keep[h.ID] = h
	}

	out := make([]Hit, 0, len(score))
	for id, s := range score {
		h := keep[id]
		h.Score = s
		h.Source = "fused"
		out = append(out, h)
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Score > out[b].Score })
	if len(out) > topK {
		out = out[:topK]
	}
	return out
}
