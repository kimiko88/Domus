#include <Arduino.h>
#include <SPI.h>
#include <TFT_eSPI.h>
#include <XPT2046_Touchscreen.h>
#include <lvgl.h>
#include <WiFi.h>
#include "board_config.h"
#include "domus_client.h"

namespace {
TFT_eSPI tft;
SPIClass touchSpi(VSPI);
XPT2046_Touchscreen touch(board::kTouchCs, board::kTouchIrq);
DomusClient domus;
lv_disp_draw_buf_t drawBuffer;
lv_color_t drawPixels[board::kScreenWidth * 20];
lv_disp_drv_t displayDriver;
lv_indev_drv_t inputDriver;
lv_obj_t* statusLabel = nullptr;
lv_obj_t* footerLabel = nullptr;
uint32_t lastLvTick = 0, lastTouchLogMs = 0, lastUiUpdateMs = 0;

int mapClamped(int value, int inMin, int inMax, int outMax) {
  if (inMin == inMax) return 0;
  return constrain(static_cast<int>(map(value, inMin, inMax, 0, outMax)), 0, outMax);
}

void flushDisplay(lv_disp_drv_t* driver, const lv_area_t* area, lv_color_t* colors) {
  const uint32_t width = static_cast<uint32_t>(area->x2 - area->x1 + 1);
  const uint32_t height = static_cast<uint32_t>(area->y2 - area->y1 + 1);
  tft.startWrite();
  tft.setAddrWindow(area->x1, area->y1, width, height);
  tft.pushColors(reinterpret_cast<uint16_t*>(&colors->full), width * height, true);
  tft.endWrite();
  lv_disp_flush_ready(driver);
}

void readTouch(lv_indev_drv_t*, lv_indev_data_t* data) {
  if (!touch.touched()) { data->state = LV_INDEV_STATE_REL; return; }
  const TS_Point point = touch.getPoint();
  int x, y;
  if (board::kTouchSwapXY) {
    x = mapClamped(point.x, board::kTouchRawXMin, board::kTouchRawXMax, board::kScreenHeight - 1);
    y = mapClamped(point.y, board::kTouchRawYMin, board::kTouchRawYMax, board::kScreenWidth - 1);
    const int tmp = x; x = y; y = tmp;
  } else {
    x = mapClamped(point.x, board::kTouchRawXMin, board::kTouchRawXMax, board::kScreenWidth - 1);
    y = mapClamped(point.y, board::kTouchRawYMin, board::kTouchRawYMax, board::kScreenHeight - 1);
  }
  if (board::kTouchInvertX) x = board::kScreenWidth - 1 - x;
  if (board::kTouchInvertY) y = board::kScreenHeight - 1 - y;
  x = constrain(x, 0, board::kScreenWidth - 1);
  y = constrain(y, 0, board::kScreenHeight - 1);
#if DOMUS_PANEL_TOUCH_DIAGNOSTICS
  const uint32_t now = millis();
  if (now - lastTouchLogMs >= 250) {
    lastTouchLogMs = now;
    Serial.printf("touch raw=(%d,%d,%d) screen=(%d,%d)\n", point.x, point.y, point.z, x, y);
  }
#endif
  data->point.x = x; data->point.y = y; data->state = LV_INDEV_STATE_PR;
}

void makeActionCard(lv_obj_t* parent, const char* title, const char* subtitle,
                    const char* symbol, lv_color_t color) {
  lv_obj_t* card = lv_btn_create(parent);
  lv_obj_set_size(card, 104, 104);
  lv_obj_set_style_bg_color(card, color, LV_PART_MAIN);
  lv_obj_set_style_bg_opa(card, LV_OPA_20, LV_PART_MAIN);
  lv_obj_set_style_border_width(card, 1, LV_PART_MAIN);
  lv_obj_set_style_border_color(card, color, LV_PART_MAIN);
  lv_obj_set_style_radius(card, 14, LV_PART_MAIN);
  lv_obj_set_style_pad_all(card, 9, LV_PART_MAIN);
  lv_obj_set_flex_flow(card, LV_FLEX_FLOW_COLUMN);
  lv_obj_set_flex_align(card, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER);
  lv_obj_t* icon = lv_label_create(card);
  lv_label_set_text(icon, symbol);
  lv_obj_set_style_text_color(icon, color, 0);
  lv_obj_set_style_text_font(icon, &lv_font_montserrat_16, 0);
  lv_obj_t* heading = lv_label_create(card);
  lv_label_set_text(heading, title);
  lv_obj_set_style_text_color(heading, lv_color_white(), 0);
  lv_obj_t* detail = lv_label_create(card);
  lv_label_set_text(detail, subtitle);
  lv_obj_set_style_text_color(detail, lv_palette_lighten(LV_PALETTE_GREY, 2), 0);
  lv_obj_set_style_text_font(detail, &lv_font_montserrat_12, 0);
}

void createHomeScreen() {
  lv_obj_t* screen = lv_scr_act();
  lv_obj_set_style_bg_color(screen, lv_color_hex(0x101827), 0);
  lv_obj_set_style_bg_opa(screen, LV_OPA_COVER, 0);
  lv_obj_set_style_pad_all(screen, 12, 0);
  lv_obj_set_style_pad_row(screen, 10, 0);
  lv_obj_set_flex_flow(screen, LV_FLEX_FLOW_COLUMN);

  lv_obj_t* header = lv_obj_create(screen);
  lv_obj_set_width(header, LV_PCT(100)); lv_obj_set_height(header, 42);
  lv_obj_set_style_bg_opa(header, LV_OPA_TRANSP, 0);
  lv_obj_set_style_border_width(header, 0, 0);
  lv_obj_set_style_pad_all(header, 0, 0);
  lv_obj_set_flex_flow(header, LV_FLEX_FLOW_ROW);
  lv_obj_set_flex_align(header, LV_FLEX_ALIGN_SPACE_BETWEEN, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER);
  lv_obj_t* brand = lv_label_create(header);
  lv_label_set_text(brand, "DOMUS");
  lv_obj_set_style_text_color(brand, lv_color_white(), 0);
  lv_obj_set_style_text_font(brand, &lv_font_montserrat_16, 0);
  statusLabel = lv_label_create(header);
  lv_label_set_text(statusLabel, LV_SYMBOL_WIFI " SETUP");
  lv_obj_set_style_text_color(statusLabel, lv_palette_main(LV_PALETTE_ORANGE), 0);

  lv_obj_t* welcome = lv_label_create(screen);
  lv_label_set_text(welcome, "Controllo rapido");
  lv_obj_set_style_text_color(welcome, lv_color_white(), 0);
  lv_obj_set_style_text_font(welcome, &lv_font_montserrat_16, 0);

  lv_obj_t* grid = lv_obj_create(screen);
  lv_obj_set_width(grid, LV_PCT(100)); lv_obj_set_flex_grow(grid, 1);
  lv_obj_set_style_bg_opa(grid, LV_OPA_TRANSP, 0);
  lv_obj_set_style_border_width(grid, 0, 0);
  lv_obj_set_style_pad_all(grid, 0, 0);
  lv_obj_set_style_pad_row(grid, 10, 0); lv_obj_set_style_pad_column(grid, 8, 0);
  lv_obj_set_flex_flow(grid, LV_FLEX_FLOW_ROW_WRAP);
  lv_obj_set_flex_align(grid, LV_FLEX_ALIGN_SPACE_EVENLY, LV_FLEX_ALIGN_START, LV_FLEX_ALIGN_START);
  makeActionCard(grid, "Luci", "Stanze e gruppi", "L", lv_palette_main(LV_PALETTE_AMBER));
  makeActionCard(grid, "Clima", "Temperatura", LV_SYMBOL_HOME, lv_palette_main(LV_PALETTE_CYAN));
  makeActionCard(grid, "Prese", "Accensione", LV_SYMBOL_POWER, lv_palette_main(LV_PALETTE_GREEN));
  makeActionCard(grid, "Scene", "Casa e notte", LV_SYMBOL_SETTINGS, lv_palette_main(LV_PALETTE_DEEP_PURPLE));

  footerLabel = lv_label_create(screen);
  lv_label_set_text(footerLabel, "Configura il pannello via USB seriale");
  lv_obj_set_style_text_color(footerLabel, lv_palette_lighten(LV_PALETTE_GREY, 1), 0);
  lv_obj_set_style_text_font(footerLabel, &lv_font_montserrat_12, 0);
}

void initDisplay() {
  tft.begin(); tft.setRotation(0); tft.setSwapBytes(true);
  pinMode(board::kTftBacklight, OUTPUT); digitalWrite(board::kTftBacklight, HIGH);
  lv_init();
  lv_disp_draw_buf_init(&drawBuffer, drawPixels, nullptr, board::kScreenWidth * 20);
  lv_disp_drv_init(&displayDriver);
  displayDriver.hor_res = board::kScreenWidth; displayDriver.ver_res = board::kScreenHeight;
  displayDriver.flush_cb = flushDisplay; displayDriver.draw_buf = &drawBuffer;
  lv_disp_drv_register(&displayDriver);
  touchSpi.begin(board::kTouchSck, board::kTouchMiso, board::kTouchMosi, board::kTouchCs);
  touch.begin(touchSpi); touch.setRotation(0);
  lv_indev_drv_init(&inputDriver);
  inputDriver.type = LV_INDEV_TYPE_POINTER; inputDriver.read_cb = readTouch;
  lv_indev_drv_register(&inputDriver);
}

void updateHomeStatus(uint32_t now) {
  if (now - lastUiUpdateMs < 1000) return;
  lastUiUpdateMs = now;
  if (statusLabel) {
    const char* state = domus.online() ? LV_SYMBOL_WIFI " ONLINE" :
                        (WiFi.isConnected() ? LV_SYMBOL_WIFI " SYNC" : LV_SYMBOL_WIFI " OFFLINE");
    lv_label_set_text(statusLabel, state);
    lv_obj_set_style_text_color(statusLabel,
        domus.online() ? lv_palette_main(LV_PALETTE_GREEN) : lv_palette_main(LV_PALETTE_ORANGE), 0);
  }
  if (footerLabel) {
    char text[128];
    snprintf(text, sizeof(text), "%s | %u entita', %u disponibili",
             domus.status(), domus.entityCount(), domus.availableCount());
    lv_label_set_text(footerLabel, text);
  }
}
}  // namespace

void setup() {
  Serial.begin(115200);
  delay(100);
  Serial.println("\nDomus Panel booting");
  Serial.println("Board profile: ESP32-2432S028 / ILI9341 candidate");
  initDisplay();
  createHomeScreen();
  domus.begin();
}

void loop() {
  const uint32_t now = millis();
  domus.handleSerial();
  domus.tick(now);
  updateHomeStatus(now);
  lv_tick_inc(now - lastLvTick);
  lastLvTick = now;
  lv_timer_handler();
  delay(5);
}
