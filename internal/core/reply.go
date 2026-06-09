package core

import "strings"

// MatchSuccess 判断一条回执是否命中任一成功词 (子串、忽略大小写、忽略首尾空白)。
// 回执常带名字/积分等动态内容, 故用包含匹配而非完全相等。空回执或无词 → 不命中。
func MatchSuccess(reply string, words []string) bool {
	r := strings.ToLower(strings.TrimSpace(reply))
	if r == "" {
		return false
	}
	for _, w := range words {
		w = strings.ToLower(strings.TrimSpace(w))
		if w != "" && strings.Contains(r, w) {
			return true
		}
	}
	return false
}
