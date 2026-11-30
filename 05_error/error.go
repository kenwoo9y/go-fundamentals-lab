// Package errorhandling はGoのエラー処理を扱う。
// 構文（if err != nil）そのものよりも、「エラーはただの値（errorインターフェースを満たす値）である」という前提の上で、
// 呼び出し元がエラーを「どう判別するか」（センチネルエラー・独自エラー型・ラップ）と、その設計上の選択を中心に扱う。
package errorhandling

import (
	"errors"
	"fmt"
	"io"
	"strconv"
)

// ---- センチネルエラー ----

// ErrNotFound はユーザーが見つからないことを表すセンチネルエラー。
// パッケージレベルの変数として公開し、呼び出し元はerrors.Is(err, ErrNotFound)で判別する。
// errors.Newは呼び出すたびに別の値を返すため、同じメッセージでも==では一致しない。比較できるのは同一の変数だけである。
var ErrNotFound = errors.New("not found")

// ErrInvalidID はIDが不正であることを表すセンチネルエラー。
var ErrInvalidID = errors.New("invalid id")

// UserStore はIDから名前を引くための簡易ストア。
type UserStore struct {
	users map[int]string
}

// NewUserStore はusersを持つUserStoreを返す。
func NewUserStore(users map[int]string) *UserStore {
	return &UserStore{users: users}
}

// Find はidのユーザー名を返す。見つからなければErrNotFoundを返す。
// エラーを返す場合、他の戻り値はゼロ値にするのが慣習で、呼び出し元はerrがnilでない限り他の戻り値を使わない。
func (s *UserStore) Find(id int) (string, error) {
	if id <= 0 {
		return "", ErrInvalidID
	}
	name, ok := s.users[id]
	if !ok {
		return "", ErrNotFound
	}
	return name, nil
}

// ---- ラップ ----

// FindUserName はidのユーザー名を返す。失敗した場合は文脈（操作とID）を付けてエラーをラップする。
// %wでラップすると元のエラーがエラーチェーンに残るため、呼び出し元はerrors.Is/errors.Asで元のエラーを判別できる。
// 一方%vで埋め込むとメッセージ文字列になるだけで、元のエラーとの関係は失われる。
// どちらを使うかは「元のエラーを自分のAPIの一部として公開するか」という設計判断である。
func FindUserName(s *UserStore, id int) (string, error) {
	name, err := s.Find(id)
	if err != nil {
		return "", fmt.Errorf("find user %d: %w", id, err)
	}
	return name, nil
}

// FindUserNameOpaque はFindUserNameと同様だが、%vでエラーを埋め込むため元のエラーを隠蔽する。
// 呼び出し元はメッセージは読めるが、errors.Is(err, ErrNotFound)はfalseになる。
// 内部実装の詳細（使っているライブラリのエラー型など）を呼び出し元に依存させたくない場合に使う。
func FindUserNameOpaque(s *UserStore, id int) (string, error) {
	name, err := s.Find(id)
	if err != nil {
		return "", fmt.Errorf("find user %d: %v", id, err)
	}
	return name, nil
}

// ---- 独自エラー型 ----

// ValidationError は入力値の検証エラーを表す。
// センチネルエラーは「何が起きたか」しか伝えられないが、独自のエラー型にすると
// どのフィールドが・なぜ不正だったかという構造化された情報を呼び出し元に渡せる。
type ValidationError struct {
	Field string
	Value string
	Err   error // 原因となったエラー（strconvのエラーなど）。nilでもよい
}

// Error はerrorインターフェースを満たす。
// ポインタレシーバで定義しているため、errorとして扱えるのは*ValidationErrorであり、errors.Asでも*ValidationErrorを指定する。
func (e *ValidationError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("invalid %s %q: %v", e.Field, e.Value, e.Err)
	}
	return fmt.Sprintf("invalid %s %q", e.Field, e.Value)
}

// Unwrap は原因となったエラーを返す。
// Unwrapを実装すると、errors.Is/errors.Asがこのエラーの内側までたどれるようになる。
func (e *ValidationError) Unwrap() error {
	return e.Err
}

// ParseAge は文字列sを年齢として解釈する。数値でない、または0〜150の範囲外なら*ValidationErrorを返す。
func ParseAge(s string) (int, error) {
	age, err := strconv.Atoi(s)
	if err != nil {
		return 0, &ValidationError{Field: "age", Value: s, Err: err}
	}
	if age < 0 || age > 150 {
		return 0, &ValidationError{Field: "age", Value: s}
	}
	return age, nil
}

// ---- 複数のエラー ----

// ValidateUser はnameとageを検証し、すべての検証エラーをまとめて返す。
// 最初のエラーで止めずに全件を報告したい場合はerrors.Joinでまとめる。
// errors.Joinはnilを無視し、すべてnilならnilを返すため、検証結果をそのまま渡せる。
// まとめたエラーに対してもerrors.Is/errors.Asは内側の各エラーを探索する。
func ValidateUser(name, age string) error {
	var nameErr error
	if name == "" {
		nameErr = &ValidationError{Field: "name", Value: name}
	}
	_, ageErr := ParseAge(age)
	return errors.Join(nameErr, ageErr)
}

// ---- nilインターフェースの落とし穴 ----

// validateBad はエラーが無い場合も型付きのnilポインタをerrorとして返してしまう誤った実装。
// インターフェース値は(型, 値)の組であり、(*ValidationError, nil)は「型を持つ」ためnilインターフェースとは等しくない。
// その結果、呼び出し元の err != nil がtrueになってしまう。
func validateBad(ok bool) error {
	var e *ValidationError
	if !ok {
		e = &ValidationError{Field: "x"}
	}
	return e
}

// validateGood は正しい実装。エラーが無い場合は具体型の変数を経由せず、リテラルのnilを返す。
func validateGood(ok bool) error {
	if !ok {
		return &ValidationError{Field: "x"}
	}
	return nil
}

// ---- panicからerrorへの変換 ----

// SafeDivide はa/bを計算する。0除算によるpanicをrecoverしてerrorに変換する。
// Goではpanicはプログラムのバグなど「回復を想定しない」状況のためのもので、通常の失敗はerrorで返す。
// recoverはdeferされた関数の中でのみ効果があり、名前付き戻り値を書き換えることで呼び出し元にエラーを返せる。
// （実際には事前にb == 0を確認すべきであり、これはpanic/recoverの仕組みを示すための例である）
func SafeDivide(a, b int) (result int, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("recovered: %v", r)
		}
	}()
	return a / b, nil
}

// ---- deferとエラー ----

// WriteAndClose はwにdataを書き込んでからCloseする。書き込みとCloseのエラーを両方とも呼び出し元に返す。
// defer w.Close() と書くとCloseのエラーが捨てられる。ファイルへの書き込みではCloseの時点で初めて
// フラッシュの失敗が分かることもあるため、名前付き戻り値とdeferを組み合わせてCloseのエラーも返す。
func WriteAndClose(w io.WriteCloser, data []byte) (err error) {
	defer func() {
		err = errors.Join(err, w.Close())
	}()
	_, err = w.Write(data)
	return err
}
