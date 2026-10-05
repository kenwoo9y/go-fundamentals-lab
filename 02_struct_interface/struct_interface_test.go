package structinterface

import (
	"math"
	"testing"
)

func TestPointAdd(t *testing.T) {
	cases := []struct {
		p, other, want Point
	}{
		{Point{1, 2}, Point{3, 4}, Point{4, 6}},
		{Point{0, 0}, Point{0, 0}, Point{0, 0}},
		{Point{-1, -1}, Point{1, 1}, Point{0, 0}},
	}
	for _, c := range cases {
		if got := c.p.Add(c.other); got != c.want {
			t.Errorf("Point(%v).Add(%v) = %v, want %v", c.p, c.other, got, c.want)
		}
	}
}

func TestCounterIncrement(t *testing.T) {
	c := &Counter{}
	for i := 1; i <= 3; i++ {
		c.Increment()
		if got := c.Value(); got != i {
			t.Errorf("after %d Increment calls, Value() = %d, want %d", i, got, i)
		}
	}
}

func TestTotalArea(t *testing.T) {
	shapes := []Shape{
		Rectangle{Width: 2, Height: 3},
		Circle{Radius: 1},
	}
	want := 2*3 + math.Pi*1*1
	if got := TotalArea(shapes...); got != want {
		t.Errorf("TotalArea(...) = %v, want %v", got, want)
	}
}

func TestDogDescribe(t *testing.T) {
	d := Dog{Animal: Animal{Name: "Pochi"}, Breed: "Shiba"}
	want := "Pochi is an animal"
	if got := d.Describe(); got != want {
		t.Errorf("Dog.Describe() = %q, want %q", got, want)
	}
}

// triangle はこのテストファイルだけで定義する図形で、struct_interface.go側は一切変更していない。
// それでもArea() float64を実装しているだけでTotalAreaにそのまま渡せる。
// これはShapeが「振る舞い」にしか依存しないために、利用側で型を増やしても本体のコードが無修正で動くことを示す（拡張に対して開き、修正に対して閉じている）。
type triangle struct {
	base, height float64
}

func (t triangle) Area() float64 {
	return t.base * t.height / 2
}

func TestTotalArea_Extended(t *testing.T) {
	shapes := []Shape{
		Rectangle{Width: 2, Height: 3},
		Circle{Radius: 1},
		triangle{base: 4, height: 2},
	}
	want := 2*3 + math.Pi*1*1 + 4*2/2.0
	if got := TotalArea(shapes...); got != want {
		t.Errorf("TotalArea(...) = %v, want %v", got, want)
	}
}

// TestGreet はEmployeeとRobotという無関係な型が、どちらもName() stringというシグネチャを満たすだけでNamedとして扱えることを確認する（構造的部分型）。
func TestGreet(t *testing.T) {
	cases := []struct {
		name Named
		want string
	}{
		{Employee{FullName: "Alice"}, "Hello, Alice"},
		{Robot{ID: "42"}, "Hello, Unit-42"},
	}
	for _, c := range cases {
		if got := Greet(c.name); got != c.want {
			t.Errorf("Greet(%v) = %q, want %q", c.name, got, c.want)
		}
	}
}

// fakeStorage はテストのためだけに存在する、メモリ上で完結するStorageの実装。
// Save自身は一切変更せずに、本番用の実装(DBなど)の代わりにこれを差し替えられる——これがインターフェースによる依存注入とテスト容易性の価値を示す。
type fakeStorage struct {
	data map[string]string
}

func (f *fakeStorage) Set(key, value string) {
	f.data[key] = value
}

func TestSave(t *testing.T) {
	f := &fakeStorage{data: map[string]string{}}
	Save(f, "name", "gopher")
	if got := f.data["name"]; got != "gopher" {
		t.Errorf("after Save, data[%q] = %q, want %q", "name", got, "gopher")
	}
}
