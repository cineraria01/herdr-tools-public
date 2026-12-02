package workermac

// 저장소 폴더 — worker.repo 후보(그 기계 $HOME 기준, 빈칸으로 나눔)에서 신뢰 기본값과 hc 문맥 읽기 점검을 얻는다.
// 옛 판은 기본값이 보호 폴더(Documents/app)였고 hc 문맥 점검도 일에 필요 없는 ~/Documents를 읽었다(2026-12-03 ht-backlog-lane-1203 8번 —
// 워커 저장소는 보호 폴더 밖으로 옮겨졌다).

import "strings"

// DefaultTrust: worker.trust가 없을 때 — worker.repo 후보마다 그 부모 폴더(부모가 $HOME이면 후보 자신), 차례대로 겹침 없이.
// 워크트리(<저장소>.wt/…)는 저장소의 형제라 부모의 신뢰를 따른다. 후보가 없으면 빈 값
func DefaultTrust(repos string) string {
	seen := map[string]bool{}
	var r []string
	for _, d := range strings.Fields(repos) {
		p := strings.TrimRight(d, "/")
		if i := strings.LastIndex(p, "/"); i > 0 {
			p = p[:i]
		}
		if p != "" && !seen[p] {
			seen[p] = true
			r = append(r, p)
		}
	}
	return strings.Join(r, " ")
}

// RepoReadScript: hc 문맥(코어가 띄운 sh)에서 worker.repo 후보 가운데 처음 있는 폴더를 읽어 본다 — 한 줄 「ok <후보>」·「no <후보>」
// (읽기 거부 — 보호 폴더면 TCC), 하나도 없으면 「none」. 후보는 따옴표로 넘겨 *·?를 펼치지 않는다
func RepoReadScript(repos string) string {
	var q []string
	for _, d := range strings.Fields(repos) {
		q = append(q, Quote(d))
	}
	return `for d in ` + strings.Join(q, " ") + `; do [ -d "$HOME/$d" ] || continue; if ls "$HOME/$d" >/dev/null 2>&1; then echo "ok $d"; else echo "no $d"; fi; exit 0; done; echo none`
}
