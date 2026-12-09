package main

import (
	"strings"
	"testing"
)

// 결함 4c66c22d: 표에서 빠진 레인의 옛 주소를 이름 없는 터미널(name 칸 없음·null)이 다시 쓰면 hc get 확인이 「그 이름의 살아 있는 에이전트일
// 수 있음」으로 읽어 죽음을 영영 미루고(DEADWAIT) 바퀴마다 hc get을 다시 불렀다. 이름이 그 레인이 아니면(빈 이름 포함) 그 레인은 죽었다
func TestDeadTickUnnamedReuseIsDead(t *testing.T) {
	for _, c := range []struct{ name, nameField string }{
		{"name 칸 없음", ``},
		{"name null", `"name":null,`},
		{"빈 이름", `"name":"",`},
	} {
		t.Run(c.name, func(t *testing.T) {
			k := rvFx(t)
			TERMS = nil
			k.wr("seen.tsv", "m\tw1\tm/w1\n")
			body := `echo '{"address":"m/w1",` + c.nameField + `"created_ms":1700000000000,"state":"live","cwd":"/w","status":{"app":"claude-code","state":"working"}}'; exit 0`
			k.wr("hc", strings.Replace(k.read("hc"), "case \"$1\" in\n", "[ \"$1\" != get ] || [ \"$2\" != m/w1 ] || { "+body+"; }\ncase \"$1\" in\n", 1))
			deadTick()
			if !rvHas(readRows(rvFile()), "w1", "r1", "m/w1", "죽음") || !strings.Contains(k.read("lane.log"), "report 막힘") {
				t.Fatalf("이름 없는 재사용은 죽음·막힘 한 번:\n%s", k.read("lane.log"))
			}
			if s := seenText(); s != "" {
				t.Fatalf("미루지 않는다(DEADWAIT 없음): seen %q", s)
			}
			k.wr("seen.tsv", seenText())
			deadTick() // 다음 바퀴: 이미 알렸으니 hc get을 다시 부르지 않는다
			if g := strings.Count(k.read("hc.log"), "get m/w1 "); g != 1 {
				t.Fatalf("hc get은 첫 바퀴 한 번: %d\n%s", g, k.read("hc.log"))
			}
		})
	}
}
