package testable

// テストファイルを実装と同じパッケージ（testable）にすると、非公開の識別子も含めて内部から検証できる（ホワイトボックステスト）。
// 公開APIだけを利用者の視点で検証したい場合は、example_test.goのようにtestable_testパッケージに置く（ブラックボックステスト）。

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"testing/iotest"
	"time"
)

// update はゴールデンファイルを現在の出力で更新するためのフラグ。go test ./07_testing -update で実行する。
var update = flag.Bool("update", false, "update golden files")

// ---- テーブル駆動テストとサブテスト ----

// TestParseSize は正常系・境界・異常系を1つのテーブルにまとめて検証する。
// t.Runでケースごとにサブテストにすると、失敗したケースの名前が表示され、go test -run 'TestParseSize/overflow' のように個別に実行できる。
func TestParseSize(t *testing.T) {
	cases := []struct {
		name    string
		in      string
		want    int64
		wantErr error
	}{
		{"bytes", "512", 512, nil},
		{"zero", "0", 0, nil},
		{"B suffix", "512B", 512, nil},
		{"KB", "10KB", 10 << 10, nil},
		{"MB", "3MB", 3 << 20, nil},
		{"GB", "1GB", 1 << 30, nil},
		{"max", "9223372036854775807", 1<<63 - 1, nil},
		{"empty", "", 0, ErrInvalidSize},
		{"unit only", "KB", 0, ErrInvalidSize},
		{"negative", "-1KB", 0, ErrInvalidSize},
		{"lowercase unit", "10kb", 0, ErrInvalidSize},
		{"fraction", "1.5MB", 0, ErrInvalidSize},
		{"overflow", "8589934592GB", 0, ErrInvalidSize}, // 2^33 * 2^30 = 2^63
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// 並列に実行してよいサブテストはt.Parallelを呼ぶ。Go 1.22以降はループ変数cがイテレーションごとに別の変数になるため、コピーは不要
			t.Parallel()
			got, err := ParseSize(c.in)
			if !errors.Is(err, c.wantErr) {
				t.Fatalf("ParseSize(%q) error = %v, want %v", c.in, err, c.wantErr)
			}
			if got != c.want {
				t.Errorf("ParseSize(%q) = %d, want %d", c.in, got, c.want)
			}
		})
	}
}

// ---- 時刻の注入 ----

// fixedClock は常にhour:minを返すClockを返す。
func fixedClock(hour, minute int) Clock {
	return ClockFunc(func() time.Time {
		return time.Date(2026, 1, 1, hour, minute, 0, 0, time.UTC)
	})
}

// TestGreet は時間帯の境界の前後を、時刻を固定して検証する。実際の時刻に依存しないため、いつ実行しても同じ結果になる。
func TestGreet(t *testing.T) {
	cases := []struct {
		hour, minute int
		want         string
	}{
		{4, 59, "Good evening, Gopher"},
		{5, 0, "Good morning, Gopher"},
		{11, 59, "Good morning, Gopher"},
		{12, 0, "Good afternoon, Gopher"},
		{17, 59, "Good afternoon, Gopher"},
		{18, 0, "Good evening, Gopher"},
		{0, 0, "Good evening, Gopher"},
	}
	for _, c := range cases {
		t.Run(fmt.Sprintf("%02d:%02d", c.hour, c.minute), func(t *testing.T) {
			t.Parallel()
			g := NewGreeter(fixedClock(c.hour, c.minute))
			if got := g.Greet("Gopher"); got != c.want {
				t.Errorf("Greet() = %q, want %q", got, c.want)
			}
		})
	}
}

// TestGreetUsesClockOnEachCall は時刻を呼び出しのたびに取得していること（生成時に固定していないこと）を確認する。
func TestGreetUsesClockOnEachCall(t *testing.T) {
	now := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	g := NewGreeter(ClockFunc(func() time.Time { return now }))
	if got := g.Greet("A"); got != "Good morning, A" {
		t.Errorf("Greet() at 9:00 = %q", got)
	}
	now = now.Add(12 * time.Hour)
	if got := g.Greet("A"); got != "Good evening, A" {
		t.Errorf("Greet() at 21:00 = %q", got)
	}
}

