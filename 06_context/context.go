// Package contexts はGoのcontextを扱う。
// contextの役割は「キャンセル・期限・リクエストスコープの値」を呼び出しの連鎖に沿って伝播させること。
// キャンセルはgoroutineを強制終了させる仕組みではなく「もう結果は不要」という通知にすぎず、受け取った側がctx.Done()やctx.Err()を見て自分で処理を打ち切る（協調的キャンセル）という点を中心に扱う。
package contexts

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// ---- キャンセルの検知 ----

// Sleep はdだけ待つ。待っている間にctxがキャンセルされた場合は、待つのをやめてctx.Err()を返す。
// time.Sleepは途中で中断できないため、キャンセル可能な待機はselectでctx.Done()と並べて待つ。
// contextは構造体に保持せず、第1引数ctxとして明示的に渡すのが慣習。
func Sleep(ctx context.Context, d time.Duration) error {
	// selectは複数のcaseが同時に準備できているとランダムに選ぶため、キャンセル済みの場合を先に確認しておく
	if err := ctx.Err(); err != nil {
		return err
	}
	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// Process はitemsの各要素にfnを順に適用し、処理を終えた件数を返す。
// チャネルを待たないループでは、区切りごとにctx.Err()を確認することでキャンセルに応答する。
// 実行中のfnを外から止めることはできないため、fnにもctxを渡して自分で打ち切れるようにする。
func Process(ctx context.Context, items []int, fn func(context.Context, int) error) (int, error) {
	for i, item := range items {
		if err := ctx.Err(); err != nil {
			return i, fmt.Errorf("process stopped at %d: %w", i, err)
		}
		if err := fn(ctx, item); err != nil {
			return i, fmt.Errorf("process item %d: %w", i, err)
		}
	}
	return len(items), nil
}

// ---- goroutineリークの防止 ----

// Generate は0からの連番を送り続けるチャネルを返す。ctxがキャンセルされるとチャネルを閉じて終了する。
// 受信側が途中で読むのをやめると、ctx.Done()を見ない送信側は送信でブロックしたまま残り続ける（goroutineリーク）。
// 送信もselectに入れることで、ブロック中でもキャンセルに応答できる。
func Generate(ctx context.Context) <-chan int {
	ch := make(chan int)
	go func() {
		defer close(ch)
		for n := 0; ; n++ {
			select {
			case <-ctx.Done():
				return
			case ch <- n:
			}
		}
	}()
	return ch
}

// Take はGenerateから先頭n個を受け取って返す。
// 途中で抜けてもdefer cancel()によってGenerateのgoroutineが終了するため、リークしない。
// WithCancel/WithTimeout/WithDeadlineのcancelは、正常終了した場合も含めて必ず呼ぶ。
// ctxが先にキャンセルされた場合は、それまでに受け取った値とctx.Err()を返す。
func Take(ctx context.Context, n int) ([]int, error) {
	genCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	ch := Generate(genCtx)
	var result []int
	for len(result) < n {
		// 送信側のselectはキャンセル後も送信を選び得るため、受信側でも確認する
		if err := ctx.Err(); err != nil {
			return result, err
		}
		v, ok := <-ch
		if !ok {
			return result, ctx.Err()
		}
		result = append(result, v)
	}
	return result, nil
}

// ---- タイムアウトと期限 ----

// CallWithTimeout はtimeoutを期限としてfnを呼び出す。
// 親の期限の方が早ければそちらが優先されるため、子のcontextで期限を延ばすことはできない。
// fnは同じgoroutineで呼ぶため、fnがctxを無視すると期限を過ぎても戻らない。
func CallWithTimeout(ctx context.Context, timeout time.Duration, fn func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return fn(ctx)
}

// HasTimeFor は期限までにdだけの時間が残っているかを返す。期限が無ければ、キャンセルされていない限りtrueを返す。
// 間に合わないと分かっている処理を始めずに済ませる（fail fast）ためにDeadlineを使う。
func HasTimeFor(ctx context.Context, d time.Duration) bool {
	if ctx.Err() != nil {
		return false
	}
	deadline, ok := ctx.Deadline()
	if !ok {
		return true
	}
	return time.Until(deadline) >= d
}

// Classify はcontext由来のエラーを種類ごとに分類する。
// Canceledは「呼び出し元がやめた」、DeadlineExceededは「時間切れ」を表し、再試行やログの扱いが変わるため区別する。
// ラップされている可能性があるため、==ではなくerrors.Isで判別する。
func Classify(err error) string {
	switch {
	case err == nil:
		return "ok"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	default:
		return "error"
	}
}

// ---- キャンセルの原因 ----

// ErrShutdown はシャットダウンによるキャンセルであることを表す。
var ErrShutdown = errors.New("shutdown")

// WithShutdown はキャンセルの原因としてErrShutdownを記録するcontextと、それをキャンセルする関数を返す。
// ctx.Err()はcontext.Canceledのままだが、context.Cause(ctx)で「なぜキャンセルされたか」を取り出せる。
// 原因は最初のキャンセル時に決まり、その後のキャンセルでは上書きされない。
func WithShutdown(parent context.Context) (ctx context.Context, shutdown func()) {
	ctx, cancel := context.WithCancelCause(parent)
	return ctx, func() { cancel(ErrShutdown) }
}

// RunAll はfnsを並行に実行し、すべての終了を待つ。1つでも失敗したら残りをキャンセルし、最初のエラーを返す。
// WithCancelCauseは最初の原因だけを保持するため、「最初のエラー」をロックなしで安全に記録できる。
// 親がキャンセルされた場合は、その原因を返す。
func RunAll(parent context.Context, fns ...func(context.Context) error) error {
	ctx, cancel := context.WithCancelCause(parent)
	defer cancel(nil)

	var wg sync.WaitGroup
	for _, fn := range fns {
		wg.Go(func() {
			if err := fn(ctx); err != nil {
				cancel(err)
			}
		})
	}
	wg.Wait()
	// 誰もキャンセルしていなければnil。deferのcancel(nil)はこの評価の後に実行される
	return context.Cause(ctx)
}

// ---- 値の伝播 ----

// requestIDKey はリクエストIDのキーとなる型。
// 非公開の型をキーにすると、他のパッケージのキーと衝突せず、アクセスを下の関数経由に限定できる。
type requestIDKey struct{}

// WithRequestID はリクエストIDを持つ子contextを返す。親のcontextは変更されない。
// contextの値にはリクエストIDや認証情報のような「リクエストに付随する横断的な情報」だけを入れ、
// 関数の動作に必要な引数や任意オプションの受け渡しには使わない（型検査が効かず、依存が見えなくなるため）。
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey{}, id)
}

