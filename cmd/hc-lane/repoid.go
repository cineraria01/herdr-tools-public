// repoid.go: 레인의 저장소를 기계와 무관하게 가리키는 식별자 — origin 주소를 정규화한 「호스트/경로」(watch-project-route, 2026-11-24).
// 사건 13칸과 지휘 저장소 기록(coordrepo.<주소>)이 이것으로 견준다. 클론 경로는 기계마다 달라 쓰지 않는다
package main

import (
	"os"

	"herdr-tools/internal/gitx"
)

// repoID·repoIDok: gitx.RepoID·RepoIDOk(hc-fill도 같은 값을 싣는다 — 정규화 규칙은 그 파일)
func repoID(u string) string { return gitx.RepoID(u) }

func repoIDok(s string) bool { return gitx.RepoIDOk(s) }

// repoHere: 지금 폴더 저장소의 식별자 — insteadOf를 풀지 않은 origin 원문(git config, 기계마다 다른 insteadOf가 끼지 않게). 실패·없음은 ""
func repoHere() string {
	u, rc := capt(10, errDrop, "git", "config", "--get", "remote.origin.url")
	if rc != 0 {
		return ""
	}
	return repoID(u)
}

// reportRepo: report가 13칸에 실을 저장소 — HC_LANE_REPO_ID(제출처럼 남의 이름으로 적되 그 저장소 안에서 부르는 길이 준다), 아니면
// --name 없이 부를 때만 지금 폴더의 저장소(--name은 hc-fill·hc-sweep처럼 다른 폴더에서 남의 레인을 적는 길이라 모름)
func reportRepo(named bool) string {
	if v, ok := os.LookupEnv("HC_LANE_REPO_ID"); ok {
		if repoIDok(v) {
			return v
		}
		return ""
	}
	if named {
		return ""
	}
	return repoHere()
}
