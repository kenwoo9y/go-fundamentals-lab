package contexts

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// 時間を扱うテストはtesting/synctest（Go 1.25+）の中で実行する。
// 内部では仮想時刻が使われ、全goroutineがブロックすると時刻が進むため、実際に待たずに経過時間を正確に検証できる。
// また、synctest.Testは内部で起動したgoroutineがすべて終了するまで戻らず、残ればデッドロックとして失敗する。

// canceledContext はキャンセル済みのcontextを返す。
func canceledContext() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}

// sleepHour はキャンセルされるまで長時間待ち続ける処理を表す。
func sleepHour(ctx context.Context) error {
	return Sleep(ctx, time.Hour)
}

// TestSleep は指定時間だけ待つこと、および途中のキャンセルで待機を打ち切ることを確認する。
func TestSleep(t *testing.T) {
	cases := []struct {
		name        string
		cancelAfter time.Duration
		want        error
		wantElapsed time.Duration
	}{
		{"completes", 5 * time.Second, nil, 3 * time.Second},
		{"canceled while waiting", time.Second, context.Canceled, time.Second},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				timer := time.AfterFunc(c.cancelAfter, cancel)
				defer timer.Stop()

				start := time.Now()
				if err := Sleep(ctx, 3*time.Second); !errors.Is(err, c.want) {
					t.Errorf("Sleep() = %v, want %v", err, c.want)
				}
				if got := time.Since(start); got != c.wantElapsed {
					t.Errorf("elapsed = %v, want %v", got, c.wantElapsed)
				}
			})
		})
	}
}

// TestSleepAlreadyCanceled はキャンセル済みなら、待ち時間が0でも必ずエラーになることを確認する。
// selectの選択はランダムなので、事前確認が無い実装を検出できるよう繰り返す。
func TestSleepAlreadyCanceled(t *testing.T) {
	ctx := canceledContext()
	for range 100 {
		if err := Sleep(ctx, 0); !errors.Is(err, context.Canceled) {
			t.Fatalf("Sleep() = %v, want %v", err, context.Canceled)
		}
	}
}

// TestProcess は全件の処理、fnのエラーによる中断、途中のキャンセルによる中断を確認する。
func TestProcess(t *testing.T) {
	errItem := errors.New("item failed")
	cases := []struct {
		name     string
		cancelAt int // この値を処理したときにキャンセルする
		failAt   int // この値を処理したときにエラーを返す
		want     int
		wantErr  error
		wantMsg  string
		wantSeen []int
	}{
		{"all", 0, 0, 3, nil, "", []int{1, 2, 3}},
		// 実行中のfnは止まらず、2件目を終えた後の確認で打ち切られる
		{"canceled", 2, 0, 2, context.Canceled, "process stopped at 2: context canceled", []int{1, 2}},
		{"error", 0, 2, 1, errItem, "process item 1: item failed", []int{1, 2}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			var seen []int
			got, err := Process(ctx, []int{1, 2, 3}, func(fnCtx context.Context, n int) error {
				if fnCtx != ctx {
					t.Errorf("fn did not receive ctx")
				}
				seen = append(seen, n)
				if n == c.cancelAt {
					cancel()
				}
				if n == c.failAt {
					return errItem
				}
				return nil
			})
			if got != c.want || !errors.Is(err, c.wantErr) {
				t.Errorf("Process() = (%d, %v), want (%d, %v)", got, err, c.want, c.wantErr)
			}
			if err != nil && err.Error() != c.wantMsg {
				t.Errorf("Error() = %q, want %q", err.Error(), c.wantMsg)
			}
			if !slices.Equal(seen, c.wantSeen) {
				t.Errorf("seen = %v, want %v", seen, c.wantSeen)
			}
		})
	}
}

// TestGenerate は連番が届くこと、および送信でブロックしたgoroutineがキャンセルで終了しチャネルが閉じることを確認する。
func TestGenerate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		ch := Generate(ctx)
		for want := range 3 {
			if got := <-ch; got != want {
				t.Errorf("got %d, want %d", got, want)
			}
		}

		synctest.Wait() // 次の送信でブロックするまで待つ
		cancel()
		synctest.Wait() // キャンセルを受けて終了するまで待つ
		if v, ok := <-ch; ok {
			t.Errorf("received %d, want closed channel", v)
		}
	})
}

