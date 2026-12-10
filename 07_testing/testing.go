// Package testable はGoのテストを扱う。
// testingパッケージの使い方（テーブル駆動テスト・サブテスト・ヘルパー・後始末・並列実行・ゴールデンファイルなど）はテストファイル側で扱い、
// このファイルでは「テストしやすいコード」、すなわち時刻・環境変数・ファイル・ネットワーク・入出力といった外部への依存を
// 関数の中で直接触らず、引数やインターフェースとして受け取ってテストから差し替えられるようにする設計を中心に扱う。
package testable

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ---- 純粋な関数 ----

// ErrInvalidSize はサイズの表記が不正であることを表す。
var ErrInvalidSize = errors.New("invalid size")

// sizeUnits は単位の接尾辞と倍率。"B"は"KB"などの末尾にも一致するため、必ず最後に置く。
var sizeUnits = []struct {
	suffix string
	mul    int64
}{
	{"GB", 1 << 30},
	{"MB", 1 << 20},
	{"KB", 1 << 10},
	{"B", 1},
}

// ParseSize は"512"や"10KB"のようなサイズの表記をバイト数に変換する。単位が無ければバイトとみなす。
// 入力だけで結果が決まり副作用の無い関数は、入力と期待値を並べるテーブル駆動テストで網羅的に検証できる。
// 正常系だけでなく、空文字・負数・オーバーフローといった境界や異常系もテーブルの1行として追加しやすい。
func ParseSize(s string) (int64, error) {
	num, mul := s, int64(1)
	for _, u := range sizeUnits {
		if n, ok := strings.CutSuffix(s, u.suffix); ok {
			num, mul = n, u.mul
			break
		}
	}
	n, err := strconv.ParseInt(num, 10, 64)
	if err != nil || n < 0 || n > math.MaxInt64/mul {
		return 0, fmt.Errorf("%w: %q", ErrInvalidSize, s)
	}
	return n * mul, nil
}

// ---- 時刻の注入 ----

// Clock は現在時刻を返す。
// 関数の中でtime.Now()を直接呼ぶと、結果が実行した時刻に依存し、テストで「朝の場合」などを再現できない。
type Clock interface {
	Now() time.Time
}

// ClockFunc は関数をClockとして扱うためのアダプタ（http.HandlerFuncと同じ手法）。
// 本番ではClockFunc(time.Now)を、テストでは固定の時刻を返すクロージャを渡せる。
type ClockFunc func() time.Time

// Now はf()を返す。
func (f ClockFunc) Now() time.Time { return f() }

// Greeter は時間帯に応じた挨拶を返す。
type Greeter struct {
	clock Clock
}

// NewGreeter はclockで現在時刻を得るGreeterを返す。依存はコンストラクタの引数として受け取る。
func NewGreeter(clock Clock) *Greeter {
	return &Greeter{clock: clock}
}

// Greet は現在の時間帯に応じた挨拶を返す。5時〜12時前は朝、12時〜18時前は昼、それ以外は夜とする。
// 時間帯はNow()が返す時刻のタイムゾーンで判定する。
func (g *Greeter) Greet(name string) string {
	switch h := g.clock.Now().Hour(); {
	case 5 <= h && h < 12:
		return "Good morning, " + name
	case 12 <= h && h < 18:
		return "Good afternoon, " + name
	default:
		return "Good evening, " + name
	}
}

// ---- 入出力の抽象化 ----

// CountWords はrから読んだテキストを空白で区切り、小文字にした単語ごとの出現回数を返す。
// *os.Fileではなくio.Readerを受け取ることで、テストではstrings.Readerや、
// testing/iotestの「少しずつ返す」「途中で失敗する」Readerを渡して読み込みの境界や失敗を再現できる。
func CountWords(r io.Reader) (map[string]int, error) {
	sc := bufio.NewScanner(r)
	sc.Split(bufio.ScanWords)
	counts := make(map[string]int)
	for sc.Scan() {
		counts[strings.ToLower(sc.Text())]++
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("count words: %w", err)
	}
	return counts, nil
}

// WriteReport はcountsを出現回数の多い順（同数なら単語の辞書順）にwへ書き出す。
// 出力先をio.Writerにすると、テストではbytes.Bufferに書かせて内容を検証できる。
// mapの反復順は実行ごとに変わるため、出力を安定させるには明示的に並べ替える必要がある。
func WriteReport(w io.Writer, counts map[string]int) error {
	words := slices.SortedFunc(maps.Keys(counts), func(a, b string) int {
		return cmp.Or(cmp.Compare(counts[b], counts[a]), strings.Compare(a, b))
	})
	for _, word := range words {
		if _, err := fmt.Fprintf(w, "%5d %s\n", counts[word], word); err != nil {
			return fmt.Errorf("write report: %w", err)
		}
	}
	return nil
}

// ---- ファイルシステムの抽象化 ----

// ErrInvalidConfig は設定ファイルの内容が不正であることを表す。
var ErrInvalidConfig = errors.New("invalid config")

// Config はアプリケーションの設定。
type Config struct {
	Name    string
	MaxSize int64
}

// DefaultConfig は既定の設定を返す。
func DefaultConfig() Config {
	return Config{Name: "app", MaxSize: 1 << 20}
}