// ---- 入出力の抽象化 ----

// TestCountWords は読み込みの区切り方に関わらず同じ結果になることを、testing/iotestのReaderで確認する。
// 実際のファイルやネットワークは一度に全部を返すとは限らないため、1バイトずつ・半分ずつ返すReaderでも検証しておく。
func TestCountWords(t *testing.T) {
	const text = "the quick brown fox\njumps over The lazy dog\n\tthe END"
	want := map[string]int{
		"the": 3, "quick": 1, "brown": 1, "fox": 1, "jumps": 1,
		"over": 1, "lazy": 1, "dog": 1, "end": 1,
	}
	readers := map[string]func(io.Reader) io.Reader{
		"whole":    func(r io.Reader) io.Reader { return r },
		"one byte": iotest.OneByteReader,
		"half":     iotest.HalfReader,
		"data+EOF": iotest.DataErrReader, // 最後のデータと同時にEOFを返す
	}
	for name, wrap := range readers {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := CountWords(wrap(strings.NewReader(text)))
			if err != nil {
				t.Fatalf("CountWords() error = %v", err)
			}
			if !maps.Equal(got, want) {
				t.Errorf("CountWords() = %v, want %v", got, want)
			}
		})
	}
}

// TestCountWordsReadError は読み込みの失敗がラップされて返ることを確認する。
func TestCountWordsReadError(t *testing.T) {
	errRead := errors.New("disk failure")
	r := io.MultiReader(strings.NewReader("hello "), iotest.ErrReader(errRead))
	if _, err := CountWords(r); !errors.Is(err, errRead) {
		t.Errorf("CountWords() error = %v, want %v", err, errRead)
	}
}

// ---- ゴールデンファイル ----

