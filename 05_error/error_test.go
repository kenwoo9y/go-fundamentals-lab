package errorhandling

import (
	"errors"
	"strconv"
	"testing"
)

func newStore() *UserStore {
	return NewUserStore(map[int]string{1: "Alice"})
}

// TestFind はセンチネルエラーをerrors.Isで判別できることを確認する。
func TestFind(t *testing.T) {
	cases := []struct {
		name    string
		id      int
		want    string
		wantErr error
	}{
		{"found", 1, "Alice", nil},
		{"not found", 2, "", ErrNotFound},
		{"invalid", 0, "", ErrInvalidID},
	}
	for _, c := range cases {
		got, err := newStore().Find(c.id)
		if got != c.want || !errors.Is(err, c.wantErr) {
			t.Errorf("%s: Find(%d) = (%q, %v), want (%q, %v)", c.name, c.id, got, err, c.want, c.wantErr)
		}
	}
}

// TestSentinelIdentity はerrors.Newが呼び出しごとに別の値を返し、同じメッセージでも等しくならないことを確認する。
func TestSentinelIdentity(t *testing.T) {
	if errors.Is(errors.New("not found"), ErrNotFound) {
		t.Errorf("errors with the same message should not match")
	}
}

// TestFindUserNameWraps は%wでラップしたエラーから元のセンチネルエラーを判別でき、
// ==による比較では一致しなくなることを確認する。
func TestFindUserNameWraps(t *testing.T) {
	_, err := FindUserName(newStore(), 2)
	if err == nil {
		t.Fatal("FindUserName(2) returned nil error")
	}
	if got, want := err.Error(), "find user 2: not found"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("errors.Is(err, ErrNotFound) = false, want true")
	}
	if err == ErrNotFound { // ラップ後は==で比較できないことを示すため、意図的に==を使う
		t.Errorf("wrapped error should not be == ErrNotFound")
	}
	if errors.Unwrap(err) != ErrNotFound { // Unwrapで1段剥がすと元のエラーそのものが得られることを示す
		t.Errorf("errors.Unwrap(err) should return ErrNotFound")
	}
}

// TestFindUserNameOpaque は%vで埋め込んだエラーはメッセージは同じでも、元のエラーを判別できないことを確認する。
func TestFindUserNameOpaque(t *testing.T) {
	_, err := FindUserNameOpaque(newStore(), 2)
	if got, want := err.Error(), "find user 2: not found"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
	if errors.Is(err, ErrNotFound) {
		t.Errorf("errors.Is(err, ErrNotFound) = true, want false")
	}
}

// TestParseAge は独自エラー型をerrors.Asで取り出し、フィールドを参照できることを確認する。
func TestParseAge(t *testing.T) {
	if got, err := ParseAge("30"); got != 30 || err != nil {
		t.Errorf("ParseAge(\"30\") = (%d, %v), want (30, nil)", got, err)
	}

	_, err := ParseAge("200")
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("errors.As(err, *ValidationError) = false for %v", err)
	}
	if ve.Field != "age" || ve.Value != "200" {
		t.Errorf("ValidationError = %+v, want Field=age Value=200", ve)
	}
}

// TestParseAgeUnwrap はUnwrapを実装した独自エラー型を通して、内側の原因エラーまでたどれることを確認する。
func TestParseAgeUnwrap(t *testing.T) {
	_, err := ParseAge("abc")
	if !errors.Is(err, strconv.ErrSyntax) {
		t.Errorf("errors.Is(err, strconv.ErrSyntax) = false, want true: %v", err)
	}
	// errors.AsType（Go 1.26+）は型引数で取り出す型を指定でき、ポインタ変数を用意する必要がない
	ne, ok := errors.AsType[*strconv.NumError](err)
	if !ok || ne.Func != "Atoi" {
		t.Errorf("errors.AsType[*strconv.NumError] = (%v, %v), want Func=Atoi", ne, ok)
	}
}

// TestValidateUser はerrors.Joinでまとめた複数のエラーをそれぞれ判別でき、エラーが無ければnilになることを確認する。
func TestValidateUser(t *testing.T) {
	if err := ValidateUser("Alice", "30"); err != nil {
		t.Errorf("ValidateUser(valid) = %v, want nil", err)
	}

	err := ValidateUser("", "abc")
	if err == nil {
		t.Fatal("ValidateUser(invalid) returned nil")
	}
	want := "invalid name \"\"\ninvalid age \"abc\": strconv.Atoi: parsing \"abc\": invalid syntax"
	if got := err.Error(); got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
	if !errors.Is(err, strconv.ErrSyntax) {
		t.Errorf("joined error should contain strconv.ErrSyntax")
	}

	// Unwrap() []errorで各エラーを個別に取り出せる
	joined, ok := err.(interface{ Unwrap() []error }) // errors.Joinの戻り値が持つUnwrap() []errorを直接使うため
	if !ok {
		t.Fatal("joined error does not implement Unwrap() []error")
	}
	if n := len(joined.Unwrap()); n != 2 {
		t.Errorf("len(Unwrap()) = %d, want 2", n)
	}
}

// TestTypedNilInterface は型付きのnilポインタをerrorとして返すと、err != nilがtrueになってしまうことを確認する。
func TestTypedNilInterface(t *testing.T) {
	if err := validateBad(true); err == nil {
		t.Errorf("validateBad(true) == nil, but a typed nil is expected to be non-nil")
	}
	if err := validateGood(true); err != nil {
		t.Errorf("validateGood(true) = %v, want nil", err)
	}
}

// TestSafeDivide はpanicがrecoverでerrorに変換されることを確認する。
func TestSafeDivide(t *testing.T) {
	if got, err := SafeDivide(6, 3); got != 2 || err != nil {
		t.Errorf("SafeDivide(6, 3) = (%d, %v), want (2, nil)", got, err)
	}
	if _, err := SafeDivide(1, 0); err == nil {
		t.Errorf("SafeDivide(1, 0) returned nil error")
	}
}

// fakeWriteCloser はWriteとCloseで任意のエラーを返すテスト用のio.WriteCloser。
type fakeWriteCloser struct {
	writeErr, closeErr error
	closed             bool
}

func (f *fakeWriteCloser) Write(p []byte) (int, error) {
	if f.writeErr != nil {
		return 0, f.writeErr
	}
	return len(p), nil
}

func (f *fakeWriteCloser) Close() error {
	f.closed = true
	return f.closeErr
}

// TestWriteAndClose はWriteとCloseのどちらのエラーも捨てられずに返り、どの場合もCloseが呼ばれることを確認する。
func TestWriteAndClose(t *testing.T) {
	errWrite := errors.New("write failed")
	errClose := errors.New("close failed")

	cases := []struct {
		name               string
		writeErr, closeErr error
		wantErrs           []error
	}{
		{"ok", nil, nil, nil},
		{"write error", errWrite, nil, []error{errWrite}},
		{"close error", nil, errClose, []error{errClose}},
		{"both", errWrite, errClose, []error{errWrite, errClose}},
	}
	for _, c := range cases {
		w := &fakeWriteCloser{writeErr: c.writeErr, closeErr: c.closeErr}
		err := WriteAndClose(w, []byte("data"))
		if !w.closed {
			t.Errorf("%s: Close was not called", c.name)
		}
		if (err == nil) != (len(c.wantErrs) == 0) {
			t.Errorf("%s: err = %v, want errors %v", c.name, err, c.wantErrs)
		}
		for _, want := range c.wantErrs {
			if !errors.Is(err, want) {
				t.Errorf("%s: errors.Is(err, %v) = false", c.name, want)
			}
		}
	}
}
