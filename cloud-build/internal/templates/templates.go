package templates

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/FoloToy/ai-passport-idf-lite/cloud-build/internal/protocol"
)

const defaultAppCaseH = `// main/app_case.h
// Single-entry application slot for AI Passport CodeLabs fast iteration.
// Both functions are invoked while the caller holds bsp_lvgl_lock().
#pragma once

#include "bsp_button.h"

void app_case_start(void);
void app_case_on_key(bsp_btn_t button, bsp_btn_ev_t event);
`

type spec struct {
	ID            string
	Name          string
	NameEn        string
	Description   string
	DescriptionEn string
	File          string
}

var catalog = []spec{
	{
		ID:            "badge",
		Name:          "电子工卡",
		NameEn:        "Name Badge",
		Description:   "离线竖屏电子工卡，短按 OK 键在名片页与详情页之间切换",
		DescriptionEn: "Offline portrait name badge; short press OK to toggle details page",
		File:          "case01_badge.c",
	},
	{
		ID:            "pet",
		Name:          "电子宠物",
		NameEn:        "Pixel Pet",
		Description:   "离线像素电子宠物，短按 OK 键喂食并触发跳跃动画与心情值 +1",
		DescriptionEn: "Offline pixel pet; short press OK to feed with jump animation and Happy +1",
		File:          "case02_pet.c",
	},
	{
		ID:            "pomodoro",
		Name:          "离线番茄钟",
		NameEn:        "Offline Pomodoro",
		Description:   "专注/暂停/休息循环计时器，使用单调时钟保证暂停不扣时",
		DescriptionEn: "Focus/Pause/Break timer with monotonic clock",
		File:          "case03_pomodoro.c",
	},
	{
		ID:            "starter",
		Name:          "空白起步模板",
		NameEn:        "Blank Starter",
		Description:   "最简 LVGL + 按键事件骨架，适合从零自由创作",
		DescriptionEn: "Minimal LVGL + button callback skeleton for custom creations",
		File:          "starter_app_case.c",
	},
}

// Load reads case templates from casesDir and header from appCaseHPath.
func Load(casesDir, appCaseHPath string) ([]protocol.Template, error) {
	headerBytes, err := os.ReadFile(appCaseHPath)
	headerContent := defaultAppCaseH
	if err == nil && len(headerBytes) > 0 {
		headerContent = string(headerBytes)
	}

	out := make([]protocol.Template, 0, len(catalog))
	for _, s := range catalog {
		p := filepath.Join(casesDir, s.File)
		raw, err := os.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("load template %s (%s): %w", s.ID, p, err)
		}
		out = append(out, protocol.Template{
			ID:            s.ID,
			Name:          s.Name,
			NameEn:        s.NameEn,
			Description:   s.Description,
			DescriptionEn: s.DescriptionEn,
			EditableFiles: []string{"main/app_case.c", "main/app_case.h"},
			Files: []protocol.SourceFile{
				{Path: "main/app_case.c", Content: string(raw)},
				{Path: "main/app_case.h", Content: headerContent},
			},
		})
	}
	return out, nil
}
