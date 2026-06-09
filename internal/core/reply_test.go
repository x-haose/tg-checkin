package core

import "testing"

func TestMatchSuccess(t *testing.T) {
	cases := []struct {
		name  string
		reply string
		words []string
		want  bool
	}{
		{"空回复", "", []string{"签到成功"}, false},
		{"无词", "签到成功", nil, false},
		{"子串命中", "签到成功! 连续 3 天", []string{"签到成功"}, true},
		{"带名字积分仍命中", "@张三 打卡成功, 当前积分 120", []string{"打卡成功"}, true},
		{"忽略大小写", "Checked In!", []string{"checked in"}, true},
		{"多词任一命中", "你今天已经签到过了", []string{"签到成功", "已经签到"}, true},
		{"都不命中", "请先加入群组", []string{"签到成功", "打卡成功"}, false},
		{"空白词被忽略", "签到成功", []string{"  ", "签到成功"}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := MatchSuccess(c.reply, c.words); got != c.want {
				t.Fatalf("MatchSuccess(%q, %v) = %v, 期望 %v", c.reply, c.words, got, c.want)
			}
		})
	}
}
