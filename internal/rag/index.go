package rag

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// IndexedChunk 是落盘的一块。vec 不导出，所以不写进 JSON。
type IndexedChunk struct {
	ID      string         `json:"id"`
	Problem string         `json:"problem"`
	Title   string         `json:"title"`
	Text    string         `json:"text"`
	DocLen  int            `json:"doc_len"`
	TF      map[string]int `json:"tf"`
	vec     []float64      //`vec` 小写，**不导出，没有 json tag**
}

// Index：全局索引库，就是我们存到 index.json 的主体
type Index struct {
	Version int            `json:"version"` // 版本，以后改索引结构用来兼容
	Chunks  []IndexedChunk `json:"chunks"`  // 全部文本块
	DF      map[string]int `json:"df"`      // 全局：每个词出现在多少个chunk里（文档频率，BM25 IDF计算）
	N       int            `json:"n"`       // chunk总数量
	AvgLen  float64        `json:"avg_len"` // 所有chunk平均token长度，BM25长度惩罚用
}

// Hit：召回结果，两路检索（bm25 / vector）统一返回这个结构，带Source标记来源
type Hit struct {
	ID      string  `json:"id"`
	Problem string  `json:"problem"`
	Title   string  `json:"title"`
	Text    string  `json:"text"`
	Score   float64 `json:"score"`
	Source  string  `json:"source"` //"bm25"或者"vecor"
}

// Build 扫描 dir 下所有 *.txt 题面，切块建索引。文件名（去 .txt）当作题号。
func Build(dir string, maxChunk int) (*Index, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.txt")) //拿到目录下全部 txt 文件；
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no .txt found in %s", dir)
	}
	sort.Strings(files)

	ix := &Index{Version: 1, DF: map[string]int{}}
	totalLen := 0
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		problem := strings.TrimSuffix(filepath.Base(f), ".txt")
		for _, c := range Split(problem, string(raw), maxChunk) {
			toks := Tokenize(c.Text)
			tf := map[string]int{}
			for _, t := range toks {
				tf[t]++
			}
			for term := range tf {
				ix.DF[term]++ // df 是「含该词的块数」，不是词频
			}
			ix.Chunks = append(ix.Chunks, IndexedChunk{
				ID: c.ID, Problem: c.Problem, Title: c.Title, Text: c.Text,
				DocLen: len(toks), TF: tf,
			})
			totalLen += len(toks)
		}
	}
	ix.N = len(ix.Chunks)
	if ix.N > 0 {
		ix.AvgLen = float64(totalLen) / float64(ix.N)
	}
	ix.rebuildVectors()
	return ix, nil
}

// rebuildVectors 从文本重建向量。512 维 × N 块写进 JSON 会让文件膨胀十倍，
// 而几百块重建只要几十毫秒，所以只存文本。
func (ix *Index) rebuildVectors() {
	for i := range ix.Chunks {
		ix.Chunks[i].vec = HashVector(ix.Chunks[i].Text, dim)
	}
}

// Save 写 index.json。
func (ix *Index) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.Marshal(ix)
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o644)
}

// Load 读 index.json 并重建向量。
func Load(path string) (*Index, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	ix := &Index{}
	if err := json.Unmarshal(raw, ix); err != nil {
		return nil, err
	}
	ix.rebuildVectors()
	return ix, nil
}

// Search 双路召回 → RRF 融合 → 取 topK。
func (ix *Index) Search(query string, topK int) []Hit {
	if ix == nil || ix.N == 0 {
		return nil
	}
	if topK <= 0 {
		topK = 3
	}
	q := Tokenize(query)
	return Fuse(ix.bm25All(q), ix.vectorAll(query), topK)
}
