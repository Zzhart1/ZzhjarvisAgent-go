package rag

import (
	"hash/fnv"
	"math"
	"sort"
	"unicode"
)

const dim = 512

// HashVector 对去标点后的字符流做 3-gram，哈希到 dims 维后 L2 归一。
// 作用不是「更准」，而是兜住词形变体（最长上升子序列 / 最长上升子序），
// 以及 BM25 因为分词粒度被切碎时的失配。同义词召回不了，那要靠别名表。
func HashVector(text string, dims int) []float64 {
	v := make([]float64, dims)
	runes := filterRunes(text)
	if len(runes) == 0 {
		return v
	}
	if len(runes) < 3 {
		v[hashIdx(string(runes), dims)] = 1
	} else {
		for i := 0; i+3 <= len(runes); i++ {
			v[hashIdx(string(runes[i:i+3]), dims)]++
		}
	}
	//**L2 归一化**：向量每个元素除以向量模长
	//✅ 归一之后，余弦相似度直接等于向量点积（后面 Cosine 函数就利用这点）
	var norm float64
	for _, x := range v {
		norm += x * x
	}
	if norm > 0 {
		norm = math.Sqrt(norm)
		for i := range v {
			v[i] /= norm
		}
	}
	return v
}

// 同一个三字片段，永远落到向量同一个位置；不同片段有概率碰撞（哈希冲突）
func hashIdx(s string, dims int) int {
	h := fnv.New32a()
	h.Write([]byte(s))
	return int(h.Sum32() % uint32(dims))
}

// 清洗字符
func filterRunes(s string) []rune {
	var out []rune
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			out = append(out, unicode.ToLower(r))
		}
	}
	return out
}

// Cosine 两个已 L2 归一化的向量，点积即余弦。
/*
\(cos(\theta) = a·b\)
直接点积结果就是余弦相似度，范围 `[0,1]`
越接近 1 代表越相似；0 完全不重合。
*/
func Cosine(a, b []float64) float64 {
	var dot float64
	for i := range a {
		if i < len(b) {
			dot += a[i] * b[i]
		}
	}
	return dot
}

func (ix *Index) vectorAll(query string) []Hit {
	qv := HashVector(query, dim)
	hits := make([]Hit, 0, len(ix.Chunks))
	for i := range ix.Chunks {
		c := &ix.Chunks[i]
		s := Cosine(qv, c.vec)
		if s <= 0 {
			continue
		}
		hits = append(hits, Hit{ID: c.ID, Problem: c.Problem, Title: c.Title, Text: c.Text, Score: s, Source: "vector"})
	}
	sort.SliceStable(hits, func(a, b int) bool { return hits[a].Score > hits[b].Score })
	if len(hits) > candidateTop {
		hits = hits[:candidateTop]
	}
	return hits
}
