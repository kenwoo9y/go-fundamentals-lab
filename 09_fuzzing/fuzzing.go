// Package fuzzing はGoのファジングを扱う。
// ファジングは、ランダムに変異させた入力を大量に与えて、人が思いつかない入力で起きる不具合（panic・誤った結果）を探す手法。
// テーブル駆動テストが「この入力ならこの出力」という個別の例を確かめるのに対し、ファジングでは入力ごとの期待値を書けないため、
// 「どんな入力でも成り立つ性質（プロパティ）」を書く。代表的な性質は次のとおり。
//   - 往復（round-trip）: Decode(Encode(x)) == x
//   - 不変条件: 結果の長さが上限を超えない、結果が常に有効なUTF-8である、など
//   - 差分（differential）: 信頼できる別の実装（標準ライブラリなど）と結果が一致する
//   - 異常終了しない: 不正な入力に対しても、panicせずにエラーを返す
//
// このファイルでは、外部から来るバイト列や文字列を扱い、境界での不具合が起きやすい関数を題材として用意する。
//
// 実行例（-fuzzには1つのパッケージの1つのファズテストだけを指定できる）:
//
//	go test ./09_fuzzing                                          # シードとtestdata/fuzzのコーパスだけを通常のテストとして実行
//	go test ./09_fuzzing -run '^$' -fuzz '^FuzzParseInt$' -fuzztime 30s  # 30秒間ファジングする
package fuzzing

import (
	"errors"
	"unicode/utf8"
)

// ---- ランレングス符号化（往復の性質） ----

// ErrCorrupt は符号化されたデータが壊れていることを表す。
var ErrCorrupt = errors.New("rle: corrupt data")

// maxRun は1組で表せる連続の最大数。回数を1バイトで表すため255まで。
const maxRun = 255

// RLEEncode はdataを(回数, 値)の2バイトの組の並びに符号化する。256個以上続く値は複数の組に分ける。
// 「255個ちょうど」「256個」「空」のような境界で誤りやすく、往復の性質を確かめるファジングが向いている。
func RLEEncode(data []byte) []byte {
	var out []byte
	for i := 0; i < len(data); {
		v := data[i]
		n := 1
		for i+n < len(data) && data[i+n] == v && n < maxRun {
			n++
		}
		out = append(out, byte(n), v)
		i += n
	}
	return out
}

// RLEDecode はRLEEncodeで符号化されたencを復号する。長さが奇数の場合や、回数が0の組がある場合はErrCorruptを返す。
// 復号は外部から来たデータを受け取る側なので、どんなバイト列を与えられてもpanicしてはならない。
// 出力は入力の最大127.5倍になる。上限の無い形式では、小さな入力で巨大なメモリを確保させる攻撃（解凍爆弾）に注意する。
func RLEDecode(enc []byte) ([]byte, error) {
	if len(enc)%2 != 0 {
		return nil, ErrCorrupt
	}
	var out []byte
	for i := 0; i < len(enc); i += 2 {
		n, v := int(enc[i]), enc[i+1]
		if n == 0 {
			return nil, ErrCorrupt
		}
		for range n {
			out = append(out, v)
		}
	}
	return out, nil
}

// ---- UTF-8を壊さない切り詰め（不変条件） ----

// Truncate はsを長さn「バイト」以下に切り詰める。マルチバイト文字の途中では切らず、その文字の手前で切る。
// 単純なs[:n]では文字の途中で切れて不正なUTF-8が生まれる。英数字だけの例では気づけず、ファジングで見つかる典型的な不具合。
// nが0以下なら空文字を返す。sが不正なUTF-8を含む場合も、結果がsの先頭部分でn バイト以下であることは保証する。
func Truncate(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if len(s) <= n {
		return s
	}
	// s[n]が文字の先頭バイトなら、そこで切れば直前の文字は完結している。そうでなければ、文字の先頭まで戻る
	i := n
	for i > 0 && !utf8.RuneStart(s[i]) {
		i--
	}
	return s[:i]
}

// ---- 整数の解析（差分の性質） ----

// ErrSyntax は数値の表記が不正であることを表す。
var ErrSyntax = errors.New("invalid syntax")

// ErrRange は値がint64の範囲を超えることを表す。
var ErrRange = errors.New("value out of range")

// ParseInt は10進数の文字列をint64に変換する。先頭に符号（+か-）を1つだけ付けられる。
// strconv.ParseInt(s, 10, 64)と同じ値を返すことを目指した独自の実装で、ファジングでは標準ライブラリとの差分を検証する。
// 負の側は正の側より1つ広い（-9223372036854775808は表せるが+9223372036854775808は表せない）ため、上限を符号ごとに分ける。
//
// 範囲外でかつ不正な文字も含む場合は、常にErrSyntaxを返す（構文の誤りを優先する）。
// strconv.ParseIntはこの場合、uint64を超えた時点で打ち切るかどうかでErrRangeとErrSyntaxのどちらも返し得る。
// この違いは差分ファジングで見つかったもので、標準ライブラリの癖には合わせず、一貫した仕様を選んだ。
func ParseInt(s string) (int64, error) {
	if s == "" {
		return 0, ErrSyntax
	}
	neg := false
	if s[0] == '+' || s[0] == '-' {
		neg = s[0] == '-'
		s = s[1:]
		if s == "" {
			return 0, ErrSyntax
		}
	}

	limit := uint64(1<<63 - 1)
	if neg {
		limit = 1 << 63
	}
	var n uint64
	overflow := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return 0, ErrSyntax
		}
		if overflow {
			continue // 範囲外と分かった後も、構文の誤りが無いかは最後まで確認する
		}
		d := uint64(c - '0')
		// n*10+d > limit を、オーバーフローさせずに判定する
		if n > (limit-d)/10 {
			overflow = true
			continue
		}
		n = n*10 + d
	}
	if overflow {
		return 0, ErrRange
	}
	if neg {
		// n == 1<<63 のとき、int64(n)は-1<<63になり、その符号反転も-1<<63のままなので正しい
		return -int64(n), nil
	}
	return int64(n), nil
}