// TestWriteReport は出力を、testdata/に置いた期待値のファイル（ゴールデンファイル）と比較する。
// 長い出力をコードに直書きせずに済み、意図した変更で出力が変わったときは-updateで更新して差分をレビューできる。
// testdataという名前のディレクトリはgoツールにパッケージとして扱われないため、テスト用のデータ置き場として使われる。
func TestWriteReport(t *testing.T) {
	counts := map[string]int{"go": 3, "test": 5, "table": 3, "fuzz": 1, "bench": 1, "golden": 2}
	golden := filepath.Join("testdata", "report.golden")

	var buf bytes.Buffer
	if err := WriteReport(&buf, counts); err != nil {
		t.Fatalf("WriteReport() error = %v", err)
	}
	if *update {
		if err := os.WriteFile(golden, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("read golden file (run with -update to create it): %v", err)
	}
	if got := buf.String(); got != string(want) {
		t.Errorf("WriteReport() mismatch\ngot:\n%s\nwant:\n%s", got, want)
	}
}

// TestWriteReportDeterministic はmapの反復順に左右されず、毎回同じ出力になることを確認する。
// 反復順はランダムなので、1回の比較では偶然一致することがある。繰り返して検出しやすくする。
func TestWriteReportDeterministic(t *testing.T) {
	counts := map[string]int{"a": 1, "b": 1, "c": 1, "d": 1, "e": 1, "f": 1, "g": 1, "h": 1}
	var first bytes.Buffer
	if err := WriteReport(&first, counts); err != nil {
		t.Fatal(err)
	}
	for range 50 {
		var buf bytes.Buffer
		if err := WriteReport(&buf, counts); err != nil {
			t.Fatal(err)
		}
		if buf.String() != first.String() {
			t.Fatalf("output changed between calls:\n%s\nvs\n%s", buf.String(), first.String())
		}
	}
}

// failingWriter はn回目以降の書き込みで失敗するio.Writer。標準ライブラリに無い振る舞いは、小さな型を自作して再現する。
type failingWriter struct {
	n   int
	err error
}

func (w *failingWriter) Write(p []byte) (int, error) {
	if w.n <= 0 {
		return 0, w.err
	}
	w.n--
	return len(p), nil
}

// TestWriteReportWriteError は書き込みの失敗で中断し、エラーを返すことを確認する。
func TestWriteReportWriteError(t *testing.T) {
	errWrite := errors.New("disk full")
	w := &failingWriter{n: 1, err: errWrite}
	if err := WriteReport(w, map[string]int{"a": 2, "b": 1}); !errors.Is(err, errWrite) {
		t.Errorf("WriteReport() error = %v, want %v", err, errWrite)
	}
}

// ---- ファイルシステム ----

// TestLoadConfig はfstest.MapFSでメモリ上に設定ファイルを用意して検証する。ディスクに書かないため速く、並列にも実行できる。
func TestLoadConfig(t *testing.T) {
	fsys := fstest.MapFS{
		"full.conf":     {Data: []byte("# comment\nname = web\n\nmax_size = 10MB\n")},
		"partial.conf":  {Data: []byte("name=api")},
		"empty.conf":    {Data: nil},
		"no-equal.conf": {Data: []byte("name web\n")},
		"unknown.conf":  {Data: []byte("name = web\nport = 80\n")},
		"bad-size.conf": {Data: []byte("max_size = big\n")},
	}
	cases := []struct {
		file    string
		want    Config
		wantErr []error // errors.Isで一致すべきエラー（複数）
		wantMsg string
	}{
		{"full.conf", Config{Name: "web", MaxSize: 10 << 20}, nil, ""},
		{"partial.conf", Config{Name: "api", MaxSize: DefaultConfig().MaxSize}, nil, ""},
		{"empty.conf", DefaultConfig(), nil, ""},
		{"no-equal.conf", Config{}, []error{ErrInvalidConfig}, "no-equal.conf:1: missing '=': invalid config"},
		{"unknown.conf", Config{}, []error{ErrInvalidConfig}, `unknown.conf:2: unknown key "port": invalid config`},
		{"bad-size.conf", Config{}, []error{ErrInvalidConfig, ErrInvalidSize}, `bad-size.conf:1: invalid config: invalid size: "big"`},
		{"missing.conf", Config{}, []error{fs.ErrNotExist}, ""},
	}
	for _, c := range cases {
		t.Run(c.file, func(t *testing.T) {
			t.Parallel()
			got, err := LoadConfig(fsys, c.file)
			if got != c.want {
				t.Errorf("LoadConfig() = %+v, want %+v", got, c.want)
			}
			if (err != nil) != (c.wantErr != nil) {
				t.Fatalf("LoadConfig() error = %v, want %v", err, c.wantErr)
			}
			for _, want := range c.wantErr {
				if !errors.Is(err, want) {
					t.Errorf("LoadConfig() error = %v, want errors.Is %v", err, want)
				}
			}
			if c.wantMsg != "" && err.Error() != c.wantMsg {
				t.Errorf("Error() = %q, want %q", err.Error(), c.wantMsg)
			}
		})
	}
}

// writeFile はdir/nameにcontentを書き込む。
// t.Helperを呼んでおくと、失敗の報告がこの関数内ではなく呼び出し元の行として表示される。
// 準備の失敗はテスト対象の失敗ではないため、t.Fatalで即座に打ち切る。
func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

// TestLoadConfigFromDisk は本番と同じos.DirFSで、実際のファイルから読めることを確認する。
// t.TempDirはテストごとに空のディレクトリを作り、テスト終了時に自動で削除する。
func TestLoadConfigFromDisk(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "app.conf", "name = disk\nmax_size = 2KB\n")

	got, err := LoadConfig(os.DirFS(dir), "app.conf")
	if want := (Config{Name: "disk", MaxSize: 2 << 10}); got != want || err != nil {
		t.Errorf("LoadConfig() = (%+v, %v), want (%+v, nil)", got, err, want)
	}
}

// ---- 環境変数 ----

// lookupFrom はenvから値を引く、os.LookupEnvと同じシグネチャの関数を返す。
func lookupFrom(env map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) {
		v, ok := env[key]
		return v, ok
	}
}

