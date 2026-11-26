package slicemap

import (
	"maps"
	"slices"
	"testing"
)

// ---- スライス ----

// TestDoubleAll はスライスを値渡ししても背後の配列は共有されるため、要素の変更が呼び出し元に見えることを確認する。
func TestDoubleAll(t *testing.T) {
	s := []int{1, 2, 3}
	DoubleAll(s)
	if want := []int{2, 4, 6}; !slices.Equal(s, want) {
		t.Errorf("after DoubleAll, s = %v, want %v", s, want)
	}
}

// TestDoubleAllByRangeValue はrangeの値変数が要素のコピーであり、変更しても元の要素は変わらないことを確認する。
func TestDoubleAllByRangeValue(t *testing.T) {
	s := []int{1, 2, 3}
	DoubleAllByRangeValue(s)
	if want := []int{1, 2, 3}; !slices.Equal(s, want) {
		t.Errorf("after DoubleAllByRangeValue, s = %v, want %v", s, want)
	}
}

// TestAppendNoReturn はappendの結果を返さないと呼び出し元のlenは変わらないが、
// capに余裕がある場合は背後の配列には書き込まれていることを確認する。
func TestAppendNoReturn(t *testing.T) {
	s := make([]int, 2, 4)
	AppendNoReturn(s, 99)
	if len(s) != 2 {
		t.Errorf("len(s) = %d, want 2", len(s))
	}
	if got := s[:3][2]; got != 99 {
		t.Errorf("s[:3][2] = %d, want 99 (written to shared backing array)", got)
	}
}

// TestAppendReturn はappendの結果を受け取れば要素が追加されることを確認する。
func TestAppendReturn(t *testing.T) {
	var s []int
	s = AppendReturn(s, 1)
	s = AppendReturn(s, 2)
	if want := []int{1, 2}; !slices.Equal(s, want) {
		t.Errorf("s = %v, want %v", s, want)
	}
}

// TestAppendReallocation はcapを超えるappendで新しい配列が確保され、以後は元のスライスと共有されなくなることを確認する。
func TestAppendReallocation(t *testing.T) {
	a := make([]int, 3) // len 3, cap 3
	b := append(a, 4)   // capが足りないので新しい配列が確保される
	b[0] = 100
	if a[0] != 0 {
		t.Errorf("a[0] = %d, want 0 (b should have a new backing array)", a[0])
	}

	c := make([]int, 3, 10)
	d := append(c, 4) // capに余裕があるので同じ配列を共有する
	d[0] = 100
	if c[0] != 100 {
		t.Errorf("c[0] = %d, want 100 (d should share the backing array)", c[0])
	}
}

// TestClone はCloneの結果が元のスライスと配列を共有しないこと、nilはnilのまま返ることを確認する。
func TestClone(t *testing.T) {
	s := []int{1, 2, 3}
	c := Clone(s)
	c[0] = 100
	if s[0] != 1 {
		t.Errorf("modifying clone affected original: s[0] = %d, want 1", s[0])
	}
	if Clone(nil) != nil {
		t.Errorf("Clone(nil) should return nil")
	}
}

// TestHead は3インデックスのスライス式でcapを制限すると、appendしても元のスライスを壊さないことを確認する。
func TestHead(t *testing.T) {
	s := []int{1, 2, 3, 4}

	// 比較: 2インデックスのスライス式ではcapが残るため、appendが元のスライスを上書きする
	naive := s[:2]
	_ = append(naive, 99)
	if s[2] != 99 {
		t.Fatalf("s[2] = %d, want 99 (naive append overwrites original)", s[2])
	}

	s = []int{1, 2, 3, 4}
	h := Head(s, 2)
	if cap(h) != 2 {
		t.Errorf("cap(Head(s, 2)) = %d, want 2", cap(h))
	}
	h = append(h, 99)
	if s[2] != 3 {
		t.Errorf("after append to Head, s[2] = %d, want 3", s[2])
	}
	if want := []int{1, 2, 99}; !slices.Equal(h, want) {
		t.Errorf("h = %v, want %v", h, want)
	}
}

