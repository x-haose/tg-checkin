package storage

import "github.com/x-haose/tg-checkin/internal/core"

// seed 返回开发期示例任务, 字段与前端 mock 对齐, 方便联调。
// 接入真实 TG 后删除此文件即可。
func seed() []core.CheckinTask {
	return []core.CheckinTask{
		{
			ID: "1", PeerID: 100001, Title: "Crypto Daily 中文社区", Username: "@cryptodaily_cn",
			Kind: core.KindGroup, Members: 28401, Status: core.StatusWaiting, Time: "08:00",
			Frequency: core.FreqDaily, LangCode: "zh", Message: "/checkin", JitterSeconds: 90,
			Streak: 23, Enabled: true,
		},
		{
			ID: "2", PeerID: 100002, Title: "Web3 Gaming Guild", Username: "@web3guild",
			Kind: core.KindGroup, Members: 12044, Status: core.StatusDone, Time: "09:30",
			Frequency: core.FreqDaily, LangCode: "zh", Message: "/gm", JitterSeconds: 60,
			Streak: 15, Enabled: true,
		},
		{
			ID: "3", PeerID: 100003, Title: "NFT Alpha Calls", Username: "@nftalpha",
			Kind: core.KindGroup, Members: 8800, Status: core.StatusFailed, Time: "12:00",
			Frequency: core.FreqDaily, LangCode: "en", Message: "/checkin", JitterSeconds: 120,
			Streak: 0, Enabled: true,
		},
		{
			ID: "4", PeerID: 100004, Title: "Airdrop Hunters 空投", Username: "@airdrophunt",
			Kind: core.KindGroup, Members: 53120, Status: core.StatusDone, Time: "07:00",
			Frequency: core.FreqWeekdays, LangCode: "en", Message: "/daily", JitterSeconds: 90,
			Streak: 42, Enabled: true,
		},
		{
			ID: "5", PeerID: 100005, Title: "DailyGM Bot", Username: "@dailygmbot",
			Kind: core.KindBot, Members: 0, Status: core.StatusWaiting, Time: "18:00",
			Frequency: core.FreqDaily, LangCode: "en", Message: "/gm", JitterSeconds: 30,
			Streak: 8, Enabled: true,
		},
		{
			ID: "6", PeerID: 100006, Title: "DeFi 研究院", Username: "@defiresearch",
			Kind: core.KindGroup, Members: 6400, Status: core.StatusPaused, Time: "10:00",
			Frequency: core.FreqDaily, LangCode: "zh", Message: "/checkin", JitterSeconds: 60,
			Streak: 0, Enabled: false,
		},
	}
}
