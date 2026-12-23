# ESP32-2432S028 hardware validation

The board is marked **ESP32-2432S028** and has a **single micro-USB connector**. This matches the original CYD configuration, normally fitted with an ILI9341 TFT and XPT2046 resistive touch. The later ST7789 variant is commonly associated with an additional USB-C connector and/or a "7789" marking. Treat ILI9341 as the selected initial driver, but verify the first boot visually before relying on it.

Before flashing:
1. Inspect the front and back of the PCB and record any revision marking.
2. Check for a display-controller marking or packaging label (ILI9341 vs 7789/ST7789).
3. Confirm the touch controller (the common design uses XPT2046).
4. Confirm display and touch SPI pin assignments.
5. Confirm backlight pin and active polarity.
6. Confirm USB-UART chip and serial port.
7. Do not assume PSRAM is present; the common ESP32-WROOM-32 CYD has no PSRAM.

Selected initial common CYD pin assumptions:
- TFT: SCLK 14, MISO 12, MOSI 13, CS 15, DC 2, backlight 21.
- Touch: SCLK 25, MISO 39, MOSI 32, CS 33, IRQ 36.

These are configuration starting points. Touch raw-coordinate min/max, axis swap, inversion and display rotation require calibration on the physical panel.

The initial firmware allocates a partial LVGL draw buffer (240 x 20 pixels) to limit RAM use. Do not add a full-screen framebuffer without checking free heap and fragmentation.
