// Case 01: Offline Portrait Name Badge (240x320)
// Matches CodeLabs Case 01 acceptance criteria:
// - Brief welcome -> Name page with single top brand "FOLO LAB" and largest "ALEX LEE"
// - Short press OK -> Details page showing "Developer"
// - Short press OK -> Return to Name page
#include "app_case.h"
#include "lvgl.h"

#ifndef BADGE_NAME
#define BADGE_NAME "ALEX LEE"
#endif

typedef enum {
    PAGE_WELCOME = 0,
    PAGE_NAME,
    PAGE_DETAILS,
} badge_page_t;

static badge_page_t s_page = PAGE_WELCOME;
static lv_obj_t *s_scr = NULL;
static lv_obj_t *s_welcome_box = NULL;
static lv_obj_t *s_name_box = NULL;
static lv_obj_t *s_details_box = NULL;
static lv_timer_t *s_welcome_timer = NULL;

static void show_page(badge_page_t page)
{
    s_page = page;
    if (!s_welcome_box || !s_name_box || !s_details_box) return;

    if (page == PAGE_WELCOME) {
        lv_obj_clear_flag(s_welcome_box, LV_OBJ_FLAG_HIDDEN);
        lv_obj_add_flag(s_name_box, LV_OBJ_FLAG_HIDDEN);
        lv_obj_add_flag(s_details_box, LV_OBJ_FLAG_HIDDEN);
    } else if (page == PAGE_NAME) {
        lv_obj_add_flag(s_welcome_box, LV_OBJ_FLAG_HIDDEN);
        lv_obj_clear_flag(s_name_box, LV_OBJ_FLAG_HIDDEN);
        lv_obj_add_flag(s_details_box, LV_OBJ_FLAG_HIDDEN);
    } else {
        lv_obj_add_flag(s_welcome_box, LV_OBJ_FLAG_HIDDEN);
        lv_obj_add_flag(s_name_box, LV_OBJ_FLAG_HIDDEN);
        lv_obj_clear_flag(s_details_box, LV_OBJ_FLAG_HIDDEN);
    }
}

static void on_welcome_done(lv_timer_t *t)
{
    lv_timer_delete(t);
    s_welcome_timer = NULL;
    if (s_page == PAGE_WELCOME) {
        show_page(PAGE_NAME);
    }
}

static lv_obj_t *make_fullscreen_container(lv_obj_t *parent, uint32_t bg_hex)
{
    lv_obj_t *box = lv_obj_create(parent);
    lv_obj_set_size(box, 240, 320);
    lv_obj_set_pos(box, 0, 0);
    lv_obj_set_style_bg_color(box, lv_color_hex(bg_hex), 0);
    lv_obj_set_style_bg_opa(box, LV_OPA_COVER, 0);
    lv_obj_set_style_border_width(box, 0, 0);
    lv_obj_set_style_radius(box, 0, 0);
    lv_obj_set_style_pad_all(box, 0, 0);
    lv_obj_clear_flag(box, LV_OBJ_FLAG_SCROLLABLE);
    return box;
}

