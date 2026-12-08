// main/main.c
// Thin board bootstrap for AI Passport CodeLabs fast builds.
// Keeps BSP init, LVGL locking, and screenshot service stable while
// application logic lives cleanly inside main/app_case.c.
#include "app_case.h"
#include "bsp_i2c.h"
#include "bsp_display.h"
#include "bsp_button.h"
#include "bsp_battery.h"
#include "bsp_pins.h"
#include "fap_screenshot.h"
#include "esp_log.h"
#include "esp_sleep.h"

#include <stdbool.h>

static const char *TAG = "main";

static void on_key(bsp_btn_t button, bsp_btn_ev_t event, void *user)
{
    (void)user;
    if (!bsp_lvgl_lock(500)) return;
    app_case_on_key(button, event);
    bsp_lvgl_unlock();
}

void app_main(void)
{
    ESP_LOGI(TAG, "AI Passport CodeLabs firmware starting");
    esp_sleep_wakeup_cause_t wakeup = esp_sleep_get_wakeup_cause();
    if (wakeup != ESP_SLEEP_WAKEUP_UNDEFINED) {
        ESP_LOGI(TAG, "wake-up cause: %d", wakeup);
    }

    bsp_i2c_init();

    struct _lv_display_t *display = NULL;
    if (bsp_display_init() != ESP_OK || !(display = bsp_lvgl_init())) {
        ESP_LOGE(TAG, "display/LVGL init failed (MOSI=%d SCLK=%d CS=%d DC=%d BL=%d)",
                 BSP_LCD_MOSI, BSP_LCD_SCLK, BSP_LCD_CS, BSP_LCD_DC, BSP_LCD_BL);
        return;
    }
    bsp_display_backlight(100);

    bool button_ok = (bsp_button_init(on_key, NULL) == ESP_OK);
    bool battery_ok = (bsp_battery_init() == ESP_OK);

    if (bsp_lvgl_lock(1000)) {
        app_case_start();
        bsp_lvgl_unlock();
    }

    esp_err_t screenshot_ok = fap_screenshot_start(display);
    if (screenshot_ok != ESP_OK) {
        ESP_LOGW(TAG, "screenshot service unavailable: %s", esp_err_to_name(screenshot_ok));
    }

    ESP_LOGI(TAG, "ready: Display=1 Button=%d Battery=%d", button_ok, battery_ok);
}
