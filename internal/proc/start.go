package proc

// 「도는 중」·「살아 있음」을 pid 번호 하나로 정하지 않는다(ht-pid-start-check, 보고서 J-11): 표식에 적은 시작 시각을 그 pid의 지금 시작
// 시각과 견준다 — 재부팅·오래 지나 그 번호를 다른 프로세스가 받았으면 「낡은 표식」. 판정 규칙은 이 한 곳(herdr-balance 떼다 만 맞춤·
// herdr-sync 배포 표식·hc-fill 배포 보류·hc-sweep Claude 세션)

import (
	"strings"
	"time"
)

// Same: pid가 살아 있고 기록한 시작 시각 start(StartTime 꼴, 빈칸 수 무관)의 그 프로세스인가. start가 비었거나(옛 꼴 표식) ps를 못
// 읽으면 참(모름 — 도는 것을 끝난 것으로 읽지 않는다). 시작 시각이 다르면 거짓(그 번호를 다른 프로세스가 받았다)
func Same(pid int, start string) bool {
	if pid <= 0 || !Alive(pid) {
		return false
	}
	if start == "" {
		return true
	}
	now, err := StartTime(pid)
	return SameStart(start, now, err)
}

// SameStart: 기록한 시작 시각 rec와 지금 잰 now(err면 못 잼)의 판정 — 다른 기계에서 잰 값도 이 규칙으로. 다르다고 확실할 때만 거짓
func SameStart(rec, now string, err error) bool {
	return rec == "" || err != nil || now == "" || strings.Join(strings.Fields(rec), " ") == strings.Join(strings.Fields(now), " ")
}

// lstartLayout: LC_ALL=C ps -o lstart 꼴(macOS·리눅스 procps 같음)
const lstartLayout = "Mon Jan _2 15:04:05 2006"

// FromUTC: UTC로 적은 lstart 꼴(Claude 세션 파일 procStart — `TZ=UTC ps -o lstart`)을 StartTime 꼴(이 기계 시간대)로. 못 풀면 빈 값(모름)
func FromUTC(s string) string {
	t, err := time.ParseInLocation(lstartLayout, strings.Join(strings.Fields(s), " "), time.UTC)
	if err != nil {
		return ""
	}
	return t.In(time.Local).Format(lstartLayout)
}
