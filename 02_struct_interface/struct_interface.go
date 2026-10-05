// Package structinterface はGoの構造体とインターフェースを扱う。
// 構造体では値/ポインタレシーバと埋め込みを、インターフェースでは使い方（syntax）ではなく
// 「振る舞いによる依存の切り離し」という設計意図（ポリモーフィズム、構造的部分型、依存の注入）を中心に扱う。
package structinterface

import "math"

// Point は2次元座標を表す。
type Point struct {
	X, Y int
}

// Add はpとotherを足し合わせた新しいPointを返す（値レシーバ、非破壊）。
func (p Point) Add(other Point) Point {
	return Point{X: p.X + other.X, Y: p.Y + other.Y}
}

// Counter はインクリメント可能なカウンタ。
type Counter struct {
	count int
}

// Increment はカウンタを1増やす（ポインタレシーバ、呼び出し元の値を変更する）。
func (c *Counter) Increment() {
	c.count++
}

// Value は現在のカウンタ値を返す。
func (c *Counter) Value() int {
	return c.count
}

// Shape は「面積を計算できる」という振る舞いだけを要求するインターフェース。
// RectangleとCircleは互いに無関係な構造体だが、Area() float64を持つという一点だけでShapeとして扱える。
// TotalAreaはShapeの正体（何であるか）を一切知らず、Area()という振る舞い（何ができるか）にしか依存しない。
// この依存の切り離しにより、新しい図形（Triangleなど）を追加してもTotalArea自体は修正無しで動く（拡張に対して開き、修正に対して閉じている）。
type Shape interface {
	Area() float64
}

// Rectangle は長方形を表す。
type Rectangle struct {
	Width, Height float64
}

// Area はRectangleの面積を返す。
func (r Rectangle) Area() float64 {
	return r.Width * r.Height
}

// Circle は円を表す。
type Circle struct {
	Radius float64
}

// Area はCircleの面積を返す。
func (c Circle) Area() float64 {
	return math.Pi * c.Radius * c.Radius
}

// TotalArea は与えられたShapeすべての面積の合計を返す。
// 呼び出し元がどんな具体型を渡すかはTotalAreaの関心の外にある。
func TotalArea(shapes ...Shape) float64 {
	total := 0.0
	for _, s := range shapes {
		total += s.Area()
	}
	return total
}

// Named は「名前を返せる」という1メソッドだけの振る舞いを要求するインターフェース。
type Named interface {
	Name() string
}

// Employee は社員を表す。
type Employee struct {
	FullName string
}

// Name はEmployeeの表示名を返す。
func (e Employee) Name() string {
	return e.FullName
}

// Robot はロボットを表す。EmployeeとはフィールドもメソッドIDも共有しない無関係な型。
type Robot struct {
	ID string
}

// Name はRobotの表示名を返す。
func (r Robot) Name() string {
	return "Unit-" + r.ID
}

// Greet はnの名前を使って挨拶文を返す。
// EmployeeとRobotは継承や共通の基底型を持たない無関係な型だが、どちらもName() stringというシグネチャを偶然満たしているだけでNamedとして渡せる。
// Goのインターフェースは「この型はNamedを実装する」という宣言を要求しない（構造的部分型）。
// そのためNamedは型を作る側ではなく、Greetという利用する側（consumer）が「自分が必要とする最小の振る舞い」として定義できる。
func Greet(n Named) string {
	return "Hello, " + n.Name()
}

// Storage はキーと値を保存できるという1メソッドだけの振る舞いを要求するインターフェース。
type Storage interface {
	Set(key, value string)
}

// Save はkeyとvalueをsに保存する。
// Saveは実際の保存先（DB、ファイル、メモリ…）を一切知らず、Set(string, string)という振る舞いにしか依存しない。
// 本番コードでは実データベースを実装したStorageを渡し、テストではメモリ上で完結する偽物を渡せる。
// Save自身のコードは変更不要であり、これがインターフェースによる「依存の注入」とテスト容易性の価値。
func Save(s Storage, key, value string) {
	s.Set(key, value)
}

// Animal は名前を持つ動物の基本情報を表す。
type Animal struct {
	Name string
}

// Describe はAnimalの説明文を返す。
func (a Animal) Describe() string {
	return a.Name + " is an animal"
}

// Dog はAnimalを埋め込み、犬種情報を追加した構造体。
// 埋め込みによりDog.Describe()が呼び出し可能になる（メソッドの昇格）。
type Dog struct {
	Animal
	Breed string
}
