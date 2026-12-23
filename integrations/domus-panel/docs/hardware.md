# ESP32-2432S028 hardware validation

The user's PCB is marked **ESP32-2432S028**. It belongs to the 2.8-inch CYD family, but the firmware must not infer every electrical detail from the family name alone. Some listings and revisions append an R suffix or use different component/pin variants.

Before flashing:
1. Read the full PCB model and revision printed on the board.
2. Confirm the TFT controller (the common target uses ILI9341).
3. Confirm the touch controller (the common target uses XPT2046).
4. Confirm display and touch SPI pin assignments.
5. Confirm backlight pin and active polarity.
6. Confirm USB-UART chip and serial port.
7. Confirm whether the module has PSRAM; do not assume it is present.

Initial common CYD pin assumptions (must be checked against this exact PCB):
- TFT: SCLK 14, MISO 12, MOSI 13, CS 15, DC 2, backlight 21.
- Touch: SCLK 25, MISO 39, MOSI 32, CS 33, IRQ 36.

These are configuration starting points only. Touch raw-coordinate min/max, axis swap, inversion and display rotation require calibration on the physical panel.

The initial firmware allocates a partial LVGL draw buffer (240 x 20 pixels) to limit RAM use. Do not add a full-screen framebuffer without checking free heap and fragmentation.
