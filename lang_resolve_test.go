package main

import "testing"

// TestResolveLangPrecedence 验证启动语言优先级：命令行指定 > 已保存选择 > 系统界面语言。
func TestResolveLangPrecedence(t *testing.T) {
	cases := []struct {
		name   string
		flag   string
		saved  Lang
		system Lang
		want   Lang
	}{
		{"命令行英文优先于已保存与系统", "en", LangZH, LangZH, LangEN},
		{"命令行中文优先于已保存与系统", "zh", LangEN, LangEN, LangZH},
		{"已保存选择优先于系统语言", "", LangEN, LangZH, LangEN},
		{"无保存时跟随系统英文", "", "", LangEN, LangEN},
		{"无保存时跟随系统中文", "", "", LangZH, LangZH},
	}
	for _, c := range cases {
		if got := resolveLang(c.flag, c.saved, c.system); got != c.want {
			t.Fatalf("%s: resolveLang(%q, %q, %q) = %q, 期望 %q", c.name, c.flag, c.saved, c.system, got, c.want)
		}
	}
}

// TestSystemUILangIsSupported 验证系统语言检测结果落在受支持的语言内。
func TestSystemUILangIsSupported(t *testing.T) {
	got := systemUILang()
	if got != LangZH && got != LangEN {
		t.Fatalf("systemUILang() = %q, 期望 zh 或 en", got)
	}
}
