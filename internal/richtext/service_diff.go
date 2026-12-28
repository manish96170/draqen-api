package richtext

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
)

const (
	maxDiffBlocks = 5000
	maxDiffSteps  = 4_000_000
)

type diffBlock struct {
	sum  [sha256.Size]byte
	json []byte
}

func diffBlocks(d Doc) ([]diffBlock, error) {
	root, err := loadDoc(d)
	if root == nil || err != nil {
		return nil, err
	}
	kids := kidsOf(root)
	if len(kids) > maxDiffBlocks {
		return nil, ErrDiffTooLarge
	}
	out := make([]diffBlock, len(kids))
	for i, k := range kids {
		var b bytes.Buffer
		encode(&b, k)
		out[i] = diffBlock{sha256.Sum256(b.Bytes()), b.Bytes()}
	}
	return out, nil
}

// Diff compares the top-level blocks of a and b. Rows are equal, insert, delete or replace, in document order; a run of
// deleted blocks followed by inserted ones is paired into replace rows. The comparison hashes the canonical JSON of every
// block (so attributes of mentions and embeds count) and runs an LCS under a fixed block and step budget: ErrDiffTooLarge
// is returned beyond it. No clock and no randomness: equal input gives equal output.
func Diff(a, b Doc) (BlockDiff, error) {
	ab, err := diffBlocks(a)
	if err != nil {
		return BlockDiff{}, err
	}
	bb, err := diffBlocks(b)
	if err != nil {
		return BlockDiff{}, err
	}
	pairs, err := lcsPairs(ab, bb)
	if err != nil {
		return BlockDiff{}, err
	}
	return buildDiff(ab, bb, pairs), nil
}

// lcsPairs returns the matched index pairs of a longest common subsequence. Common prefix and suffix are trimmed first; the
// middle uses the classic table, whose size is bounded by the step budget.
func lcsPairs(a, b []diffBlock) ([][2]int, error) {
	lo := 0
	for lo < len(a) && lo < len(b) && a[lo].sum == b[lo].sum {
		lo++
	}
	ea, eb := len(a), len(b)
	for ea > lo && eb > lo && a[ea-1].sum == b[eb-1].sum {
		ea--
		eb--
	}
	n, m := ea-lo, eb-lo
	if n*m > maxDiffSteps {
		return nil, ErrDiffTooLarge
	}
	var pairs [][2]int
	for i := 0; i < lo; i++ {
		pairs = append(pairs, [2]int{i, i})
	}
	if n > 0 && m > 0 {
		pairs = append(pairs, lcsMiddle(a[lo:ea], b[lo:eb], lo)...)
	}
	for i := 0; i < len(a)-ea; i++ {
		pairs = append(pairs, [2]int{ea + i, eb + i})
	}
	return pairs, nil
}

func lcsMiddle(a, b []diffBlock, off int) [][2]int {
	n, m := len(a), len(b)
	t := make([][]int32, n+1)
	for i := range t {
		t[i] = make([]int32, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			switch {
			case a[i].sum == b[j].sum:
				t[i][j] = t[i+1][j+1] + 1
			case t[i+1][j] >= t[i][j+1]:
				t[i][j] = t[i+1][j]
			default:
				t[i][j] = t[i][j+1]
			}
		}
	}
	var out [][2]int
	for i, j := 0, 0; i < n && j < m; {
		switch {
		case a[i].sum == b[j].sum:
			out = append(out, [2]int{off + i, off + j})
			i++
			j++
		case t[i+1][j] >= t[i][j+1]:
			i++
		default:
			j++
		}
	}
	return out
}

func raw(b diffBlock) json.RawMessage { return json.RawMessage(b.json) }

func buildDiff(a, b []diffBlock, pairs [][2]int) BlockDiff {
	var d BlockDiff
	d.Blocks = []BlockOp{}
	i, j := 0, 0
	flush := func(ia, ib int) {
		for i < ia || j < ib {
			switch {
			case i < ia && j < ib:
				d.Blocks = append(d.Blocks, BlockOp{"replace", i, j, raw(a[i]), raw(b[j])})
				d.Stats.Changed++
				i++
				j++
			case i < ia:
				d.Blocks = append(d.Blocks, BlockOp{Op: "delete", AIndex: i, BIndex: -1, NodeA: raw(a[i])})
				d.Stats.Removed++
				i++
			default:
				d.Blocks = append(d.Blocks, BlockOp{Op: "insert", AIndex: -1, BIndex: j, NodeB: raw(b[j])})
				d.Stats.Added++
				j++
			}
		}
	}
	for _, p := range pairs {
		flush(p[0], p[1])
		d.Blocks = append(d.Blocks, BlockOp{Op: "equal", AIndex: i, BIndex: j, NodeA: raw(a[i]), NodeB: raw(b[j])})
		i++
		j++
	}
	flush(len(a), len(b))
	return d
}