// TestTake は先頭n個を受け取れることを確認する。
// 親contextをキャンセルしなくてもsynctest.Testが正常に終わることが、goroutineリークの無いことの確認にもなる。
func TestTake(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		got, err := Take(context.Background(), 3)
		if want := []int{0, 1, 2}; !slices.Equal(got, want) || err != nil {
			t.Errorf("Take(3) = (%v, %v), want (%v, nil)", got, err, want)
		}

		got, err = Take(canceledContext(), 3)
		if len(got) != 0 || !errors.Is(err, context.Canceled) {
			t.Errorf("Take(canceled) = (%v, %v), want ([], %v)", got, err, context.Canceled)
		}
	})
}

// TestCallWithTimeout は期限で打ち切られること、および親の期限の方が早ければそちらが優先されることを確認する。
func TestCallWithTimeout(t *testing.T) {
	cases := []struct {
		name            string
		parent, timeout time.Duration
		work            time.Duration
		want            error
		wantElapsed     time.Duration
	}{
		{"in time", time.Hour, 2 * time.Second, time.Second, nil, time.Second},
		{"timeout", time.Hour, 2 * time.Second, time.Minute, context.DeadlineExceeded, 2 * time.Second},
		{"parent is earlier", time.Second, 2 * time.Second, time.Minute, context.DeadlineExceeded, time.Second},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				parent, cancel := context.WithTimeout(context.Background(), c.parent)
				defer cancel()

				start := time.Now()
				var child context.Context
				err := CallWithTimeout(parent, c.timeout, func(ctx context.Context) error {
					child = ctx
					return Sleep(ctx, c.work)
				})
				if !errors.Is(err, c.want) {
					t.Errorf("CallWithTimeout() = %v, want %v", err, c.want)
				}
				if got := time.Since(start); got != c.wantElapsed {
					t.Errorf("elapsed = %v, want %v", got, c.wantElapsed)
				}
				// 正常終了した場合も、defer cancel()によって子のcontextは解放されている
				if child.Err() == nil {
					t.Errorf("child context was not canceled after return")
				}
			})
		})
	}
}

// TestCallWithTimeoutIgnoringContext はfnがctxを無視すると、期限を過ぎても打ち切られないことを確認する。
// キャンセルは通知にすぎず、応答するかどうかは受け取った側次第である。
func TestCallWithTimeoutIgnoringContext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		err := CallWithTimeout(context.Background(), time.Second, func(context.Context) error {
			time.Sleep(time.Minute)
			return nil
		})
		if got := time.Since(start); err != nil || got != time.Minute {
			t.Errorf("CallWithTimeout() = %v after %v, want nil after %v", err, got, time.Minute)
		}
	})
}

// TestHasTimeFor は残り時間の判定を、境界値・期限なし・キャンセル済みの場合も含めて確認する。
func TestHasTimeFor(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()

		cases := []struct {
			name string
			ctx  context.Context
			d    time.Duration
			want bool
		}{
			{"enough", ctx, time.Second, true},
			{"exact", ctx, 2 * time.Second, true},
			{"short", ctx, 3 * time.Second, false},
			{"no deadline", context.Background(), time.Hour, true},
			{"canceled", canceledContext(), 0, false},
		}
		for _, c := range cases {
			if got := HasTimeFor(c.ctx, c.d); got != c.want {
				t.Errorf("%s: HasTimeFor(%v) = %v, want %v", c.name, c.d, got, c.want)
			}
		}

		// 時間が経過すれば、同じ問い合わせの結果も変わる
		time.Sleep(1500 * time.Millisecond)
		if HasTimeFor(ctx, time.Second) {
			t.Errorf("HasTimeFor(1s) = true with 500ms left, want false")
		}
	})
}

