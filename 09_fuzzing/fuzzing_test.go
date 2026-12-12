package fuzzing

// ファズテストはFuzzで始まり*testing.Fを受け取る関数で、次の2つの方法で実行される。
//   - go test（-fuzzなし）: f.Addで与えたシードと、testdata/fuzz/FuzzXxx/に保存されたコーパスだけを入力として、通常のテストと同じく実行する
//   - go test -fuzz FuzzXxx: シードを出発点に入力を変異させ続け、失敗する入力が見つかるか-fuzztimeに達するまで実行する
//
// 失敗する入力が見つかると、go testはそれをできるだけ小さく縮小（minimize）してから testdata/fuzz/FuzzXxx/ に保存する。
// このファイルをリポジトリにコミットすれば、以後は-fuzzなしのgo testでも毎回その入力が試される回帰テストになる。
// 失敗しなかった入力のうち新しい分岐を通ったものは、$GOCACHE/fuzz に蓄積され、次回のファジングの出発点になる（コミットはしない）。
//
// f.Fuzzに渡す関数の引数（*testing.Tの後）に使える型は、[]byte, string, bool, byte, rune, float32/64, int/int8〜64, uint/uint8〜64に限られる。
// 同じ入力に対しては常に同じ結果になるように書き、時刻・乱数・グローバルな状態に依存させない。引数のスライスは保持したり書き換えたりしない。

import (
	"bytes"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

// ---- 往復の性質 ----

// FuzzRLERoundTrip は任意のバイト列について、符号化してから復号すると元に戻ることを確認する。
// f.Addのシードには、境界になりそうな入力（空・255個と256個の連続・値の切り替わり）を入れておく。
// シードはファジングの出発点になるだけでなく、-fuzzなしのgo testでもそのまま実行される。
func FuzzRLERoundTrip(f *testing.F) {
	f.Add([]byte(nil))
	f.Add([]byte("a"))
	f.Add([]byte("aaabccdddd"))
	f.Add(bytes.Repeat([]byte{0}, 255))
	f.Add(bytes.Repeat([]byte{0xff}, 256))

	f.Fuzz(func(t *testing.T, data []byte) {
		enc := RLEEncode(data)
		dec, err := RLEDecode(enc)
		if err != nil {
			t.Fatalf("RLEDecode(RLEEncode(%q)) error = %v", data, err)
		}
		if !bytes.Equal(dec, data) {
			t.Fatalf("round trip mismatch: %q -> %q -> %q", data, enc, dec)
		}
		// 符号化の結果は、入力の2倍を超えない（全ての隣り合う値が異なる場合が最悪）
		if len(enc) > 2*len(data) {
			t.Errorf("len(enc) = %d, want <= %d", len(enc), 2*len(data))
		}
	})
}

// ---- 異常終了しないこと ----

// FuzzRLEDecode は任意のバイト列を復号しても、panicせずに結果かエラーを返すことを確認する。
// 外部から来たデータを解釈する処理（パーサ・デコーダ）は、ファジングが最も効果を発揮する対象である。
// 期待値が分からなくても、panicしないこと・エラーの種類・出力の大きさの上限といった性質は確かめられる。
func FuzzRLEDecode(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte{3, 'a'})
	f.Add([]byte{0, 'a'})    // 回数0
	f.Add([]byte{1, 'a', 2}) // 奇数長
	f.Add([]byte{255, 'x', 255, 'x'})

	f.Fuzz(func(t *testing.T, enc []byte) {
		dec, err := RLEDecode(enc)
		if err != nil {
			if !errors.Is(err, ErrCorrupt) {
				t.Fatalf("RLEDecode(%v) error = %v, want %v", enc, err, ErrCorrupt)
			}
			return
		}
		if limit := len(enc) / 2 * maxRun; len(dec) > limit {
			t.Fatalf("len(dec) = %d, want <= %d", len(dec), limit)
		}
		// 符号化の結果は1通りとは限らない（{1,'a',1,'a'}も{2,'a'}も"aa"になる）ため、RLEEncode(dec) == enc は成り立たない。
		// 成り立つのは「表す内容が同じ」ことなので、もう一度往復させて比較する
		again, err := RLEDecode(RLEEncode(dec))
		if err != nil || !bytes.Equal(again, dec) {
			t.Fatalf("re-encode mismatch: %q -> (%q, %v)", dec, again, err)
		}
	})
}

// ---- 不変条件 ----

// FuzzTruncate は任意の文字列と長さについて、切り詰めの結果が満たすべき性質を確認する。
// 引数は複数でもよく、ファジングではそれぞれが独立に変異する。シードもf.Addに同じ順・同じ型で与える。
func FuzzTruncate(f *testing.F) {
	f.Add("hello", 3)
	f.Add("こんにちは", 4) // 3バイトの文字の途中
	f.Add("a😀b", 2)   // 4バイトの文字の途中
	f.Add("", 0)
	f.Add("abc", -1)
	f.Add("\xff\x80\x80", 2) // 不正なUTF-8

	f.Fuzz(func(t *testing.T, s string, n int) {
		got := Truncate(s, n)
		if !strings.HasPrefix(s, got) {
			t.Fatalf("Truncate(%q, %d) = %q, not a prefix", s, n, got)
		}
		if len(got) > max(n, 0) {
			t.Fatalf("Truncate(%q, %d) = %q, len %d > %d", s, n, got, len(got), n)
		}
		if len(s) <= n && got != s {
			t.Fatalf("Truncate(%q, %d) = %q, want unchanged", s, n, got)
		}
		// 入力が有効なUTF-8の場合に限って成り立つ性質は、条件を満たさない入力では確認を省く
		if !utf8.ValidString(s) {
			return
		}
		if !utf8.ValidString(got) {
			t.Fatalf("Truncate(%q, %d) = %q, invalid UTF-8", s, n, got)
		}
		// 削りすぎていないこと。戻るのは1文字の途中からなので、失うのは最大でUTFMax-1バイト
		if n > 0 && len(s) > n && len(got) < n-(utf8.UTFMax-1) {
			t.Fatalf("Truncate(%q, %d) = %q, cut too much", s, n, got)
		}
	})
}

