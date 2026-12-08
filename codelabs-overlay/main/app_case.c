// main/app_case.c
// Starter placeholder for CodeLabs exercises. Replace this file to implement
// Case 01 (Name Badge), Case 02 (Pixel Pet), or Case 03 (Pomodoro Timer).
#include "app_case.h"
#include "lvgl.h"

static lv_obj_t *s_hint_label = NULL;

void app_case_start(void)
{
    lv_obj_t *scr = lv_obj_create(NULL);
    lv_obj_set_style_bg_color(scr, lv_color_hex(0x0F172A), 0);
    lv_obj_set_style_bg_opa(scr, LV_OPA_COVER, 0);

    lv_obj_t *title = lv_label_create(scr);
    lv_obj_set_style_text_font(title, &lv_font_montserrat_28, 0);
    lv_obj_set_style_text_color(title, lv_color_hex(0xF8FAFC), 0);
    lv_label_set_text(title, "AI Passport");
    lv_obj_align(title, LV_ALIGN_CENTER, 0, -24);

    s_hint_label = lv_label_create(scr);
    lv_obj_set_style_text_font(s_hint_label, &lv_font_montserrat_16, 0);
    lv_obj_set_style_text_color(s_hint_label, lv_color_hex(0x94A3B8), 0);
    lv_label_set_text(s_hint_label, "Ready for CodeLabs");
    lv_obj_align(s_hint_label, LV_ALIGN_CENTER, 0, 20);

    lv_screen_load(scr);
}

void app_case_on_key(bsp_btn_t button, bsp_btn_ev_t event)
{
    if (!s_hint_label) return;
    if (button == BSP_BTN_OK && event == BSP_BTN_CLICK) {
        lv_label_set_text(s_hint_label, "OK Clicked!");
    }
}
