idf_component_register(
    SRCS "main.c"
         "app_case.c"
         "ui_pixel.c"
         "ui_pixel_math.c"
         "fap_screenshot_logic.c"
         "fap_screenshot.c"
    INCLUDE_DIRS "."
    REQUIRES bsp esp_hw_support esp_driver_usb_serial_jtag vfs esp_timer
)
