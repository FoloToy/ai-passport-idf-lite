// Case 03: Offline Pomodoro Timer (01:00 -> 25:00)
// Matches CodeLabs Case 03 acceptance criteria:
// - Startup: Focus + 01:00, idle (does not auto-start)
// - Short press OK: start -> pause (shows Paused, freezes time) -> resume
// - Monotonic esp_timer_get_time() elapsed tracking so pauses consume zero focus time
// - At 00:00: stop and show Break; short press OK resets to Focus + 01:00 idle
#include "app_case.h"
#include "esp_timer.h"
#include "lvgl.h"

#ifndef POMODORO_MINUTES
#define POMODORO_MINUTES 1
#endif

typedef enum {
    POMO_IDLE = 0,
    POMO_RUNNING,
    POMO_PAUSED,
    POMO_BREAK,
} pomo_state_t;

static const int64_t FOCUS_TOTAL_MS = (int64_t)POMODORO_MINUTES * 60 * 1000;

static pomo_state_t s_state = POMO_IDLE;
static int64_t s_remaining_ms = FOCUS_TOTAL_MS;
static int64_t s_run_start_us = 0;
static int64_t s_run_base_ms = FOCUS_TOTAL_MS;

static lv_obj_t *s_status_lbl = NULL;
static lv_obj_t *s_time_lbl = NULL;
static lv_obj_t *s_hint_lbl = NULL;
static lv_timer_t *s_ui_timer = NULL;

static void render_ui(void)
{
    if (!s_status_lbl || !s_time_lbl || !s_hint_lbl) return;

    int64_t show_ms = s_remaining_ms;
    if (show_ms < 0) show_ms = 0;
    int total_sec = (int)((show_ms + 999) / 1000);
    if (s_state == POMO_BREAK) total_sec = 0;

    int mm = total_sec / 60;
    int ss = total_sec % 60;
    lv_label_set_text_fmt(s_time_lbl, "%02d:%02d", mm, ss);

    switch (s_state) {
        case POMO_IDLE:
            lv_label_set_text(s_status_lbl, "Focus");
            lv_obj_set_style_text_color(s_status_lbl, lv_color_hex(0x38BDF8), 0);
            lv_label_set_text(s_hint_lbl, "OK: Start");
            break;
        case POMO_RUNNING:
            lv_label_set_text(s_status_lbl, "Focus");
            lv_obj_set_style_text_color(s_status_lbl, lv_color_hex(0x22C55E), 0);
            lv_label_set_text(s_hint_lbl, "OK: Pause");
            break;
        case POMO_PAUSED:
            lv_label_set_text(s_status_lbl, "Paused");
            lv_obj_set_style_text_color(s_status_lbl, lv_color_hex(0xF59E0B), 0);
            lv_label_set_text(s_hint_lbl, "OK: Resume");
            break;
        case POMO_BREAK:
            lv_label_set_text(s_status_lbl, "Break");
            lv_obj_set_style_text_color(s_status_lbl, lv_color_hex(0xA855F7), 0);
            lv_label_set_text(s_hint_lbl, "OK: Reset");
            break;
    }
}

static void on_tick(lv_timer_t *t)
{
    (void)t;
    if (s_state != POMO_RUNNING) return;

    int64_t elapsed_ms = (esp_timer_get_time() - s_run_start_us) / 1000;
    s_remaining_ms = s_run_base_ms - elapsed_ms;
    if (s_remaining_ms <= 0) {
        s_remaining_ms = 0;
        s_state = POMO_BREAK;
    }
    render_ui();
}

void app_case_start(void)
{
    s_state = POMO_IDLE;
    s_remaining_ms = FOCUS_TOTAL_MS;

    lv_obj_t *scr = lv_obj_create(NULL);
    lv_obj_set_style_bg_color(scr, lv_color_hex(0x0F172A), 0);
    lv_obj_set_style_bg_opa(scr, LV_OPA_COVER, 0);
    lv_obj_clear_flag(scr, LV_OBJ_FLAG_SCROLLABLE);

    s_status_lbl = lv_label_create(scr);
    lv_obj_set_style_text_font(s_status_lbl, &lv_font_montserrat_28, 0);
    lv_obj_align(s_status_lbl, LV_ALIGN_TOP_MID, 0, 44);

    s_time_lbl = lv_label_create(scr);
    lv_obj_set_style_text_font(s_time_lbl, &lv_font_montserrat_48, 0);
    lv_obj_set_style_text_color(s_time_lbl, lv_color_hex(0xF8FAFC), 0);
    lv_obj_align(s_time_lbl, LV_ALIGN_CENTER, 0, 0);

    s_hint_lbl = lv_label_create(scr);
    lv_obj_set_style_text_font(s_hint_lbl, &lv_font_montserrat_16, 0);
    lv_obj_set_style_text_color(s_hint_lbl, lv_color_hex(0x94A3B8), 0);
    lv_obj_align(s_hint_lbl, LV_ALIGN_BOTTOM_MID, 0, -28);

    render_ui();
    lv_screen_load(scr);
    s_ui_timer = lv_timer_create(on_tick, 100, NULL);
}

void app_case_on_key(bsp_btn_t button, bsp_btn_ev_t event)
{
    if (button != BSP_BTN_OK || event != BSP_BTN_CLICK) return;

    switch (s_state) {
        case POMO_IDLE:
        case POMO_PAUSED:
            s_run_base_ms = s_remaining_ms;
            s_run_start_us = esp_timer_get_time();
            s_state = POMO_RUNNING;
            break;
        case POMO_RUNNING: {
            int64_t elapsed_ms = (esp_timer_get_time() - s_run_start_us) / 1000;
            s_remaining_ms = s_run_base_ms - elapsed_ms;
            if (s_remaining_ms < 0) s_remaining_ms = 0;
            s_state = (s_remaining_ms == 0) ? POMO_BREAK : POMO_PAUSED;
            break;
        }
        case POMO_BREAK:
            s_remaining_ms = FOCUS_TOTAL_MS;
            s_state = POMO_IDLE;
            break;
    }
    render_ui();
}
