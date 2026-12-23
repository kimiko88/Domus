# ESP32-2432S028 hardware validation

The user's PCB is marked **ESP32-2432S028**. This identifies the board family, but not necessarily the PCB revision or display controller. Published revision notes report ILI9341 on earlier revisions and ST7789 on some later revisions. Do not flash a firmware image with a guessed TFT driver.

Before flashing:
1. Inspect the front and back of the PCB and record any revision marking.
2. Identify the TFT controller from the PCB revision/schematic or controller marking (ILI9341 vs ST7789).
3. Confirm the touch controller (the common design uses XPT2046).
4. Confirm display and touch SPI pin assignments.
5. Confirm backlight pin and active polarity.
6. Confirm USB connector(s) and serial port.
7. Confirm whether the module has PSRAM; do not assume it is present.

Common ESP32-2432S028 schematic pin assumptions:
- TFT: SCLK 14, MISO 12, MOSI 13, CS 15, DC 2, backlight 21.
- Touch: SCLK 25, MISO 39, MOSI 32, CS 33, IRQ 36.

These are configuration starting points only. Touch raw-coordinate min/max, axis swap, inversion and display rotation require calibration on the physical panel.

The initial firmware allocates a partial LVGL draw buffer (240 x 20 pixels) to limit RAM use. Do not add a full-screen framebuffer without checking free heap and fragmentation.