// TestApplyEnv は環境変数をmapで差し替えて検証する。プロセスの環境変数を書き換えないため、並列に実行できる。
func TestApplyEnv(t *testing.T) {
	base := Config{Name: "app", MaxSize: 100}
	cases := []struct {
		name    string
		env     map[string]string
		want    Config
		wantErr error
	}{
		{"none", nil, base, nil},
		{"name", map[string]string{"APP_NAME": "web"}, Config{Name: "web", MaxSize: 100}, nil},
		// 「未設定」と「空文字が設定されている」は区別される
		{"empty name", map[string]string{"APP_NAME": ""}, Config{Name: "", MaxSize: 100}, nil},
		{"both", map[string]string{"APP_NAME": "web", "APP_MAX_SIZE": "1KB"}, Config{Name: "web", MaxSize: 1 << 10}, nil},
		{"bad size", map[string]string{"APP_MAX_SIZE": "huge"}, Config{}, ErrInvalidSize},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got, err := ApplyEnv(base, lookupFrom(c.env))
			if got != c.want || !errors.Is(err, c.wantErr) {
				t.Errorf("ApplyEnv() = (%+v, %v), want (%+v, %v)", got, err, c.want, c.wantErr)
			}
		})
	}
	if base != (Config{Name: "app", MaxSize: 100}) {
		t.Errorf("base was modified: %+v", base)
	}
}

// TestApplyEnvWithSetenv は本番と同じos.LookupEnvで、実際の環境変数から読めることを確認する。
// t.Setenvはテスト終了時に元の値へ戻すが、プロセス全体に影響するため、t.Parallelと併用するとpanicする。
func TestApplyEnvWithSetenv(t *testing.T) {
	t.Setenv("APP_NAME", "from-env")
	t.Setenv("APP_MAX_SIZE", "4KB")

	got, err := ApplyEnv(DefaultConfig(), os.LookupEnv)
	if want := (Config{Name: "from-env", MaxSize: 4 << 10}); got != want || err != nil {
		t.Errorf("ApplyEnv() = (%+v, %v), want (%+v, nil)", got, err, want)
	}
}

// ---- テストダブル（fake / spy） ----

// fakeRepo はmapからユーザーを引くUserRepositoryの偽物。errが設定されていれば常にそれを返す。
// 呼び出されたIDを記録し、「どう呼ばれたか」も検証できるようにする（spy）。
type fakeRepo struct {
	users map[int]User
	err   error
	calls []int
}

func (r *fakeRepo) FindUser(_ context.Context, id int) (User, error) {
	r.calls = append(r.calls, id)
	if r.err != nil {
		return User{}, r.err
	}
	u, ok := r.users[id]
	if !ok {
		return User{}, ErrUserNotFound
	}
	return u, nil
}

// コンパイル時にfakeRepoがUserRepositoryを満たすことを確認する
var _ UserRepository = (*fakeRepo)(nil)

// TestHandler はhttptest.NewRequestとNewRecorderで、サーバーを起動せずにハンドラを呼び出して検証する。
func TestHandler(t *testing.T) {
	cases := []struct {
		name      string
		method    string
		path      string
		repoErr   error
		wantCode  int
		wantBody  string
		wantCalls []int
	}{
		{"found", http.MethodGet, "/users/1", nil, http.StatusOK, `{"id":1,"name":"Alice"}` + "\n", []int{1}},
		{"not found", http.MethodGet, "/users/2", nil, http.StatusNotFound, "not found\n", []int{2}},
		// リポジトリに到達する前に弾かれるケースでは、呼び出しが記録されていないことも確認する
		{"invalid id", http.MethodGet, "/users/abc", nil, http.StatusBadRequest, "invalid id\n", nil},
		{"method not allowed", http.MethodPost, "/users/1", nil, http.StatusMethodNotAllowed, "Method Not Allowed\n", nil},
		{"repo error", http.MethodGet, "/users/1", errors.New("db down"), http.StatusInternalServerError, "internal error\n", []int{1}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			repo := &fakeRepo{users: map[int]User{1: {ID: 1, Name: "Alice"}}, err: c.repoErr}
			rec := httptest.NewRecorder()
			NewHandler(repo).ServeHTTP(rec, httptest.NewRequest(c.method, c.path, nil))

			if rec.Code != c.wantCode {
				t.Errorf("status = %d, want %d", rec.Code, c.wantCode)
			}
			if got := rec.Body.String(); got != c.wantBody {
				t.Errorf("body = %q, want %q", got, c.wantBody)
			}
			if !slices.Equal(repo.calls, c.wantCalls) {
				t.Errorf("repo calls = %v, want %v", repo.calls, c.wantCalls)
			}
		})
	}
}

