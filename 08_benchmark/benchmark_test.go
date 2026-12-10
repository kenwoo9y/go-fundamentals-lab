package benchmark

// ベンチマークはBenchmarkで始まり*testing.Bを受け取る関数で、go test -bench <正規表現> を指定したときだけ実行される。
// -run '^$' でテストを除外し、-benchmem で1回あたりの割り当てバイト数（B/op）と回数（allocs/op）も表示する。
// 計測値はマシンの負荷などで揺れるため、-count 10 などで複数回計測し、golang.org/x/perf/cmd/benchstat で変更前後を統計的に比較する。
//
// 速い実装に置き換えても、結果が変わってしまっては意味が無い。
// そのため、比較する実装同士が同じ結果を返すことと、割り当て回数の性質をテストで固定してからベンチマークを取る。

import (
	"bytes"
	"fmt"
	"io"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// 計測対象の結果を代入する変数。パッケージ変数に残すことで、結果が関数の外へ逃げる（escapeする）実際の使われ方と条件を揃え、
// コンパイラが「使われない計算」として処理を消したり、割り当てをスタックに移したりするのを防ぐ。
var (
	sinkString string
	sinkInts   []int
	sinkPoints []Point
	sinkPtrs   []*Point
)

// makeParts は"abcdefgh"をn個並べたスライスを返す。
func makeParts(n int) []string {
	return slices.Repeat([]string{"abcdefgh"}, n)
}

// ---- 結果が一致することの確認 ----

// TestConcat は3つの連結の実装が、同じ結果を返すことを確認する。
func TestConcat(t *testing.T) {
	inputs := [][]string{nil, {""}, {"a"}, {"go", "", "pher"}, makeParts(100)}
	for _, in := range inputs {
		want := ConcatPlus(in)
		if got := ConcatBuilder(in); got != want {
			t.Errorf("ConcatBuilder(%q) = %q, want %q", in, got, want)
		}
		if got := ConcatJoin(in); got != want {
			t.Errorf("ConcatJoin(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestSquares はappendだけの実装と事前確保した実装が、同じ結果を返すことを確認する。
func TestSquares(t *testing.T) {
	for _, n := range []int{0, 1, 5, 1000} {
		a, p := SquaresAppend(n), SquaresPrealloc(n)
		if !slices.Equal(a, p) || len(p) != n {
			t.Errorf("n=%d: SquaresAppend = %v, SquaresPrealloc = %v", n, a, p)
		}
	}
}

// TestSumX は値のスライスとポインタのスライスで、合計が一致することを確認する。
func TestSumX(t *testing.T) {
	const n = 100
	want := float64(n * (n - 1) / 2)
	if got := SumX(MakePoints(n)); got != want {
		t.Errorf("SumX() = %v, want %v", got, want)
	}
	if got := SumXPtr(MakePointPtrs(n)); got != want {
		t.Errorf("SumXPtr() = %v, want %v", got, want)
	}
}

// TestSet はSliceSetとMapSetが、同じ判定を返すことを確認する。
func TestSet(t *testing.T) {
	items := []string{"go", "rust", "zig"}
	sets := map[string]Set{"slice": SliceSet(items), "map": NewMapSet(items)}
	cases := map[string]bool{"go": true, "zig": true, "Go": false, "": false, "c": false}
	for name, set := range sets {
		for q, want := range cases {
			if got := set.Contains(q); got != want {
				t.Errorf("%s: Contains(%q) = %v, want %v", name, q, got, want)
			}
		}
	}
}

// TestWriteRecord は2つの書き出しの実装が、同じ結果を返すことを確認する。
// プールのバッファは使い回されるため、長い行の後に短い行を書いても前の内容が残らないことも確認する。
func TestWriteRecord(t *testing.T) {
	records := []Record{
		{ID: 1, Name: "alice", Score: 12.5},
		{ID: 2, Name: strings.Repeat("x", 200), Score: -0.125}, // 初期容量の64バイトを超える
		{ID: 3, Name: "bob", Score: 0},
	}
	var plain, pooled bytes.Buffer
	for _, r := range records {
		if err := WriteRecord(&plain, r); err != nil {
			t.Fatal(err)
		}
		if err := WriteRecordPooled(&pooled, r); err != nil {
			t.Fatal(err)
		}
	}
	if plain.String() != pooled.String() {
		t.Errorf("outputs differ:\nplain:\n%s\npooled:\n%s", plain.String(), pooled.String())
	}
	if want := "id=1 name=alice score=12.50\n"; !strings.HasPrefix(plain.String(), want) {
		t.Errorf("first line = %q, want %q", strings.SplitAfter(plain.String(), "\n")[0], want)
	}
}

// ---- 割り当て回数の確認 ----

// TestAllocs はtesting.AllocsPerRunで、1回の呼び出しあたりの割り当て回数を確認する。
// 時間と違って割り当て回数はほぼ決定的なので、通常のテストとして固定しておける。
// 性能上重要な処理にこうしたテストを置くと、変更で割り当てが増えたこと（性能の劣化）をgo testの段階で検出できる。
func TestAllocs(t *testing.T) {
	const n = 100
	parts := makeParts(n)
	cases := []struct {
		name string
		fn   func()
		want float64
	}{
		{"ConcatBuilder", func() { sinkString = ConcatBuilder(parts) }, 1},
		{"ConcatJoin", func() { sinkString = ConcatJoin(parts) }, 1},
		{"SquaresPrealloc", func() { sinkInts = SquaresPrealloc(n) }, 1},
		{"MakePoints", func() { sinkPoints = MakePoints(n) }, 1},
		{"MakePointPtrs", func() { sinkPtrs = MakePointPtrs(n) }, n + 1},
		{"WriteRecord", func() { _ = WriteRecord(io.Discard, Record{ID: 1, Name: "a"}) }, 1},
	}
	for _, c := range cases {
		if got := testing.AllocsPerRun(100, c.fn); got != c.want {
			t.Errorf("%s: allocs = %v, want %v", c.name, got, c.want)
		}
	}

	// 事前確保しない場合は、容量を広げるたびに割り当てが発生する
	if got := testing.AllocsPerRun(100, func() { sinkInts = SquaresAppend(n) }); got <= 1 {
		t.Errorf("SquaresAppend: allocs = %v, want > 1", got)
	}
	if got := testing.AllocsPerRun(100, func() { sinkString = ConcatPlus(parts) }); got < n/2 {
		t.Errorf("ConcatPlus: allocs = %v, want >= %d", got, n/2)
	}
}

// TestWriteRecordPooledAllocs はプールが効いていれば、バッファの割り当てが発生しないことを確認する。
// レースディテクタの有効時（-race）は、競合を見つけやすくするためにsync.Poolがわざと中身を捨てるので、この確認は行わない。
func TestWriteRecordPooledAllocs(t *testing.T) {
	if raceEnabled {
		t.Skip("sync.Pool randomly drops items under the race detector")
	}
	r := Record{ID: 1, Name: "a"}
	if got := testing.AllocsPerRun(100, func() { _ = WriteRecordPooled(io.Discard, r) }); got != 0 {
		t.Errorf("WriteRecordPooled: allocs = %v, want 0", got)
	}
}

// ---- ベンチマークの基本 ----

// BenchmarkConcat は3つの実装を、要素数ごとのサブベンチマークとして比較する。
// 名前を「実装/入力サイズ」の形にすると、-bench 'Concat/builder' のように絞り込め、benchstatでも比較しやすい。
//
// b.Loop（Go 1.24+）は計測に必要な回数だけtrueを返す。従来の for i := 0; i < b.N; i++ と比べて次の利点がある。
//   - ベンチマーク関数自体は1回しか呼ばれないため、ループの前の準備（ここではmakeParts）が繰り返されず、計測にも含まれない
//   - ループ内の呼び出しの引数と結果が保持されるため、コンパイラに計算を消されて不当に速く見えることが無い
func BenchmarkConcat(b *testing.B) {
	impls := []struct {
		name string
		fn   func([]string) string
	}{
		{"plus", ConcatPlus},
		{"builder", ConcatBuilder},
		{"join", ConcatJoin},
	}
	for _, impl := range impls {
		for _, n := range []int{10, 100, 1000} {
			b.Run(fmt.Sprintf("%s/n=%d", impl.name, n), func(b *testing.B) {
				parts := makeParts(n)
				b.ReportAllocs() // -benchmemを指定しなくても、このベンチマークでは割り当てを表示する
				for b.Loop() {
					impl.fn(parts)
				}
			})
		}
	}
}

// BenchmarkSquares は事前確保の有無を比較する。
func BenchmarkSquares(b *testing.B) {
	for _, n := range []int{10, 1000, 100000} {
		b.Run(fmt.Sprintf("append/n=%d", n), func(b *testing.B) {
			for b.Loop() {
				SquaresAppend(n)
			}
		})
		b.Run(fmt.Sprintf("prealloc/n=%d", n), func(b *testing.B) {
			for b.Loop() {
				SquaresPrealloc(n)
			}
		})
	}
}

// ---- 準備を計測から除く ----

// BenchmarkSumX は値のスライスとポインタのスライスで、走査の速さを比較する。
// 作成のコストは含めず、走査だけを計測したいので、データはループの前に作っておく。
// b.Loopを使う場合、最初のb.Loop()の呼び出しでタイマーがリセットされるため、それより前の準備は計測に含まれない。
// 従来のb.Nのループでは、準備の後にb.ResetTimer()を呼ぶ必要があった。
//
// 続けて割り当てた点はメモリ上でもたまたま隣り合うため、そのままでは値のスライスとの差がほとんど出ない。
// 長く動くプログラムでは割り当ての順序や時期がばらばらになることを、ポインタの順序をシャッフルして再現する。
// このように、ベンチマークの結果は用意したデータの性質に大きく左右される。
func BenchmarkSumX(b *testing.B) {
	const n = 1 << 20
	points := MakePoints(n)
	ptrs := MakePointPtrs(n)
	shuffled := slices.Clone(ptrs)
	rand.New(rand.NewPCG(1, 2)).Shuffle(n, func(i, j int) { // 再現性のためにシードを固定する
		shuffled[i], shuffled[j] = shuffled[j], shuffled[i]
	})

	b.Run("value", func(b *testing.B) {
		for b.Loop() {
			SumX(points)
		}
	})
	b.Run("pointer", func(b *testing.B) {
		for b.Loop() {
			SumXPtr(ptrs)
		}
	})
	b.Run("pointer-shuffled", func(b *testing.B) {
		for b.Loop() {
			SumXPtr(shuffled)
		}
	})
}

// BenchmarkMakePoints は作成のコストを比較する。割り当て回数の差が、そのまま時間の差として現れる。
// 結果をパッケージ変数に代入しないと、インライン展開された上で「結果がどこにも逃げない」と判断され、
// 長さが定数のmakeがスタックに置かれて0 allocs/opと表示される。実際の使われ方（結果を呼び出し元に返す）と条件を揃えるため、sinkに代入する。
func BenchmarkMakePoints(b *testing.B) {
	const n = 1000
	b.Run("value", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			sinkPoints = MakePoints(n)
		}
	})
	b.Run("pointer", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			sinkPtrs = MakePointPtrs(n)
		}
	})
}

// ---- 独自の指標 ----

// BenchmarkSet は要素数ごとに、線形探索とハッシュの探索の速さを比較する。
// 1回のループで複数の問い合わせを行うため、ns/opだけでは1回あたりの速さが分からない。
// b.ReportMetricで「1回の探索あたりの時間」という独自の指標を追加する。
// 単位が"/op"で終わらない指標は、すでに1回あたりの値なので、b.Nでは割られずにそのまま表示される。
func BenchmarkSet(b *testing.B) {
	for _, n := range []int{4, 16, 256} {
		items := make([]string, n)
		for i := range items {
			items[i] = fmt.Sprintf("item-%04d", i)
		}
		// 見つかる場合と見つからない場合を半分ずつ混ぜる
		queries := []string{items[0], items[n/2], items[n-1], "missing-a", "missing-b", "missing-c"}

		sets := []struct {
			name string
			set  Set
		}{
			{"slice", SliceSet(items)},
			{"map", NewMapSet(items)},
		}
		for _, s := range sets {
			b.Run(fmt.Sprintf("%s/n=%d", s.name, n), func(b *testing.B) {
				for b.Loop() {
					for _, q := range queries {
						s.set.Contains(q)
					}
				}
				// b.Loopが終わった後のb.Nには、実行した総回数が入っている
				b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*len(queries)), "ns/lookup")
			})
		}
	}
}

