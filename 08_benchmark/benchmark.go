// Package benchmark はGoのベンチマークを扱う。
// ベンチマークの書き方（b.Loop・サブベンチマーク・メモリ割り当ての計測・並列実行など）はテストファイル側で扱い、
// このファイルでは同じ結果を返す複数の実装を並べ、「どちらが速いか」を推測ではなく計測で判断する題材を用意する。
// 性能差の主な原因は、ヒープへのメモリ割り当て（アロケーション）の回数と、データのメモリ上の配置であることが多い。
//
// 実行例:
//
//	go test -run '^$' -bench . -benchmem ./08_benchmark
//	go test -run '^$' -bench 'Concat/builder' -count 10 ./08_benchmark > new.txt  # benchstatで比較する場合
//	go build -gcflags=-m ./08_benchmark  # 変数がヒープに逃げる（escape）かどうかをコンパイラに表示させる
package benchmark

import (
	"io"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// ---- 文字列の連結 ----

// ConcatPlus は+=でpartsを連結する。
// 文字列は不変なので、+=のたびに新しい文字列を割り当てて全体をコピーする。要素数nに対してO(n^2)のコピーとn回近い割り当てが発生する。
func ConcatPlus(parts []string) string {
	s := ""
	for _, p := range parts {
		s += p
	}
	return s
}

// ConcatBuilder はstrings.Builderでpartsを連結する。
// 先に合計の長さを求めてGrowしておくと、割り当ては1回で済む。Growしない場合も、容量を倍々に広げるため割り当ては対数回に抑えられる。
func ConcatBuilder(parts []string) string {
	n := 0
	for _, p := range parts {
		n += len(p)
	}
	var sb strings.Builder
	sb.Grow(n)
	for _, p := range parts {
		sb.WriteString(p)
	}
	return sb.String()
}

// ConcatJoin はstrings.Joinでpartsを連結する。内部ではConcatBuilderと同じく、長さを求めてから1回だけ割り当てる。
func ConcatJoin(parts []string) string {
	return strings.Join(parts, "")
}

// ---- スライスの事前確保 ----

// SquaresAppend は0〜n-1の2乗を、容量を指定せずにappendで集める。
// 容量が足りなくなるたびに、より大きな配列を割り当てて要素をコピーし直すため、割り当てがO(log n)回発生する。
func SquaresAppend(n int) []int {
	var s []int
	for i := range n {
		s = append(s, i*i)
	}
	return s
}

// SquaresPrealloc は最終的な長さが分かっているため、makeで容量を確保してからappendする。割り当ては1回で済む。
func SquaresPrealloc(n int) []int {
	s := make([]int, 0, n)
	for i := range n {
		s = append(s, i*i)
	}
	return s
}

// ---- 値のスライスとポインタのスライス ----

// Point は2次元の点。
type Point struct {
	X, Y float64
}

// MakePoints はn個の点を値のスライスとして作る。要素は1つの配列に連続して並び、割り当ては1回で済む。
func MakePoints(n int) []Point {
	ps := make([]Point, n)
	for i := range ps {
		ps[i] = Point{X: float64(i), Y: float64(-i)}
	}
	return ps
}

// MakePointPtrs はn個の点をポインタのスライスとして作る。
// スライスの外から参照される各点はヒープに置かれるため、割り当てはn+1回になり、点同士もメモリ上で離れ得る。
func MakePointPtrs(n int) []*Point {
	ps := make([]*Point, n)
	for i := range ps {
		ps[i] = &Point{X: float64(i), Y: float64(-i)}
	}
	return ps
}

// SumX は点のX座標の合計を返す。連続したメモリを順に読むため、CPUのキャッシュが効きやすい。
func SumX(ps []Point) float64 {
	var sum float64
	for _, p := range ps {
		sum += p.X
	}
	return sum
}

// SumXPtr はポインタの先にある点のX座標の合計を返す。要素ごとにポインタを辿る間接参照が挟まる。
func SumXPtr(ps []*Point) float64 {
	var sum float64
	for _, p := range ps {
		sum += p.X
	}
	return sum
}

// ---- 線形探索とハッシュ ----

// Set は文字列の集合。
type Set interface {
	Contains(s string) bool
}

// SliceSet はスライスを線形探索する集合。O(n)だが、要素が少なければハッシュ計算が無い分だけ速いことがある。
type SliceSet []string

// Contains はsが含まれているかを返す。
func (s SliceSet) Contains(x string) bool {
	return slices.Contains(s, x)
}

// MapSet はmapによる集合。探索は平均O(1)だが、1回ごとにハッシュ計算のコストがかかる。
// 計算量の大小と実際の速さが逆転する境目は要素数やデータに依存するため、計測して確かめる。
type MapSet map[string]struct{}

// NewMapSet はitemsを要素に持つMapSetを返す。
func NewMapSet(items []string) MapSet {
	m := make(MapSet, len(items))
	for _, it := range items {
		m[it] = struct{}{}
	}
	return m
}

// Contains はsが含まれているかを返す。
func (m MapSet) Contains(x string) bool {
	_, ok := m[x]
	return ok
}

// ---- バッファの再利用 ----

// Record は書き出す1件のデータ。
type Record struct {
	ID    int
	Name  string
	Score float64
}

// appendRecord はrを"id=1 name=alice score=12.50\n"の形式でbufに追記して返す。
// fmt.Fprintfは引数をinterfaceに詰め直すなどのコストがあるため、strconvのAppend系で直接バイト列を組み立てる。
func appendRecord(buf []byte, r Record) []byte {
	buf = append(buf, "id="...)
	buf = strconv.AppendInt(buf, int64(r.ID), 10)
	buf = append(buf, " name="...)
	buf = append(buf, r.Name...)
	buf = append(buf, " score="...)
	buf = strconv.AppendFloat(buf, r.Score, 'f', 2, 64)
	return append(buf, '\n')
}

// WriteRecord はrを1行としてwに書き出す。呼び出しのたびに作業用のバッファを割り当てる。
// io.Writerはインターフェースなので、コンパイラはWriteがbufを保持しないことを証明できず、bufはヒープに置かれる。
func WriteRecord(w io.Writer, r Record) error {
	buf := appendRecord(make([]byte, 0, 64), r)
	_, err := w.Write(buf)
	return err
}

// maxPooledCap はプールに戻すバッファの容量の上限。
// 一度だけ巨大になったバッファをプールに戻すと、そのメモリが解放されずに使い回され続けるため、大きすぎるものは捨てる。
const maxPooledCap = 64 << 10

// bufPool は作業用バッファのプール。
// スライスそのものではなくポインタを入れるのは、Putの引数（any）にスライスを詰める際の割り当てを避けるため。
var bufPool = sync.Pool{
	New: func() any {
		b := make([]byte, 0, 64)
		return &b
	},
}

// WriteRecordPooled はWriteRecordと同じ出力を、sync.Poolから借りたバッファで組み立てる。
// 頻繁に呼ばれる処理で一時的なバッファを使い回すと、割り当てとGCの負担を減らせる。
// プールの中身はGCで予告なく捨てられ得るため、キャッシュとしてではなく「あれば再利用する」用途に限る。
func WriteRecordPooled(w io.Writer, r Record) error {
	bp := bufPool.Get().(*[]byte)
	buf := appendRecord((*bp)[:0], r)
	_, err := w.Write(buf)
	if cap(buf) <= maxPooledCap {
		*bp = buf // 拡張された場合も、大きくなったバッファを次回に使う
		bufPool.Put(bp)
	}
	return err
}