// TestClassify はcontext由来のエラーを、ラップされていても分類できることを確認する。
func TestClassify(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"nil", nil, "ok"},
		{"canceled", context.Canceled, "canceled"},
		{"wrapped canceled", fmt.Errorf("op: %w", context.Canceled), "canceled"},
		{"timeout", context.DeadlineExceeded, "timeout"},
		{"wrapped timeout", fmt.Errorf("op: %w", context.DeadlineExceeded), "timeout"},
		{"other", errors.New("other"), "error"},
	}
	for _, c := range cases {
		if got := Classify(c.err); got != c.want {
			t.Errorf("%s: Classify(%v) = %q, want %q", c.name, c.err, got, c.want)
		}
	}
}

// TestWithShutdown はErrがCanceledのまま、Causeで原因を取り出せることを確認する。
func TestWithShutdown(t *testing.T) {
	ctx, shutdown := WithShutdown(context.Background())
	if err := context.Cause(ctx); err != nil {
		t.Errorf("Cause() before shutdown = %v, want nil", err)
	}

	shutdown()
	if err := ctx.Err(); !errors.Is(err, context.Canceled) {
		t.Errorf("Err() = %v, want %v", err, context.Canceled)
	}
	if err := context.Cause(ctx); !errors.Is(err, ErrShutdown) {
		t.Errorf("Cause() = %v, want %v", err, ErrShutdown)
	}
}

// TestWithShutdownFirstCauseWins は先に親がキャンセルされていれば、後のshutdownで原因が上書きされないことを確認する。
func TestWithShutdownFirstCauseWins(t *testing.T) {
	errFirst := errors.New("first")
	parent, cancel := context.WithCancelCause(context.Background())
	ctx, shutdown := WithShutdown(parent)

	cancel(errFirst)
	shutdown()
	if err := context.Cause(ctx); !errors.Is(err, errFirst) {
		t.Errorf("Cause() = %v, want %v", err, errFirst)
	}
}

// TestCancelDoesNotPropagateToParent は子のキャンセルが親には伝わらないことを確認する。
func TestCancelDoesNotPropagateToParent(t *testing.T) {
	parent, cancel := context.WithCancel(context.Background())
	defer cancel()

	_, shutdown := WithShutdown(parent)
	shutdown()
	if err := parent.Err(); err != nil {
		t.Errorf("parent.Err() = %v, want nil", err)
	}
}

// TestRunAll は全件が並行に実行され、すべての終了を待つことを確認する。
func TestRunAll(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		done := 0
		work := func(d time.Duration) func(context.Context) error {
			return func(ctx context.Context) error {
				if err := Sleep(ctx, d); err != nil {
					return err
				}
				mu.Lock()
				defer mu.Unlock()
				done++
				return nil
			}
		}

		start := time.Now()
		if err := RunAll(context.Background(), work(time.Second), work(3*time.Second), work(2*time.Second)); err != nil {
			t.Errorf("RunAll() = %v, want nil", err)
		}
		if done != 3 {
			t.Errorf("done = %d, want 3", done)
		}
		// 並行に実行されるため、合計の6秒ではなく最も遅い3秒で終わる
		if got := time.Since(start); got != 3*time.Second {
			t.Errorf("elapsed = %v, want 3s", got)
		}
		if err := RunAll(context.Background()); err != nil {
			t.Errorf("RunAll() with no fns = %v, want nil", err)
		}
	})
}

// TestRunAllFirstError は最初のエラーで残りがキャンセルされ、その後のエラーではなく最初のエラーが返ることを確認する。
func TestRunAllFirstError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		errFirst := errors.New("first")
		failAfter := func(ctx context.Context) error {
			if err := Sleep(ctx, time.Second); err != nil {
				return err
			}
			return errFirst
		}

		start := time.Now()
		if err := RunAll(context.Background(), sleepHour, failAfter, sleepHour); !errors.Is(err, errFirst) {
			t.Errorf("RunAll() = %v, want %v", err, errFirst)
		}
		if got := time.Since(start); got != time.Second {
			t.Errorf("elapsed = %v, want 1s", got)
		}
	})
}

// TestRunAllParentCanceled は親がキャンセルされた場合に、親の原因が返ることを確認する。
func TestRunAllParentCanceled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, shutdown := WithShutdown(context.Background())
		time.AfterFunc(time.Second, shutdown)
		if err := RunAll(ctx, sleepHour); !errors.Is(err, ErrShutdown) {
			t.Errorf("RunAll() = %v, want %v", err, ErrShutdown)
		}
	})
}

