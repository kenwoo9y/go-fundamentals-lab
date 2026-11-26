// Package slicemap はGoのスライスとマップを扱う。
// 構文そのものよりも、「スライスは(ポインタ, len, cap)を持つ小さな構造体の値であり、背後の配列を共有する」
// 「マップは実体への参照を持つ値である」という内部表現から生じる振る舞い（共有・再確保・ゼロ値・順序の非保証）を中心に扱う。
package slicemap

import (
	"maps"
	"slices"
)

// ---- スライス ----

// DoubleAll はsの各要素を2倍にする。
// スライスを値渡しするとスライスヘッダ（ポインタ, len, cap）がコピーされるが、ポインタは同じ配列を指すため、要素への書き込みは呼び出し元からも見える。
func DoubleAll(s []int) {
	for i := range s {
		s[i] *= 2
	}
}

// DoubleAllByRangeValue はrangeの値変数を2倍にするが、sの要素は変わらない。
// for _, v := range s のvは要素のコピーであり、vへの代入は元の要素に影響しない。
func DoubleAllByRangeValue(s []int) {
	for _, v := range s {
		v *= 2
		_ = v
	}
}

// AppendNoReturn はsにvを追加するが、その結果を呼び出し元に返さない。
// appendで変わるのはコピーされたスライスヘッダのlen（と再確保時のポインタ）だけなので、呼び出し元のスライスのlenは変わらない。
// capに余裕があれば背後の配列には書き込まれてしまうため、呼び出し元から s[:len(s)+1] で覗くと見えてしまう点にも注意。
func AppendNoReturn(s []int, v int) {
	s = append(s, v)
	_ = s
}

// AppendReturn はsにvを追加したスライスを返す。
// appendの結果は必ず受け取る（s = append(s, v)）のが原則で、組み込みのappendもこの形のシグネチャになっている。
func AppendReturn(s []int, v int) []int {
	return append(s, v)
}

// Clone はsと同じ要素を持つ、背後の配列を共有しない新しいスライスを返す。
// 単なる代入 t := s はスライスヘッダのコピーにすぎず配列は共有されるため、独立させたいなら新しい配列を確保してcopyする。
// （標準ライブラリではslices.Cloneが同じことをする）
func Clone(s []int) []int {
	if s == nil {
		return nil
	}
	t := make([]int, len(s))
	copy(t, s)
	return t
}

// Head はsの先頭n要素を、capもnに制限したスライスとして返す。
// s[:n]だとcapが元のスライスの残りまで含むため、戻り値にappendすると元のスライスのs[n]以降を上書きしてしまう。
// 3インデックスのスライス式 s[low:high:max] でcapを制限すると、appendは必ず新しい配列を確保するため元のスライスを壊さない。
func Head(s []int, n int) []int {
	return s[:n:n]
}

// Filter はkeepがtrueを返す要素だけを残したスライスを返す。
// s[:0]はlen 0だがsと同じ配列を共有するため、新たなメモリ確保なしにその場で詰め直せる。
// その代わり引数sの中身は書き換わるので、呼び出し元は以後sではなく戻り値を使う必要がある。
func Filter(s []int, keep func(int) bool) []int {
	out := s[:0]
	for _, v := range s {
		if keep(v) {
			out = append(out, v)
		}
	}
	// 残った末尾の要素をゼロ値で埋める。要素がポインタ等の場合、GCに回収されずに残り続けるのを防ぐ。
	clear(s[len(out):])
	return out
}

// Chunk はsを最大size要素ずつのスライスに分割して返す。各チャンクはsの配列を共有する。
// 各チャンクのcapを3インデックスのスライス式で制限しているため、チャンクにappendしても隣のチャンクを上書きしない。
func Chunk(s []int, size int) [][]int {
	if size <= 0 {
		panic("slicemap: Chunk size must be positive")
	}
	chunks := make([][]int, 0, (len(s)+size-1)/size)
	for i := 0; i < len(s); i += size {
		end := min(i+size, len(s))
		chunks = append(chunks, s[i:end:end])
	}
	return chunks
}

// ---- マップ ----

// WordCount は各単語の出現回数を数える。
// 存在しないキーを読むと値型のゼロ値（intなら0）が返るため、初期化なしに m[w]++ と書ける。
func WordCount(words []string) map[string]int {
	counts := make(map[string]int)
	for _, w := range words {
		counts[w]++
	}
	return counts
}

// Lookup はmからkeyの値を取得し、キーが存在したかどうかも返す。
// m[key]だけでは「値が0で存在する」と「キーが存在しない」の区別がつかないため、カンマok形式で判定する。
func Lookup(m map[string]int, key string) (int, bool) {
	v, ok := m[key]
	return v, ok
}

// Set はmにkeyとvalueを設定する。
// マップの値は内部の実体（ハッシュテーブル）への参照なので、関数内での追加・更新・削除は呼び出し元のマップに反映される。
// appendの結果を返す必要があるスライスとの対比に注意。ただし、nilマップへの書き込みはpanicになる。
func Set(m map[string]int, key string, value int) {
	m[key] = value
}

// SortedKeys はmのキーを昇順に並べて返す。
// マップの反復順序は仕様で定められておらず、実行ごとに意図的にランダム化されている。
// 順序に依存する処理（出力やテストの比較）では、キーを取り出してソートする。
func SortedKeys(m map[string]int) []string {
	return slices.Sorted(maps.Keys(m))
}

// Unique はsから重複を除いた要素を、最初に現れた順で返す。
// 値を持たない集合はmap[T]struct{}で表す。struct{}はサイズ0なので、map[T]boolより値の分のメモリを使わない。
func Unique(s []string) []string {
	seen := make(map[string]struct{}, len(s))
	var out []string
	for _, v := range s {
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

// GroupByLength は文字列を長さごとにグループ化する。
// 存在しないキーの値はnilスライスだが、nilスライスへのappendは問題なく動くため、事前の初期化は不要である。
func GroupByLength(words []string) map[int][]string {
	groups := make(map[int][]string)
	for _, w := range words {
		groups[len(w)] = append(groups[len(w)], w)
	}
	return groups
}

// DeleteIf はpredがtrueを返すエントリをmから削除する。
// rangeでの反復中にそのマップからdeleteするのは仕様上安全である（削除済みのエントリはその後の反復で現れない）。
// （標準ライブラリではmaps.DeleteFuncが同じことをする）
func DeleteIf(m map[string]int, pred func(string, int) bool) {
	for k, v := range m {
		if pred(k, v) {
			delete(m, k)
		}
	}
}

// Player はプレイヤー情報を表す。
type Player struct {
	Name  string
	Score int
}

// AddScore はplayers[name]のScoreにdeltaを加える。
// マップの要素はアドレスを取れない（再ハッシュで移動しうる）ため、players[name].Score += delta はコンパイルエラーになる。
// 値型の構造体を格納している場合は、取り出して変更し、書き戻す必要がある。
func AddScore(players map[string]Player, name string, delta int) {
	p := players[name]
	p.Score += delta
	players[name] = p
}

// AddScorePtr はplayers[name]が指すPlayerのScoreにdeltaを加える。
// ポインタを格納していれば、ポインタ経由で直接フィールドを変更できる。
func AddScorePtr(players map[string]*Player, name string, delta int) {
	players[name].Score += delta
}
