package core

import "testing"

func TestAppSettingsValidate(t *testing.T) {
	tests := []struct {
		name    string
		lang    string
		wantErr bool
	}{
		{"空 = 跟随系统", "", false},
		{"中文", "zh", false},
		{"英文", "en", false},
		{"不支持的语言", "fr", true},
		{"乱值", "zh-CN", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := AppSettings{Lang: tt.lang}.Validate()
			if (err != nil) != tt.wantErr {
				t.Fatalf("Validate(lang=%q) err=%v, wantErr=%v", tt.lang, err, tt.wantErr)
			}
		})
	}
}