// ---- スループットと並列実行 ----

// BenchmarkWriteRecord は1回あたりに処理するバイト数をb.SetBytesで伝え、MB/sとしてスループットも表示する。
func BenchmarkWriteRecord(b *testing.B) {
	r := Record{ID: 12345, Name: "gopher", Score: 98.76}
	size := int64(len(appendRecord(nil, r)))

	b.Run("new", func(b *testing.B) {
		b.SetBytes(size)
		b.ReportAllocs()
		for b.Loop() {
			_ = WriteRecord(io.Discard, r)
		}
	})
	b.Run("pooled", func(b *testing.B) {
		b.SetBytes(size)
		b.ReportAllocs()
		for b.Loop() {
			_ = WriteRecordPooled(io.Discard, r)
		}
	})
}

// BenchmarkWriteRecordParallel は複数のgoroutineから同時に呼び出したときの性能を計測する。
// b.RunParallelはGOMAXPROCS個（-cpuで変更可能）のgoroutineを起動し、全体でb.N回になるようにpb.Next()で反復を分け合う。
// sync.Poolはプロセッサごとにキャッシュを持つため、並列に呼ばれても競合しにくい。-cpu 1,4,8 で並列度ごとの伸び方を比較できる。
func BenchmarkWriteRecordParallel(b *testing.B) {
	r := Record{ID: 12345, Name: "gopher", Score: 98.76}
	b.Run("new", func(b *testing.B) {
		b.ReportAllocs()
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				_ = WriteRecord(io.Discard, r)
			}
		})
	})
	b.Run("pooled", func(b *testing.B) {
		b.ReportAllocs()
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				_ = WriteRecordPooled(io.Discard, r)
			}
		})
	})
}