// TestFilter はFilterが条件を満たす要素だけを残し、元のスライスの配列を再利用することを確認する。
func TestFilter(t *testing.T) {
	s := []int{1, 2, 3, 4, 5, 6}
	got := Filter(s, func(v int) bool { return v%2 == 0 })
	if want := []int{2, 4, 6}; !slices.Equal(got, want) {
		t.Errorf("Filter = %v, want %v", got, want)
	}
	if &got[0] != &s[0] {
		t.Errorf("Filter should reuse the backing array of s")
	}
	// 引数sは書き換えられ、末尾はゼロ値でクリアされている
	if want := []int{2, 4, 6, 0, 0, 0}; !slices.Equal(s, want) {
		t.Errorf("s after Filter = %v, want %v", s, want)
	}
}

// TestChunk はChunkが指定サイズで分割し、チャンクへのappendが隣のチャンクを壊さないことを確認する。
func TestChunk(t *testing.T) {
	s := []int{1, 2, 3, 4, 5}
	chunks := Chunk(s, 2)
	want := [][]int{{1, 2}, {3, 4}, {5}}
	if !slices.EqualFunc(chunks, want, slices.Equal) {
		t.Fatalf("Chunk = %v, want %v", chunks, want)
	}

	_ = append(chunks[0], 99)
	if chunks[1][0] != 3 {
		t.Errorf("append to chunks[0] overwrote chunks[1][0] = %d, want 3", chunks[1][0])
	}
}

// TestChunkPanicsOnNonPositiveSize はsizeが0以下の場合にpanicすることを確認する。
func TestChunkPanicsOnNonPositiveSize(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Errorf("Chunk(s, 0) did not panic")
		}
	}()
	Chunk([]int{1}, 0)
}

// TestNilVsEmptySlice はnilスライスと空スライスがどちらもlen 0でappend可能であることを確認する。
// 両者の違いはnilとの比較結果（[]int{} == nil はfalse）やJSONエンコード結果（nullと[]）に現れるため、
// 空かどうかの判定は s == nil ではなく len(s) == 0 で行う。
func TestNilVsEmptySlice(t *testing.T) {
	var nilSlice []int
	empty := []int{}

	if nilSlice != nil {
		t.Errorf("var s []int should be nil")
	}
	if len(nilSlice) != 0 || len(empty) != 0 {
		t.Errorf("both should have len 0")
	}
	nilSlice = append(nilSlice, 1)
	if len(nilSlice) != 1 {
		t.Errorf("append to nil slice should work")
	}
}

// ---- マップ ----

// TestWordCount は存在しないキーがゼロ値を返すため、m[k]++で数えられることを確認する。
func TestWordCount(t *testing.T) {
	got := WordCount([]string{"go", "is", "go"})
	want := map[string]int{"go": 2, "is": 1}
	if !maps.Equal(got, want) {
		t.Errorf("WordCount = %v, want %v", got, want)
	}
}

// TestLookup はカンマok形式で「値が0で存在する」と「存在しない」を区別できることを確認する。
func TestLookup(t *testing.T) {
	m := map[string]int{"zero": 0}
	cases := []struct {
		key    string
		wantV  int
		wantOK bool
	}{
		{"zero", 0, true},
		{"missing", 0, false},
	}
	for _, c := range cases {
		v, ok := Lookup(m, c.key)
		if v != c.wantV || ok != c.wantOK {
			t.Errorf("Lookup(%q) = (%d, %v), want (%d, %v)", c.key, v, ok, c.wantV, c.wantOK)
		}
	}
}