// ---- 差分の性質 ----

// decimalPattern はParseIntが受け付ける構文。構文の判定だけを、実装とは独立した素朴な方法（正規表現）で行うための基準。
var decimalPattern = regexp.MustCompile(`^[+-]?[0-9]+$`)

// errKind はエラーを、比較できる種類に変換する。
func errKind(err error) string {
	switch {
	case err == nil:
		return "ok"
	case errors.Is(err, ErrSyntax):
		return "syntax"
	case errors.Is(err, ErrRange):
		return "range"
	default:
		return "other: " + err.Error()
	}
}

// FuzzParseInt は独自のParseIntが、標準ライブラリのstrconv.ParseIntと同じ値を返すことを確認する（差分テスト）。
// 正しい答えを知っている別の実装があれば、それ自体を期待値として使える。
// 最適化した実装と素朴な実装、新旧の実装の比較にも同じ考え方が使える。
//
// 差分テストで不一致が見つかったら、どちらが正しいかを考える。相手の実装の癖であれば、そこまで合わせる必要は無い。
// ここではエラーの種類について、strconvが入力によってErrRangeとErrSyntaxのどちらも返し得ることがファジングで分かった。
// そのため値はstrconvと比較し、エラーの種類は「構文が正しければ範囲エラー、そうでなければ構文エラー」という仕様で確認する。
//
// testdata/fuzz/FuzzParseInt/ には、そのとき見つかった入力（ファイル名はgo testが付けたハッシュ）と、
// 手で追加したint64の最小値（min-int64）を置いてある。どちらも-fuzzなしのgo testで、シードと一緒に毎回実行される。
func FuzzParseInt(f *testing.F) {
	for _, s := range []string{
		"0", "42", "-42", "+7", "007",
		"", "+", "-", "--1", "1_000", " 1", "1e3", "0x10",
		"9223372036854775807", "9223372036854775808",
		"-9223372036854775809", "99999999999999999999", "99999999999999999999A",
	} {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, s string) {
		got, err := ParseInt(s)
		want, wantErr := strconv.ParseInt(s, 10, 64)

		wantKind := "ok"
		switch {
		case !decimalPattern.MatchString(s):
			wantKind = "syntax"
		case wantErr != nil: // 構文が正しいのにstrconvが失敗するのは、範囲外の場合だけ
			wantKind = "range"
		}
		if errKind(err) != wantKind {
			t.Fatalf("ParseInt(%q) error = %v, want %s (strconv.ParseInt error = %v)", s, err, wantKind, wantErr)
		}
		if err != nil {
			return // エラー時の値はstrconvでは範囲の端の値になるなど実装ごとに異なるため、比較しない
		}
		if got != want {
			t.Fatalf("ParseInt(%q) = %d, strconv.ParseInt = %d", s, got, want)
		}
		// 解析できた値は、標準ライブラリで文字列に戻してから解析しても同じ値になる（往復の性質との組み合わせ）
		if again, err := ParseInt(strconv.FormatInt(got, 10)); err != nil || again != got {
			t.Fatalf("ParseInt(FormatInt(%d)) = (%d, %v)", got, again, err)
		}
	})
}

// ---- 通常のテストとの併用 ----

// TestTruncateExamples は具体的な期待値をテーブル駆動で確認する。
// ファジングで確かめられるのは性質だけなので、「どこで切れるべきか」という仕様そのものは、例を挙げるテストで固定する。
func TestTruncateExamples(t *testing.T) {
	cases := []struct {
		s    string
		n    int
		want string
	}{
		{"hello", 3, "hel"},
		{"hello", 10, "hello"},
		{"こんにちは", 4, "こ"},
		{"こんにちは", 6, "こん"},
		{"a😀b", 4, "a"},
		{"a😀b", 5, "a😀"},
		{"abc", 0, ""},
	}
	for _, c := range cases {
		if got := Truncate(c.s, c.n); got != c.want {
			t.Errorf("Truncate(%q, %d) = %q, want %q", c.s, c.n, got, c.want)
		}
	}
}

// TestRLEEncodeExamples は符号化の形式そのものを、具体例で確認する。
func TestRLEEncodeExamples(t *testing.T) {
	cases := []struct {
		in   []byte
		want []byte
	}{
		{nil, nil},
		{[]byte("aaab"), []byte{3, 'a', 1, 'b'}},
		{bytes.Repeat([]byte("x"), 256), []byte{255, 'x', 1, 'x'}},
	}
	for _, c := range cases {
		if got := RLEEncode(c.in); !bytes.Equal(got, c.want) {
			t.Errorf("RLEEncode(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}
