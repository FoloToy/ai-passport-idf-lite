// main/app_case.h
// Single-entry application slot for AI Passport CodeLabs fast iteration.
// Both functions are invoked while the caller holds bsp_lvgl_lock().
#pragma once

#include "bsp_button.h"

void app_case_start(void);
void app_case_on_key(bsp_btn_t button, bsp_btn_ev_t event);
