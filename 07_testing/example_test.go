// テストファイルのパッケージ名を「_test」付きにすると、別パッケージとして公開APIだけを使う外部テストになる。
// Exampleで始まる関数は、go testで実行されて標準出力が「// Output:」の内容と一致するかが検証され、さらにgo docに使用例として表示される。
// 命名規則はExample（パッケージ）、ExampleF（関数F）、ExampleT_M（型TのメソッドM）で、_suffixを付けて複数の例を並べられる。
package testable_test

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	testable "github.com/kenwoo9y/go-fundamentals-lab/07_testing"
)

func ExampleParseSize() {
	for _, s := range []string{"512", "10KB", "3MB", "1.5MB"} {
		n, err := testable.ParseSize(s)
		if errors.Is(err, testable.ErrInvalidSize) {
			fmt.Println(s, "-> invalid")
			continue
		}
		fmt.Println(s, "->", n)
	}
	// Output:
	// 512 -> 512
	// 10KB -> 10240
	// 3MB -> 3145728
	// 1.5MB -> invalid
}

func ExampleGreeter_Greet() {
	clock := testable.ClockFunc(func() time.Time {
		return time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	})
	fmt.Println(testable.NewGreeter(clock).Greet("Gopher"))
	// Output: Good morning, Gopher
}

func ExampleWriteReport() {
	counts, err := testable.CountWords(strings.NewReader("to be or not to be"))
	if err != nil {
		panic(err)
	}
	if err := testable.WriteReport(os.Stdout, counts); err != nil {
		panic(err)
	}
	// Output:
	//     2 be
	//     2 to
	//     1 not
	//     1 or
}
