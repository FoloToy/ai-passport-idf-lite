// Case 02: Offline Pixel Pet ("Momo" -> "Pip")
// Matches CodeLabs Case 02 acceptance criteria:
// - Startup: Momo, small animal, Happy 0, OK: Feed
// - Each short press & release of OK feeds once (+1 Happy, jump/blink animation)
// - Long presses ignored (never repeats feeds)
#include "app_case.h"
#include "lvgl.h"

#ifndef PET_NAME
#define PET_NAME "Momo"
#endif

#ifndef PET_USE_BLINK
#define PET_USE_BLINK 0
#endif

static int s_happy = 0;
static lv_obj_t *s_happy_lbl = NULL;
static lv_obj_t *s_pet_body = NULL;
static lv_obj_t *s_eye_l = NULL;
static lv_obj_t *s_eye_r = NULL;
static lv_timer_t *s_anim_timer = NULL;

static const int PET_BASE_Y = 128;

static void reset_pet_pose(lv_timer_t *t)
{
    lv_timer_delete(t);
    s_anim_timer = NULL;
    if (s_pet_body) {
        lv_obj_set_y(s_pet_body, PET_BASE_Y);
    }
    if (s_eye_l && s_eye_r) {
        lv_obj_set_height(s_eye_l, 12);
        lv_obj_set_height(s_eye_r, 12);
    }
}

static void trigger_pet_feedback(void)
{
    if (s_anim_timer) {
        lv_timer_delete(s_anim_timer);
        s_anim_timer = NULL;
    }
#if PET_USE_BLINK
    if (s_eye_l && s_eye_r) {
        lv_obj_set_height(s_eye_l, 3);
        lv_obj_set_height(s_eye_r, 3);
    }
#else
    if (s_pet_body) {
        lv_obj_set_y(s_pet_body, PET_BASE_Y - 22);
    }
#endif
    s_anim_timer = lv_timer_create(reset_pet_pose, 220, NULL);
}

void app_case_start(void)
{
    s_happy = 0;

    lv_obj_t *scr = lv_obj_create(NULL);
    lv_obj_set_style_bg_color(scr, lv_color_hex(0xFFFBEB), 0);
    lv_obj_set_style_bg_opa(scr, LV_OPA_COVER, 0);
    lv_obj_clear_flag(scr, LV_OBJ_FLAG_SCROLLABLE);

    lv_obj_t *name = lv_label_create(scr);
    lv_obj_set_style_text_font(name, &lv_font_montserrat_28, 0);
    lv_obj_set_style_text_color(name, lv_color_hex(0x1E293B), 0);
    lv_label_set_text(name, PET_NAME);
    lv_obj_align(name, LV_ALIGN_TOP_MID, 0, 26);

    s_happy_lbl = lv_label_create(scr);
    lv_obj_set_style_text_font(s_happy_lbl, &lv_font_montserrat_20, 0);
    lv_obj_set_style_text_color(s_happy_lbl, lv_color_hex(0xEA580C), 0);
    lv_label_set_text(s_happy_lbl, "Happy 0");
    lv_obj_align(s_happy_lbl, LV_ALIGN_TOP_MID, 0, 68);

    // Cute pixel cat/puppy block sprite
    s_pet_body = lv_obj_create(scr);
    lv_obj_set_size(s_pet_body, 96, 84);
    lv_obj_set_pos(s_pet_body, 72, PET_BASE_Y);
    lv_obj_set_style_bg_color(s_pet_body, lv_color_hex(0xF59E0B), 0);
    lv_obj_set_style_bg_opa(s_pet_body, LV_OPA_COVER, 0);
    lv_obj_set_style_border_color(s_pet_body, lv_color_hex(0x78350F), 0);
    lv_obj_set_style_border_width(s_pet_body, 4, 0);
    lv_obj_set_style_radius(s_pet_body, 14, 0);
    lv_obj_clear_flag(s_pet_body, LV_OBJ_FLAG_SCROLLABLE);

    s_eye_l = lv_obj_create(s_pet_body);
    lv_obj_set_size(s_eye_l, 12, 12);
    lv_obj_set_pos(s_eye_l, 16, 18);
    lv_obj_set_style_bg_color(s_eye_l, lv_color_hex(0x1E293B), 0);
    lv_obj_set_style_border_width(s_eye_l, 0, 0);
    lv_obj_set_style_radius(s_eye_l, 4, 0);

    s_eye_r = lv_obj_create(s_pet_body);
    lv_obj_set_size(s_eye_r, 12, 12);
    lv_obj_set_pos(s_eye_r, 52, 18);
    lv_obj_set_style_bg_color(s_eye_r, lv_color_hex(0x1E293B), 0);
    lv_obj_set_style_border_width(s_eye_r, 0, 0);
    lv_obj_set_style_radius(s_eye_r, 4, 0);

    lv_obj_t *mouth = lv_label_create(s_pet_body);
    lv_obj_set_style_text_font(mouth, &lv_font_montserrat_20, 0);
    lv_obj_set_style_text_color(mouth, lv_color_hex(0x78350F), 0);
    lv_label_set_text(mouth, "w");
    lv_obj_align(mouth, LV_ALIGN_BOTTOM_MID, 0, -8);

    lv_obj_t *hint = lv_label_create(scr);
    lv_obj_set_style_text_font(hint, &lv_font_montserrat_16, 0);
    lv_obj_set_style_text_color(hint, lv_color_hex(0x475569), 0);
    lv_label_set_text(hint, "OK: Feed");
    lv_obj_align(hint, LV_ALIGN_BOTTOM_MID, 0, -24);

    lv_screen_load(scr);
}

void app_case_on_key(bsp_btn_t button, bsp_btn_ev_t event)
{
    // Strictly respond ONLY to short press + release (BSP_BTN_CLICK).
    // Long presses (BSP_BTN_LONG) and hold events are ignored.
    if (button != BSP_BTN_OK || event != BSP_BTN_CLICK) return;

    s_happy++;
    if (s_happy_lbl) {
        lv_label_set_text_fmt(s_happy_lbl, "Happy %d", s_happy);
    }
    trigger_pet_feedback();
}