// TestRequestID は値が子孫に伝わること、子での上書きが親に影響しないこと、値が無い場合の挙動を確認する。
func TestRequestID(t *testing.T) {
	if id, ok := RequestID(context.Background()); ok || id != "" {
		t.Errorf("RequestID(Background) = (%q, %v), want (\"\", false)", id, ok)
	}

	parent := WithRequestID(context.Background(), "parent")
	derived, cancel := context.WithCancel(parent)
	defer cancel()
	child := WithRequestID(derived, "child")

	cases := []struct {
		name string
		ctx  context.Context
		want string
	}{
		{"parent", parent, "parent"},
		{"derived", derived, "parent"},
		{"child", child, "child"},
	}
	for _, c := range cases {
		if got, ok := RequestID(c.ctx); !ok || got != c.want {
			t.Errorf("%s: RequestID() = (%q, %v), want (%q, true)", c.name, got, ok, c.want)
		}
	}
}

// TestRequestIDKeyIdentity はキーが型まで含めて比較され、別の型のキーとは衝突しないことを確認する。
func TestRequestIDKeyIdentity(t *testing.T) {
	type otherKey struct{} // 構造はrequestIDKeyと同じだが、別の型
	ctx := context.WithValue(context.Background(), otherKey{}, "other")
	if id, ok := RequestID(ctx); ok {
		t.Errorf("RequestID() = (%q, true), want false", id)
	}
}

// TestCleanup はキャンセル済みのcontextからでも、値を引き継いだ有効なcontextで後処理が実行されることを確認する。
func TestCleanup(t *testing.T) {
	ctx := WithRequestID(canceledContext(), "req-1")
	errCleanup := errors.New("cleanup failed")
	called := false
	err := Cleanup(ctx, time.Minute, func(ctx context.Context) error {
		called = true
		if err := ctx.Err(); err != nil {
			t.Errorf("ctx.Err() = %v, want nil", err)
		}
		if id, _ := RequestID(ctx); id != "req-1" {
			t.Errorf("RequestID() = %q, want %q", id, "req-1")
		}
		return errCleanup
	})
	if !called {
		t.Errorf("fn was not called")
	}
	if !errors.Is(err, errCleanup) {
		t.Errorf("Cleanup() = %v, want %v", err, errCleanup)
	}
}

// TestCleanupTimeout は元の期限が切り離され、新たに設定した期限で後処理が打ち切られることを確認する。
func TestCleanupTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()

		start := time.Now()
		if err := Cleanup(ctx, 5*time.Second, sleepHour); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("Cleanup() = %v, want %v", err, context.DeadlineExceeded)
		}
		if got := time.Since(start); got != 5*time.Second {
			t.Errorf("elapsed = %v, want 5s", got)
		}
	})
}

// TestWaitCond は条件が満たされるまで待つこと、およびキャンセルで起こされて原因を返すことを確認する。
func TestWaitCond(t *testing.T) {
	cases := []struct {
		name          string
		readyAfter    time.Duration
		shutdownAfter time.Duration
		want          error
		wantElapsed   time.Duration
	}{
		{"ready", time.Second, 2 * time.Second, nil, time.Second},
		{"canceled", 2 * time.Second, time.Second, ErrShutdown, time.Second},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, shutdown := WithShutdown(context.Background())
				defer shutdown()
				cond := sync.NewCond(&sync.Mutex{})
				ready := false

				readyTimer := time.AfterFunc(c.readyAfter, func() {
					cond.L.Lock()
					defer cond.L.Unlock()
					ready = true
					cond.Broadcast()
				})
				defer readyTimer.Stop()
				shutdownTimer := time.AfterFunc(c.shutdownAfter, shutdown)
				defer shutdownTimer.Stop()

				start := time.Now()
				cond.L.Lock()
				defer cond.L.Unlock()
				if err := WaitCond(ctx, cond, func() bool { return ready }); !errors.Is(err, c.want) {
					t.Errorf("WaitCond() = %v, want %v", err, c.want)
				}
				if got := time.Since(start); got != c.wantElapsed {
					t.Errorf("elapsed = %v, want %v", got, c.wantElapsed)
				}
			})
		})
	}
}