// LoadConfig はfsysのnameから"key = value"形式の設定を読み込む。空行と#で始まる行は無視し、書かれていない項目は既定値のままとする。
// os.ReadFileではなくfs.FSから読むことで、テストではtesting/fstest.MapFSでメモリ上にファイルを用意できる。
// 本番ではos.DirFS(dir)を渡す。
func LoadConfig(fsys fs.FS, name string) (Config, error) {
	data, err := fs.ReadFile(fsys, name)
	if err != nil {
		return Config{}, fmt.Errorf("load config: %w", err)
	}
	cfg := DefaultConfig()
	for i, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return Config{}, fmt.Errorf("%s:%d: missing '=': %w", name, i+1, ErrInvalidConfig)
		}
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		switch key {
		case "name":
			cfg.Name = value
		case "max_size":
			n, err := ParseSize(value)
			if err != nil {
				return Config{}, fmt.Errorf("%s:%d: %w: %w", name, i+1, ErrInvalidConfig, err)
			}
			cfg.MaxSize = n
		default:
			return Config{}, fmt.Errorf("%s:%d: unknown key %q: %w", name, i+1, key, ErrInvalidConfig)
		}
	}
	return cfg, nil
}

// ---- 環境変数の注入 ----

// ApplyEnv はAPP_NAMEとAPP_MAX_SIZEが設定されていれば、その値でcfgを上書きしたものを返す。cfg自体は変更しない。
// os.LookupEnvを直接呼ばず、同じシグネチャの関数を受け取ることで、テストではmapから引く関数を渡せる。
// プロセス全体で共有される環境変数を書き換えずに済むため、テストを並列に実行できる。本番ではos.LookupEnvを渡す。
func ApplyEnv(cfg Config, lookup func(string) (string, bool)) (Config, error) {
	if v, ok := lookup("APP_NAME"); ok {
		cfg.Name = v
	}
	if v, ok := lookup("APP_MAX_SIZE"); ok {
		n, err := ParseSize(v)
		if err != nil {
			return Config{}, fmt.Errorf("APP_MAX_SIZE: %w", err)
		}
		cfg.MaxSize = n
	}
	return cfg, nil
}

// ---- 依存のインターフェース化 ----

// User はユーザー。
type User struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// ErrUserNotFound はユーザーが見つからないことを表す。
var ErrUserNotFound = errors.New("user not found")

// UserRepository はユーザーの取得元。
// インターフェースは実装側ではなく利用する側で、必要なメソッドだけを持つ小さな形で定義する。
// そうすればテストではDBを用意せず、mapを引くだけの偽物（fake）や、呼び出しを記録する偽物（spy）で差し替えられる。
type UserRepository interface {
	FindUser(ctx context.Context, id int) (User, error)
}

// NewHandler はGET /users/{id}でユーザーをJSONとして返すhttp.Handlerを返す。
// ハンドラはnet/http/httptestのNewRequestとNewRecorderを使えば、サーバーを起動せずに関数として呼び出して検証できる。
func NewHandler(repo UserRepository) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /users/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.Atoi(r.PathValue("id"))
		if err != nil {
			http.Error(w, "invalid id", http.StatusBadRequest)
			return
		}
		u, err := repo.FindUser(r.Context(), id)
		if errors.Is(err, ErrUserNotFound) {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		if err != nil {
			// 内部のエラー内容はクライアントに漏らさない
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(u) // ヘッダー送信後の書き込み失敗は、クライアントに伝える手段が無い
	})
	return mux
}

// ---- ネットワークの抽象化 ----

// StatusError は想定外のHTTPステータスが返ったことを表す。
type StatusError struct {
	Code int
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("unexpected status: %d", e.Code)
}

// Client はユーザーAPIのクライアント。
// 接続先のURLとhttp.Clientを外から受け取ることで、テストではhttptest.NewServerで立てたローカルのサーバーに向けられる。
type Client struct {
	baseURL    string
	httpClient *http.Client
}

// NewClient はbaseURLに接続するClientを返す。
func NewClient(baseURL string, httpClient *http.Client) *Client {
	return &Client{baseURL: baseURL, httpClient: httpClient}
}

// FetchUser はidのユーザーを取得する。404はErrUserNotFound、それ以外の想定外のステータスは*StatusErrorを返す。
func (c *Client) FetchUser(ctx context.Context, id int) (User, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/users/%d", c.baseURL, id), nil)
	if err != nil {
		return User{}, fmt.Errorf("fetch user %d: %w", id, err)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return User{}, fmt.Errorf("fetch user %d: %w", id, err)
	}
	// 読み込みだけを行うBodyのCloseの失敗は、結果に影響しないため無視する
	defer func() { _ = resp.Body.Close() }()

	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return User{}, fmt.Errorf("fetch user %d: %w", id, ErrUserNotFound)
	default:
		return User{}, fmt.Errorf("fetch user %d: %w", id, &StatusError{Code: resp.StatusCode})
	}

	var u User
	if err := json.NewDecoder(resp.Body).Decode(&u); err != nil {
		return User{}, fmt.Errorf("fetch user %d: decode: %w", id, err)
	}
	return u, nil
}
