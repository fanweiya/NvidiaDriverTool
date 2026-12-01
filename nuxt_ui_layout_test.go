package main

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNuxtLayoutAndNavigation(t *testing.T) {
	originalLang := currentLang.Load()
	t.Cleanup(func() { currentLang.Store(originalLang) })
	for _, lang := range []int32{0, 1} {
		for _, size := range [][2]int{{780, 780}, {1024, 900}} {
			t.Run(fmt.Sprintf("language%d-%dx%d", lang, size[0], size[1]), func(t *testing.T) {
				currentLang.Store(lang)
				app := &GUIApp{controlsEnabled: true, proxyMode: "system"}
				app.initNuxtUI()
				tester := ui.NewTester(app.renderView, size[0], size[1])
				for _, key := range []string{"btn_settings", "btn_about", "tab_logs", "tab_deploy"} {
					label := T(key)
					r, ok := tester.Find(label)
					if !ok || r.W <= 0 || r.H <= 0 || r.X < 0 || r.Y < 0 || r.X+r.W > float32(size[0])+1 || r.Y+r.H > float32(size[1])+1 {
						t.Fatalf("%s 没有完整显示：%+v，存在=%v", label, r, ok)
					}
				}
				if err := tester.Click(T("tab_logs")); err != nil {
					t.Fatal(err)
				}
				if app.nui.mainTab != "logs" {
					t.Fatal("点击日志标签后状态未同步")
				}
				if err := tester.Click(T("btn_settings")); err != nil {
					t.Fatal(err)
				}
				if !app.settingsOpen {
					t.Fatal("设置弹窗没有打开")
				}
				tester.Key(0, ui.KeyEscape)
				if app.settingsOpen {
					t.Fatal("Esc 没有关闭未修改的设置弹窗")
				}
			})
		}
	}
}
