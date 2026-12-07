package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"herdr-tools/internal/pyjson"
	"herdr-tools/internal/selfexec"
)

func sameSet(a, b []string) bool {
	m := map[string]bool{}
	for _, x := range a {
		m[x] = true
	}
	n := map[string]bool{}
	for _, x := range b {
		if !m[x] {
			return false
		}
		n[x] = true
	}
	return len(m) == len(n)
}

type seenAt struct {
	ws []string
	at time.Time
}

// reattachTries: 떼다 만 맞춤(pending)의 되붙이기가 같은 까닭으로 이만큼 이어 지면 회차마다 하지 않고 뜸을 둔다. 2초 회차로 20초 —
// 창 재시작·연결 끊김 같은 일시 오류는 대개 그 안에 풀리고, 그 뒤 회차마다 되풀이는 포커스만 옮겼다 돌린다(2026-12-02 2초마다 깜빡임).
// 뜸은 그 20초에서 두 배씩 reattachMaxWait까지 — 영영 그만두면 오래 걸린 장애가 풀린 뒤에도 사람이 pending을 지울 때까지 안 붙었다
const (
	roundEvery      = 2 * time.Second
	reattachTries   = 10
	reattachMaxWait = 10 * time.Minute
)

// retry: 탭의 되붙이기 실패 — 까닭과 이어 진 횟수, 뜸을 둔 뒤 다음 시도 때
type retry struct {
	err  string
	n    int
	next time.Time
}

// reattachWait: n번 이어 진 뒤의 뜸(n ≥ reattachTries)
func reattachWait(n int) time.Duration {
	w := time.Duration(reattachTries) * roundEvery
	for i := reattachTries; i < n && w < reattachMaxWait; i++ {
		w *= 2
	}
	return min(w, reattachMaxWait)
}

// round: --watch 한 회차. 맞춘 탭마다 「맞춤 {…}」 한 줄. 오류면 그 회차를 거기서 멈춘다(셸 판과 같다).
// 되붙이기 실패는 여기서 바로 적는다 — 「n번째」를 처음·10번마다(같은 오류 한 번만 적기에 가려 반복이 안 보였다)
func round(ctx context.Context, remote []string, seen map[string]seenAt, fails map[string]retry) error {
	now := time.Now
	ts, err := tabs(ctx)
	if err != nil {
		return err
	}
	for _, t := range ts {
		tid := t.ID
		if (strings.Contains(tid, "/") && !hasPrefix(tid, remote)) || len(t.Terminals) == 0 {
			continue
		}
		main := t.Terminals[0]
		if !truthy(main.App) {
			continue // 첫 터미널이 에이전트(지휘)인 탭만
		}
		ws := workersOf(t, main.Terminal)
		if _, err := os.Stat(pendingPath(tid)); err == nil { // 떼다 만 맞춤이 남았다(R-26) — 목록이 같아도 바로 되붙인다
			delete(seen, tid)
			f := fails[tid]
			if f.n >= reattachTries && now().Before(f.next) {
				continue // 뜸 — 사람이 pending을 지우거나 다른 실행이 맞추면 다시 센다
			}
			r, err := balance(ctx, main.Terminal, nil, nil)
			if err != nil { // 되붙이기가 실패해도 다른 탭은 이 회차에 맞춘다
				if ctx.Err() != nil {
					return err
				}
				if f.err != err.Error() {
					f = retry{err: err.Error()}
				}
				f.n++
				if f.n >= reattachTries {
					f.next = now().Add(reattachWait(f.n))
				}
				fails[tid] = f
				if f.n == 1 || f.n%10 == 0 {
					fmt.Printf("%s 되붙이기 실패 %s %d번째: %v\n", stamp(), tid, f.n, err)
				}
				if f.n == reattachTries {
					fmt.Printf("%s !! 사람이 볼 것: 탭 %s 되붙이기가 같은 까닭으로 %d번 이어 짐 — 회차마다 하지 않고 뜸을 두고(최대 %s) 다시(%s 를 보고 지우면 바로 다시)\n",
						stamp(), tid, f.n, reattachMaxWait, pendingPath(tid))
				}
				continue
			}
			delete(fails, tid)
			fmt.Println(stamp(), "맞춤", pyjson.Dumps(r, false))
			continue
		}
		delete(fails, tid)
		last, ok := saved(tid)
		if !ok {
			if err := save(tid, ws); err != nil { // 처음 보는 탭은 지금 배치를 기준으로 삼는다
				return err
			}
			continue
		}
		if sameSet(ws, last) {
			delete(seen, tid)
			continue
		}
		prev, ok := seen[tid]
		if !ok || !sameSet(prev.ws, ws) {
			seen[tid] = seenAt{ws, now()}
			continue
		}
		if now().Sub(prev.at) < 4*time.Second {
			continue
		}
		delete(seen, tid)
		r, err := balance(ctx, main.Terminal, nil, nil)
		if err != nil {
			return err
		}
		fmt.Println(stamp(), "맞춤", pyjson.Dumps(r, false))
	}
	return nil
}

func hasPrefix(s string, ps []string) bool {
	for _, p := range ps {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

func stamp() string { return time.Now().Format("2006-01-02 15:04:05") }

// watch: 2초 회차. ctx가 끝나면(TERM·INT) 돌던 herdr-app 호출을 끊고 돌아온다(worker를 떼던 맞춤만은 마치고 — balance)
func watch(ctx context.Context) {
	remote := remotePrefixes(ctx)
	seen, fails := map[string]seenAt{}, map[string]retry{}
	lastErr, hadErr := "", false
	self := selfexec.New("herdr-balance", func(l string) { fmt.Println(stamp(), l) })
	for {
		self.Check() // 회차 사이 — 새 판이 깔렸으면 그 판으로 이어 돈다(잠금은 exec 때 풀리고 새 판이 다시 쥔다)
		select {
		case <-ctx.Done():
			return
		case <-time.After(roundEvery):
		}
		err := round(ctx, remote, seen, fails)
		if ctx.Err() != nil {
			return // 끊은 호출의 오류는 적지 않는다
		}
		if err != nil {
			if !hadErr || err.Error() != lastErr { // 창이 없거나 일시 오류: 같은 오류는 한 번만 남기고 다음 회차에 다시
				fmt.Println(stamp(), err)
				lastErr, hadErr = err.Error(), true
			}
			continue
		}
		hadErr = false
	}
}
