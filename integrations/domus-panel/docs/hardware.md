# CYD hardware validation

The name CYD covers several ESP32 touchscreen board revisions. Do not assume every 2.8-inch ESP32-WROOM board uses the same wiring.

Before flashing:
1. Read the PCB model/revision printed on the board.
2. Confirm the TFT controller (expected ILI9341 for the common target).
3. Confirm the touch controller (expected XPT2046).
4. Confirm display and touch SPI pin assignments.
5. Confirm backlight pin and active polarity.
6. Confirm USB-UART chip and serial port.
7. Confirm whether the module has PSRAM; the common ESP32-2432S028R generally does not.

Initial common-board pin assumptions:
- TFT: SCLK 14, MISO 12, MOSI 13, CS 15, DC 2, backlight 21.
- Touch: SCLK 25, MISO 39, MOSI 32, CS 33, IRQ 36.

These are configuration starting points only. Verify against the exact board revision. Touch raw-coordinate min/max, axis swap, inversion and display rotation require calibration on the physical panel.

The initial firmware allocates a partial LVGL draw buffer (240 x 20 pixels) to limit RAM use. Do not add a full-screen framebuffer without checking free heap and fragmentation.