void app_case_start(void)
{
    s_scr = lv_obj_create(NULL);
    lv_obj_set_style_bg_color(s_scr, lv_color_hex(0x0B1220), 0);
    lv_obj_set_style_bg_opa(s_scr, LV_OPA_COVER, 0);
    lv_obj_clear_flag(s_scr, LV_OBJ_FLAG_SCROLLABLE);

    // 1. Brief Welcome view
    s_welcome_box = make_fullscreen_container(s_scr, 0x0B1220);
    lv_obj_t *w_lbl = lv_label_create(s_welcome_box);
    lv_obj_set_style_text_font(w_lbl, &lv_font_montserrat_28, 0);
    lv_obj_set_style_text_color(w_lbl, lv_color_hex(0x38BDF8), 0);
    lv_label_set_text(w_lbl, "WELCOME");
    lv_obj_align(w_lbl, LV_ALIGN_CENTER, 0, 0);

    // 2. Main Name Badge page (single top brand + largest name)
    s_name_box = make_fullscreen_container(s_scr, 0x0F172A);
    lv_obj_t *header = lv_obj_create(s_name_box);
    lv_obj_set_size(header, 240, 68);
    lv_obj_set_pos(header, 0, 0);
    lv_obj_set_style_bg_color(header, lv_color_hex(0x1D4ED8), 0);
    lv_obj_set_style_bg_opa(header, LV_OPA_COVER, 0);
    lv_obj_set_style_border_width(header, 0, 0);
    lv_obj_set_style_radius(header, 0, 0);
    lv_obj_clear_flag(header, LV_OBJ_FLAG_SCROLLABLE);

    lv_obj_t *brand = lv_label_create(header);
    lv_obj_set_style_text_font(brand, &lv_font_montserrat_20, 0);
    lv_obj_set_style_text_color(brand, lv_color_hex(0xFFFFFF), 0);
    lv_label_set_text(brand, "FOLO LAB");
    lv_obj_align(brand, LV_ALIGN_CENTER, 0, 4);

    lv_obj_t *name = lv_label_create(s_name_box);
    lv_obj_set_style_text_font(name, &lv_font_montserrat_36, 0);
    lv_obj_set_style_text_color(name, lv_color_hex(0xF8FAFC), 0);
    lv_label_set_long_mode(name, LV_LABEL_LONG_WRAP);
    lv_obj_set_width(name, 216);
    lv_obj_set_style_text_align(name, LV_TEXT_ALIGN_CENTER, 0);
    lv_label_set_text(name, BADGE_NAME);
    lv_obj_align(name, LV_ALIGN_CENTER, 0, 12);

    lv_obj_t *hint = lv_label_create(s_name_box);
    lv_obj_set_style_text_font(hint, &lv_font_montserrat_14, 0);
    lv_obj_set_style_text_color(hint, lv_color_hex(0x94A3B8), 0);
    lv_label_set_text(hint, "OK: Details");
    lv_obj_align(hint, LV_ALIGN_BOTTOM_MID, 0, -18);

    // 3. Details page
    s_details_box = make_fullscreen_container(s_scr, 0x111827);
    lv_obj_t *d_top = lv_label_create(s_details_box);
    lv_obj_set_style_text_font(d_top, &lv_font_montserrat_16, 0);
    lv_obj_set_style_text_color(d_top, lv_color_hex(0x60A5FA), 0);
    lv_label_set_text(d_top, "ROLE");
    lv_obj_align(d_top, LV_ALIGN_CENTER, 0, -42);

    lv_obj_t *d_role = lv_label_create(s_details_box);
    lv_obj_set_style_text_font(d_role, &lv_font_montserrat_36, 0);
    lv_obj_set_style_text_color(d_role, lv_color_hex(0xF8FAFC), 0);
    lv_label_set_text(d_role, "Developer");
    lv_obj_align(d_role, LV_ALIGN_CENTER, 0, 0);

    lv_obj_t *d_hint = lv_label_create(s_details_box);
    lv_obj_set_style_text_font(d_hint, &lv_font_montserrat_14, 0);
    lv_obj_set_style_text_color(d_hint, lv_color_hex(0x94A3B8), 0);
    lv_label_set_text(d_hint, "OK: Back");
    lv_obj_align(d_hint, LV_ALIGN_BOTTOM_MID, 0, -18);

    show_page(PAGE_WELCOME);
    lv_screen_load(s_scr);
    s_welcome_timer = lv_timer_create(on_welcome_done, 900, NULL);
}

void app_case_on_key(bsp_btn_t button, bsp_btn_ev_t event)
{
    if (button != BSP_BTN_OK || event != BSP_BTN_CLICK) return;

    if (s_welcome_timer) {
        lv_timer_delete(s_welcome_timer);
        s_welcome_timer = NULL;
    }

    if (s_page == PAGE_NAME) {
        show_page(PAGE_DETAILS);
    } else {
        show_page(PAGE_NAME);
    }
}
