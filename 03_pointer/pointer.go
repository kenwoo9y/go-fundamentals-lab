// Package pointer はGoのポインタを扱う。
// 構文（&と*）そのものよりも、「Goは常に値渡しである」という前提の上で、ポインタが何をコピーし何を共有させるのか（変更の伝播、nilによる不在の表現、エイリアス）を中心に扱う。
package pointer

import "strconv"

// IncrementValue はnのコピーを受け取って1増やす。
// Goの引数は常に値渡しなので、関数内での変更は呼び出し元の変数に一切影響しない。
func IncrementValue(n int) {
	n++
	_ = n
}

// IncrementPointer はnが指す先の値を1増やす。
// ポインタも「アドレスという値」が値渡しでコピーされるだけだが、コピーされたアドレスは同じ変数を指すため、*nを通した変更は呼び出し元の変数に反映される。
func IncrementPointer(n *int) {
	*n++
}

// Swap はaとbが指す先の値を入れ替える。
// 値渡しのSwap(a, b int)ではコピー同士を入れ替えるだけで呼び出し元に何も起きないため、ポインタが必要になる。
func Swap(a, b *int) {
	*a, *b = *b, *a
}

// ClearPointer はppが指すポインタ変数にnilを代入する。
// func(p *int) { p = nil } と書いても、p自体はアドレスのコピーなので呼び出し元のポインタ変数は変わらない（staticcheckもSA4009「引数が使われる前に上書きされている」として検出する）。
// 書き換えられるのは常に「渡された値が指す先」だけなので、ポインタ変数そのものを書き換えたいなら、そのポインタ変数のアドレス（**int）を渡す必要がある。
func ClearPointer(pp **int) {
	*pp = nil
}

// NewInt はvを値に持つ*intを返す。
// ローカル変数のアドレスを返しても安全である。Goではコンパイラのエスケープ解析により、関数の外に参照が漏れる変数は自動的にヒープへ配置されるため、C言語のようなダングリングポインタにはならない。
func NewInt(v int) *int {
	x := v
	return &x
}

// Deref はpが指す値を返す。pがnilの場合はfallbackを返す。
// nilポインタのデリファレンスはpanicになるため、nilになりうるポインタは使う前に必ず確認する。
func Deref(p *int, fallback int) int {
	if p == nil {
		return fallback
	}
	return *p
}

// User はユーザー情報を表す。
// Ageを*intにすることで「0歳」と「未入力（nil）」を区別できる。
// intのゼロ値0では両者の区別がつかない。
type User struct {
	Name string
	Age  *int
}

// AgeLabel はAgeの表示用文字列を返す。未入力（nil）なら"unknown"を返す。
func (u User) AgeLabel() string {
	if u.Age == nil {
		return "unknown"
	}
	return strconv.Itoa(*u.Age)
}

// RenameValue はuのコピーの名前を変更する。呼び出し元のUserは変わらない。
// 構造体も値渡しで丸ごとコピーされる。
func RenameValue(u User, name string) {
	u.Name = name
	_ = u
}

// RenamePointer はuが指すUserの名前を変更する。
// u.Nameは(*u).Nameの省略記法で、構造体ポインタのフィールドアクセスは自動でデリファレンスされる。
func RenamePointer(u *User, name string) {
	u.Name = name
}

// Node は単方向連結リストのノードを表す。
// 自分自身の型をフィールドに持つ再帰的なデータ構造は、値ではなくポインタでしか表現できない
// （値で持つと構造体のサイズが無限になるため）。nilは「次のノードが無い」ことを表す。
type Node struct {
	Value int
	Next  *Node
}

// Len はnから始まる連結リストの長さを返す。nがnilなら0を返す。
func (n *Node) Len() int {
	count := 0
	for cur := n; cur != nil; cur = cur.Next {
		count++
	}
	return count
}

// Values はnから始まる連結リストの値を順に返す。
func (n *Node) Values() []int {
	var vals []int
	for cur := n; cur != nil; cur = cur.Next {
		vals = append(vals, cur.Value)
	}
	return vals
}
