package gitx

// 저장소 식별자(watch-project-route, 2026-11-24 — hc-lane에서 옮김, ht-wait-age-escalate: hc-fill도 프로젝트 항목 사건의 13칸 저장소를
// 같은 값으로 싣는다): origin 주소를 정규화한 「호스트/경로」. 클론 경로는 기계마다 달라 쓰지 않는다

import (
	"net/url"
	"strings"
)

// RepoID: origin 주소 → 「호스트/경로」(소문자, 사용자·포트·끝 .git·/ 뗌). scp 꼴(git@h:o/r.git)·ssh://·https:// 모두 같은 값.
// 로컬 경로·file:·빈 값·이상한 글자·200바이트 넘음은 ""(모름 — 받는 지휘를 좁히지 않는다)
func RepoID(u string) string {
	u = strings.TrimSpace(u)
	host, path := "", ""
	if strings.Contains(u, "://") {
		p, err := url.Parse(u)
		if err != nil || p.Scheme == "file" {
			return ""
		}
		host, path = p.Hostname(), p.Path
	} else if h, p, ok := strings.Cut(u, ":"); ok && !strings.Contains(h, "/") && len(h) > 1 { // 한 글자는 드라이브 문자(C:/…)
		if i := strings.LastIndex(h, "@"); i >= 0 {
			h = h[i+1:]
		}
		host, path = h, p
	}
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	id := strings.ToLower(host + "/" + strings.Trim(path, "/"))
	if host == "" || path == "" || !RepoIDOk(id) {
		return ""
	}
	return id
}

// RepoIDOk: 사건 칸·파일 줄에 실을 수 있는 식별자 꼴인가(옛 판·손으로 쓴 줄의 13칸도 이것으로 거른다)
func RepoIDOk(s string) bool {
	return s != "" && s != "-" && len(s) <= 200 && strings.Contains(s, "/") &&
		strings.Trim(s, "abcdefghijklmnopqrstuvwxyz0123456789._~+/-") == ""
}