// RequestID はctxからリクエストIDを取り出す。
// Valueはanyを返すため、型アサーションのカンマok形式で「無い場合」も安全に扱う。
// 値は自分から親へ向かって順に探索され、最も近いものが返る。
func RequestID(ctx context.Context) (string, bool) {
	id, ok := ctx.Value(requestIDKey{}).(string)
	return id, ok
}

// ---- キャンセルの切り離しと後処理 ----

// Cleanup はctxがキャンセル済みでも、timeoutを上限として後処理fnを実行する。
// キャンセル後のロールバックなどに元のctxを渡すと、その処理まで即座に失敗してしまう。
// WithoutCancelは値（リクエストIDなど）を引き継ぎつつ、キャンセルと期限だけを切り離す。
// 切り離したままだと終わらない可能性があるため、改めて期限を設定する。
func Cleanup(ctx context.Context, timeout time.Duration, fn func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()
	return fn(ctx)
}

// WaitCond はcond.Lを保持した状態で呼び出し、readyがtrueになるまで待つ。待っている間にctxがキャンセルされたらその原因を返す。
// sync.Condのようにselectで待てない仕組みでは、AfterFuncでキャンセル時に待機側を起こす。
// AfterFuncのfは別のgoroutineで実行される。戻り値のstopで登録を解除し、待機が終わった後に残さないようにする。
func WaitCond(ctx context.Context, cond *sync.Cond, ready func() bool) error {
	stop := context.AfterFunc(ctx, func() {
		// ロックを取ることで、Err()の確認からWait()までの間に通知が失われるのを防ぐ
		cond.L.Lock()
		defer cond.L.Unlock()
		cond.Broadcast()
	})
	defer stop()

	for !ready() {
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		cond.Wait()
	}
	return nil
}