// TestSet はマップを関数に渡して追加した要素が呼び出し元から見えることを確認する（スライスのappendとの対比）。
func TestSet(t *testing.T) {
	m := map[string]int{}
	Set(m, "a", 1)
	if got := m["a"]; got != 1 {
		t.Errorf("m[\"a\"] = %d, want 1", got)
	}
}

// TestNilMap はnilマップの読み取りはゼロ値を返すが、書き込みはpanicすることを確認する。
func TestNilMap(t *testing.T) {
	var m map[string]int
	if got := m["a"]; got != 0 {
		t.Errorf("read from nil map = %d, want 0", got)
	}
	if len(m) != 0 {
		t.Errorf("len(nil map) = %d, want 0", len(m))
	}

	defer func() {
		if recover() == nil {
			t.Errorf("writing to nil map did not panic")
		}
	}()
	Set(m, "a", 1)
}

// TestSortedKeys はキーがソートされて返ることを確認する。
func TestSortedKeys(t *testing.T) {
	m := map[string]int{"c": 3, "a": 1, "b": 2}
	if got, want := SortedKeys(m), []string{"a", "b", "c"}; !slices.Equal(got, want) {
		t.Errorf("SortedKeys = %v, want %v", got, want)
	}
}

// TestUnique は重複が除かれ、最初に現れた順序が保たれることを確認する。
func TestUnique(t *testing.T) {
	got := Unique([]string{"b", "a", "b", "c", "a"})
	if want := []string{"b", "a", "c"}; !slices.Equal(got, want) {
		t.Errorf("Unique = %v, want %v", got, want)
	}
}

// TestGroupByLength は存在しないキーのnilスライスにそのままappendできることを確認する。
func TestGroupByLength(t *testing.T) {
	got := GroupByLength([]string{"go", "is", "fun", "a"})
	want := map[int][]string{
		1: {"a"},
		2: {"go", "is"},
		3: {"fun"},
	}
	if !maps.EqualFunc(got, want, slices.Equal) {
		t.Errorf("GroupByLength = %v, want %v", got, want)
	}
}

// TestDeleteIf はrange中のdeleteが安全に動作することを確認する。
func TestDeleteIf(t *testing.T) {
	m := map[string]int{"a": 1, "b": 2, "c": 3, "d": 4}
	DeleteIf(m, func(_ string, v int) bool { return v%2 == 0 })
	if want := map[string]int{"a": 1, "c": 3}; !maps.Equal(m, want) {
		t.Errorf("after DeleteIf, m = %v, want %v", m, want)
	}
}

// TestAddScore は値型の構造体を格納したマップでは、取り出し・変更・書き戻しで更新できることを確認する。
func TestAddScore(t *testing.T) {
	players := map[string]Player{"alice": {Name: "alice", Score: 10}}
	AddScore(players, "alice", 5)
	if got := players["alice"].Score; got != 15 {
		t.Errorf("Score = %d, want 15", got)
	}
}

// TestAddScorePtr はポインタを格納したマップでは、ポインタ経由で直接更新できることを確認する。
func TestAddScorePtr(t *testing.T) {
	alice := &Player{Name: "alice", Score: 10}
	players := map[string]*Player{"alice": alice}
	AddScorePtr(players, "alice", 5)
	if alice.Score != 15 {
		t.Errorf("Score = %d, want 15", alice.Score)
	}
}

// TestMapAssignmentShares はマップの代入が実体のコピーではなく参照の共有であることを確認する。
// 独立したコピーが必要ならmaps.Cloneを使う。
func TestMapAssignmentShares(t *testing.T) {
	a := map[string]int{"x": 1}
	b := a
	b["x"] = 100
	if a["x"] != 100 {
		t.Errorf("a[\"x\"] = %d, want 100 (maps share the underlying table)", a["x"])
	}

	c := maps.Clone(a)
	c["x"] = 0
	if a["x"] != 100 {
		t.Errorf("modifying clone affected original: a[\"x\"] = %d, want 100", a["x"])
	}
}
