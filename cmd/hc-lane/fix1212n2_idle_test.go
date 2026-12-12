package main

// ht-audit-fix-1212 N2 L8: watch 한가 끝냄의 「이 지휘의 살아 있는 레인」 — parent가 없는 레인(hc-fill이 띄움)은 레인 기록의 주인으로 가린다.
// 다른 지휘가 주인이면 이 watch의 레인이 아니고, 주인을 모르면(기록 없음·「-」·「*」) 지금처럼 이 지휘 것으로 친다(옛 판은 parent 없는 레인
// 하나가 모든 지휘의 watch를 한가로 못 끝내게 했다)

import (
	"os"
	"path/filepath"
	"testing"

	"herdr-tools/internal/hcjson"
)

func TestN2IdleLaneOwner(t *testing.T) {
	for _, c := range []struct {
		name, ls, recs string
		rl             []string
		want           bool
	}{
		{"남의 주인", `{"address":"t9","state":"live","name":"l9"}`, "t9\tl9\ttb\n", nil, false},
		{"내 주인", `{"address":"t9","state":"live","name":"l9"}`, "t9\tl9\tta\n", nil, true},
		{"기계 붙은 내 주인", `{"address":"t9","state":"live","name":"l9"}`, "t9\tl9\tbox-1/ta\n", nil, true},
		{"주인 모름", `{"address":"t9","state":"live","name":"l9"}`, "t9\tl9\t-\n", nil, true},
		{"주인 없음 표시", `{"address":"t9","state":"live","name":"l9"}`, "t9\tl9\t*\n", nil, true},
		{"기록 없음", `{"address":"t9","state":"live","name":"l9"}`, "", nil, true},
		{"원격 대기열 기록의 남의 주인", `{"address":"w1/t9","state":"live","name":"l9"}`, "", []string{"w1/t9\tl9\ttb"}, false},
		{"원격 대기열 기록의 내 주인", `{"address":"w1/t9","state":"live","name":"l9"}`, "", []string{"w1/t9\tl9\tta"}, true},
		{"parent가 나", `{"address":"t9","state":"live","name":"l9","parent":"ta"}`, "t9\tl9\ttb\n", nil, true},
		{"parent가 남", `{"address":"t9","state":"live","name":"l9","parent":"tb"}`, "t9\tl9\tta\n", nil, false},
		{"끝난 레인", `{"address":"t9","state":"finished","name":"l9"}`, "t9\tl9\tta\n", nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := t.TempDir()
			if err := os.WriteFile(filepath.Join(d, "lanes.tsv"), []byte(c.recs), 0o644); err != nil {
				t.Fatal(err)
			}
			tls, err := hcjson.ParseList([]byte(`{"terminals":[{"cwd":"/w",` + c.ls[1:] + `]}`))
			if err != nil || len(tls.Terminals) != 1 || tls.Terminals[0].Unknown != "" {
				t.Fatalf("hc ls 꼴: %v %+v", err, tls)
			}
			e := &ev{ed: d, wto: "ta", tls: tls, rlanes: c.rl}
			if got := e.myLaneLive(); got != c.want {
				t.Fatalf("myLaneLive %v, 바람 %v", got, c.want)
			}
		})
	}
}
