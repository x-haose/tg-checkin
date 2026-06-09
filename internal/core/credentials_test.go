package core

import "testing"

func TestAPICredentials(t *testing.T) {
	cases := []struct {
		name      string
		c         APICredentials
		custom    bool
		validErr  bool
		wantAppID int
	}{
		{"空 = 用默认", APICredentials{}, false, false, DefaultAppID},
		{"合法自定义", APICredentials{AppID: 123456, AppHash: "0123456789abcdef0123456789abcdef"}, true, false, 123456},
		{"填了 hash 但 app_id 为 0", APICredentials{AppID: 0, AppHash: "0123456789abcdef0123456789abcdef"}, true, true, 0}, // 非空 hash → custom, 但 app_id 非法
		{"app_id 负", APICredentials{AppID: -1, AppHash: "0123456789abcdef0123456789abcdef"}, true, true, -1},
		{"hash 太短", APICredentials{AppID: 123, AppHash: "abc"}, true, true, 123},
		{"hash 非十六进制", APICredentials{AppID: 123, AppHash: "zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz"}, true, true, 123},
		{"只填 app_id 缺 hash", APICredentials{AppID: 123}, true, true, 123},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.c.IsCustom(); got != tc.custom {
				t.Errorf("IsCustom = %v, 期望 %v", got, tc.custom)
			}
			err := tc.c.Validate()
			if (err != nil) != tc.validErr {
				t.Errorf("Validate err = %v, 期望出错=%v", err, tc.validErr)
			}
			if id, _ := tc.c.Resolve(); id != tc.wantAppID {
				t.Errorf("Resolve appID = %d, 期望 %d", id, tc.wantAppID)
			}
		})
	}
}
