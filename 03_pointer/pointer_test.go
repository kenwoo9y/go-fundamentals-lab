package pointer

import (
	"slices"
	"testing"
)

// TestIncrementValue は値渡しでは呼び出し元の変数が変わらないことを確認する。
func TestIncrementValue(t *testing.T) {
	n := 1
	IncrementValue(n)
	if n != 1 {
		t.Errorf("after IncrementValue(n), n = %d, want 1", n)
	}
}

// TestIncrementPointer はポインタ経由の変更が呼び出し元の変数に反映されることを確認する。
func TestIncrementPointer(t *testing.T) {
	n := 1
	IncrementPointer(&n)
	if n != 2 {
		t.Errorf("after IncrementPointer(&n), n = %d, want 2", n)
	}
}

func TestSwap(t *testing.T) {
	a, b := 1, 2
	Swap(&a, &b)
	if a != 2 || b != 1 {
		t.Errorf("after Swap, (a, b) = (%d, %d), want (2, 1)", a, b)
	}
}

// TestClearPointer はポインタ変数そのものを書き換えるには**intが必要であり、またポインタ変数をnilにしても指していた先の変数nには影響しないことを確認する。
func TestClearPointer(t *testing.T) {
	n := 1
	p := &n
	ClearPointer(&p)
	if p != nil {
		t.Errorf("after ClearPointer(&p), p = %v, want nil", p)
	}
	if n != 1 {
		t.Errorf("after ClearPointer(&p), n = %d, want 1", n)
	}
}

// TestAlias は同じ変数を指す2つのポインタ（エイリアス）の一方を通した変更が、もう一方からも見えることを確認する。
func TestAlias(t *testing.T) {
	n := 1
	p, q := &n, &n
	*p = 10
	if *q != 10 {
		t.Errorf("after *p = 10, *q = %d, want 10", *q)
	}
	if p != q {
		t.Errorf("p and q should hold the same address")
	}
}

// TestNewInt は関数のローカル変数のアドレスを返しても安全であり、呼び出しごとに別の変数が確保されることを確認する。
func TestNewInt(t *testing.T) {
	p := NewInt(5)
	q := NewInt(5)
	if *p != 5 || *q != 5 {
		t.Fatalf("NewInt(5) = (%d, %d), want (5, 5)", *p, *q)
	}
	if p == q {
		t.Errorf("NewInt should return distinct pointers on each call")
	}
	*p = 100
	if *q != 5 {
		t.Errorf("modifying *p affected *q: *q = %d, want 5", *q)
	}
}

func TestDeref(t *testing.T) {
	cases := []struct {
		name     string
		p        *int
		fallback int
		want     int
	}{
		{"non-nil", NewInt(3), -1, 3},
		{"nil", nil, -1, -1},
	}
	for _, c := range cases {
		if got := Deref(c.p, c.fallback); got != c.want {
			t.Errorf("%s: Deref(...) = %d, want %d", c.name, got, c.want)
		}
	}
}

// TestNilDereferencePanics はnilポインタのデリファレンスがpanicすることを確認する。
func TestNilDereferencePanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Errorf("dereferencing nil pointer did not panic")
		}
	}()
	var p *int
	_ = *p
}

// TestUserAgeLabel は*intを使うことで「0歳」と「未入力（nil）」を区別できることを確認する。
func TestUserAgeLabel(t *testing.T) {
	cases := []struct {
		user User
		want string
	}{
		{User{Name: "Alice", Age: NewInt(30)}, "30"},
		{User{Name: "Baby", Age: NewInt(0)}, "0"},
		{User{Name: "Anonymous"}, "unknown"},
	}
	for _, c := range cases {
		if got := c.user.AgeLabel(); got != c.want {
			t.Errorf("%s: AgeLabel() = %q, want %q", c.user.Name, got, c.want)
		}
	}
}

// TestRename は構造体の値渡しとポインタ渡しの違いを確認する。
func TestRename(t *testing.T) {
	u := User{Name: "Alice"}

	RenameValue(u, "Bob")
	if u.Name != "Alice" {
		t.Errorf("after RenameValue, Name = %q, want %q", u.Name, "Alice")
	}

	RenamePointer(&u, "Bob")
	if u.Name != "Bob" {
		t.Errorf("after RenamePointer, Name = %q, want %q", u.Name, "Bob")
	}
}

// TestStructCopySharesPointer は構造体のコピーがポインタフィールドの「指す先」までは複製しない（浅いコピー）ことを確認する。
// コピー後もAgeは同じintを指しているため、一方からの変更がもう一方にも見える。
func TestStructCopySharesPointer(t *testing.T) {
	orig := User{Name: "Alice", Age: NewInt(30)}
	copied := orig

	copied.Name = "Bob"
	*copied.Age = 31

	if orig.Name != "Alice" {
		t.Errorf("orig.Name = %q, want %q (string field is copied)", orig.Name, "Alice")
	}
	if *orig.Age != 31 {
		t.Errorf("*orig.Age = %d, want 31 (pointer field is shared)", *orig.Age)
	}
}

// TestLoopVariableAddress はGo 1.22以降、forループの変数がイテレーションごとに新しく確保されるため、
// ループ内で取ったアドレスがそれぞれ別の値を指すことを確認する（1.21以前は全て同じ変数を指し、最後の値になっていた）。
func TestLoopVariableAddress(t *testing.T) {
	var ptrs []*int
	for i := range 3 {
		ptrs = append(ptrs, &i)
	}
	for i, p := range ptrs {
		if *p != i {
			t.Errorf("*ptrs[%d] = %d, want %d", i, *p, i)
		}
	}
}

func TestNode(t *testing.T) {
	list := &Node{Value: 1, Next: &Node{Value: 2, Next: &Node{Value: 3}}}

	if got := list.Len(); got != 3 {
		t.Errorf("Len() = %d, want 3", got)
	}
	if got, want := list.Values(), []int{1, 2, 3}; !slices.Equal(got, want) {
		t.Errorf("Values() = %v, want %v", got, want)
	}
}

// TestNilNodeLen はnilレシーバでもメソッドを呼べることを確認する。
// ポインタレシーバのメソッドはnilに対しても呼び出せるため、メソッド内でnilを扱えば「空のリスト」として自然に振る舞える。
func TestNilNodeLen(t *testing.T) {
	var list *Node
	if got := list.Len(); got != 0 {
		t.Errorf("(*Node)(nil).Len() = %d, want 0", got)
	}
}