// ---- テスト用サーバーと後始末 ----

// newTestClient はhを処理するテスト用のHTTPサーバーを起動し、そこに接続するClientを返す。
// サーバーの停止はt.Cleanupで登録しておくと、呼び出し元がdeferを書き忘れることがなく、テスト終了時に確実に実行される。
func newTestClient(t *testing.T, h http.Handler) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return NewClient(srv.URL, srv.Client())
}

// TestFetchUser はClientとHandlerを実際のHTTP通信で組み合わせて検証する。
// t.Context()はテスト終了の直前（Cleanupの前）にキャンセルされるcontextを返す（Go 1.24+）。
func TestFetchUser(t *testing.T) {
	repo := &fakeRepo{users: map[int]User{1: {ID: 1, Name: "Alice"}}}
	client := newTestClient(t, NewHandler(repo))

	got, err := client.FetchUser(t.Context(), 1)
	if want := (User{ID: 1, Name: "Alice"}); got != want || err != nil {
		t.Errorf("FetchUser(1) = (%+v, %v), want (%+v, nil)", got, err, want)
	}
	if _, err := client.FetchUser(t.Context(), 2); !errors.Is(err, ErrUserNotFound) {
		t.Errorf("FetchUser(2) error = %v, want %v", err, ErrUserNotFound)
	}
}

// TestFetchUserServerErrors は本物のサーバーでは再現しにくい異常な応答を、テスト用のハンドラで作って検証する。
func TestFetchUserServerErrors(t *testing.T) {
	t.Run("unexpected status", func(t *testing.T) {
		t.Parallel()
		client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
		}))
		_, err := client.FetchUser(t.Context(), 1)
		var se *StatusError
		if !errors.As(err, &se) || se.Code != http.StatusServiceUnavailable {
			t.Errorf("FetchUser() error = %v, want *StatusError{503}", err)
		}
	})
	t.Run("broken json", func(t *testing.T) {
		t.Parallel()
		client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"id":1,`)
		}))
		if _, err := client.FetchUser(t.Context(), 1); err == nil || !strings.Contains(err.Error(), "decode") {
			t.Errorf("FetchUser() error = %v, want decode error", err)
		}
	})
	t.Run("canceled", func(t *testing.T) {
		t.Parallel()
		client := newTestClient(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			t.Error("request reached the server despite canceled context")
		}))
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := client.FetchUser(ctx, 1); !errors.Is(err, context.Canceled) {
			t.Errorf("FetchUser() error = %v, want %v", err, context.Canceled)
		}
	})
}

// TestCleanupOrder はt.Cleanupで登録した関数が、deferと同じく登録と逆の順に、サブテストの終了時に実行されることを確認する。
func TestCleanupOrder(t *testing.T) {
	var order []int
	t.Run("sub", func(t *testing.T) {
		for i := range 3 {
			t.Cleanup(func() { order = append(order, i) })
		}
	})
	if want := []int{2, 1, 0}; !slices.Equal(order, want) {
		t.Errorf("cleanup order = %v, want %v", order, want)
	}
}

// ---- 実行時間の長いテスト ----

// TestLongRunning は時間のかかるテストの例。go test -short では省略する。
// testing.Short()で判定し、t.Skipで理由を残して飛ばすと、-vの出力にSKIPとして表示される。
func TestLongRunning(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping long-running test in short mode")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	<-ctx.Done()
	if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Errorf("ctx.Err() = %v", ctx.Err())
	}
}
