#include <Arduino.h>
#include <SPI.h>
#include <TFT_eSPI.h>
#include <XPT2046_Touchscreen.h>
#include <lvgl.h>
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
lv_obj_t* entityGrid = nullptr;
uint32_t lastLvTick = 0, lastTouchLogMs = 0, lastUiUpdateMs = 0, lastSnapshotMs = 0, lastEntityRevision = UINT32_MAX;
DomusSnapshot uiSnapshot;

struct EntityActionContext {
  uint8_t index;
  uint32_t entityRevision;
};
EntityActionContext entityActionContexts[12];

int mapClamped(int value, int inMin, int inMax, int outMax) {
  if (inMin == inMax) return 0;
  return constrain(static_cast<int>(map(value, inMin, inMax, 0, outMax)), 0, outMax);
}

void flushDisplay(lv_disp_drv_t* driver, const lv_area_t* area, lv_color_t* colors) {
  const uint32_t width = static_cast<uint32_t>(area->x2 - area->x1 + 1);
  const uint32_t height = static_cast<uint32_t>(area->y2 - area->y1 + 1);
  tft.startWrite(); tft.setAddrWindow(area->x1, area->y1, width, height);
  tft.pushColors(reinterpret_cast<uint16_t*>(&colors->full), width * height, true);
  tft.endWrite(); lv_disp_flush_ready(driver);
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
  x = constrain(x, 0, board::kScreenWidth - 1); y = constrain(y, 0, board::kScreenHeight - 1);
#if DOMUS_PANEL_TOUCH_DIAGNOSTICS
  const uint32_t now = millis();
  if (now - lastTouchLogMs >= 250) {
    lastTouchLogMs = now;
    Serial.printf("touch raw=(%d,%d,%d) screen=(%d,%d)\n", point.x, point.y, point.z, x, y);
  }
#endif
  data->point.x = x; data->point.y = y; data->state = LV_INDEV_STATE_PR;
}

void onEntityClicked(lv_event_t* event) {
  const auto* context = static_cast<const EntityActionContext*>(lv_event_get_user_data(event));
  if (!context) return;
  if (!domus.commandEntity(context->index, context->entityRevision)) {
    Serial.printf("[%10lu][WARN][UI] coda comandi piena o richiesta non valida\\n",
                  static_cast<unsigned long>(millis()));
  }
}

void rebuildEntityGrid(const DomusSnapshot& snapshot) {
  if (!entityGrid || lastEntityRevision == snapshot.entityRevision) return;
  lastEntityRevision = snapshot.entityRevision;
  lv_obj_clean(entityGrid);
  if (snapshot.panelEntityCount == 0) {
    lv_obj_t* empty = lv_label_create(entityGrid);
    lv_label_set_text(empty, "Nessuna luce o presa trovata");
    lv_obj_set_style_text_color(empty, lv_color_white(), 0);
    return;
  }

  for (uint8_t i = 0; i < snapshot.panelEntityCount; ++i) {
    const PanelEntity* entity = &snapshot.panelEntities[i];
    lv_obj_t* card = lv_btn_create(entityGrid);
    lv_obj_set_size(card, 102, 94);
    const bool canControl = entity->available && entity->writable;
    const bool isOn = entity->state.equalsIgnoreCase("ON") || entity->state.equalsIgnoreCase("on") ||
                      entity->state.equalsIgnoreCase("true");
    const lv_color_t color = isOn ? lv_palette_main(LV_PALETTE_GREEN) : lv_palette_main(LV_PALETTE_BLUE);
    lv_obj_set_style_bg_color(card, color, LV_PART_MAIN);
    lv_obj_set_style_bg_opa(card, canControl ? LV_OPA_30 : LV_OPA_10, LV_PART_MAIN);
    lv_obj_set_style_border_width(card, 1, LV_PART_MAIN);
    lv_obj_set_style_border_color(card, color, LV_PART_MAIN);
    lv_obj_set_style_radius(card, 12, LV_PART_MAIN);
    lv_obj_set_style_pad_all(card, 7, LV_PART_MAIN);
    lv_obj_set_flex_flow(card, LV_FLEX_FLOW_COLUMN);
    lv_obj_set_flex_align(card, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER);

    lv_obj_t* name = lv_label_create(card);
    lv_label_set_text(name, entity->name.c_str());
    lv_label_set_long_mode(name, LV_LABEL_LONG_DOT);
    lv_obj_set_width(name, 88);
    lv_obj_set_style_text_align(name, LV_TEXT_ALIGN_CENTER, 0);
    lv_obj_set_style_text_color(name, lv_color_white(), 0);
    lv_obj_t* state = lv_label_create(card);
    String detail = entity->state;
    if (detail.length() > 12) detail = detail.substring(0, 12);
    lv_label_set_text(state, detail.c_str());
    lv_obj_set_style_text_color(state, lv_color_white(), 0);
    if (canControl) {
      entityActionContexts[i].index = i;
      entityActionContexts[i].entityRevision = snapshot.entityRevision;
      lv_obj_add_event_cb(card, onEntityClicked, LV_EVENT_CLICKED, &entityActionContexts[i]);
    }
    else lv_obj_add_state(card, LV_STATE_DISABLED);
  }
}

void makeActionCard(lv_obj_t* parent, const char* title, const char* subtitle,
                    const char* symbol, lv_color_t color) {
  lv_obj_t* card = lv_obj_create(parent);
  lv_obj_set_size(card, 102, 94);
  lv_obj_set_style_bg_color(card, color, 0);
  lv_obj_set_style_bg_opa(card, LV_OPA_20, 0);
  lv_obj_set_style_border_width(card, 1, 0);
  lv_obj_set_style_border_color(card, color, 0);
  lv_obj_set_style_radius(card, 12, 0);
  lv_obj_set_flex_flow(card, LV_FLEX_FLOW_COLUMN);
  lv_obj_set_flex_align(card, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER, LV_FLEX_ALIGN_CENTER);
  lv_obj_t* icon = lv_label_create(card);
  lv_label_set_text(icon, symbol);
  lv_obj_set_style_text_color(icon, color, 0);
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
  lv_obj_set_style_pad_row(screen, 8, 0);
  lv_obj_set_flex_flow(screen, LV_FLEX_FLOW_COLUMN);

  lv_obj_t* header = lv_obj_create(screen);
  lv_obj_set_width(header, LV_PCT(100)); lv_obj_set_height(header, 42);
  lv_obj_set_style_bg_opa(header, LV_OPA_TRANSP, 0);
  lv_obj_set_style_border_width(header, 0, 0); lv_obj_set_style_pad_all(header, 0, 0);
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
  lv_label_set_text(welcome, "Luci e prese");
  lv_obj_set_style_text_color(welcome, lv_color_white(), 0);
  lv_obj_set_style_text_font(welcome, &lv_font_montserrat_16, 0);

  entityGrid = lv_obj_create(screen);
  lv_obj_set_width(entityGrid, LV_PCT(100)); lv_obj_set_flex_grow(entityGrid, 1);
  lv_obj_set_style_bg_opa(entityGrid, LV_OPA_TRANSP, 0);
  lv_obj_set_style_border_width(entityGrid, 0, 0);
  lv_obj_set_style_pad_all(entityGrid, 0, 0);
  lv_obj_set_style_pad_row(entityGrid, 8, 0); lv_obj_set_style_pad_column(entityGrid, 8, 0);
  lv_obj_set_flex_flow(entityGrid, LV_FLEX_FLOW_ROW_WRAP);
  lv_obj_set_scroll_dir(entityGrid, LV_DIR_VER);
  lv_obj_set_scrollbar_mode(entityGrid, LV_SCROLLBAR_MODE_AUTO);
  lv_obj_set_flex_align(entityGrid, LV_FLEX_ALIGN_SPACE_EVENLY, LV_FLEX_ALIGN_START, LV_FLEX_ALIGN_START);
  makeActionCard(entityGrid, "Clima", "In sviluppo", LV_SYMBOL_HOME, lv_palette_main(LV_PALETTE_CYAN));
  makeActionCard(entityGrid, "Scene", "In sviluppo", LV_SYMBOL_SETTINGS, lv_palette_main(LV_PALETTE_DEEP_PURPLE));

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

void updateHomeStatus(uint32_t now, const DomusSnapshot& snapshot) {
  if (now - lastUiUpdateMs < 1000) return;
  lastUiUpdateMs = now;
  if (statusLabel) {
    const char* state = snapshot.online ? LV_SYMBOL_WIFI " ONLINE" :
                        (snapshot.wifiConnected ? LV_SYMBOL_WIFI " SYNC" : LV_SYMBOL_WIFI " OFFLINE");
    lv_label_set_text(statusLabel, state);
    lv_obj_set_style_text_color(statusLabel,
        snapshot.online ? lv_palette_main(LV_PALETTE_GREEN) : lv_palette_main(LV_PALETTE_ORANGE), 0);
  }
  if (footerLabel) {
    char text[128];
    snprintf(text, sizeof(text), "%s | %u entita', %u disponibili",
             snapshot.status.c_str(), snapshot.entityCount, snapshot.availableCount);
    lv_label_set_text(footerLabel, text);
  }
  rebuildEntityGrid(snapshot);
}
}  // namespace

void setup() {
  Serial.begin(115200);
  delay(100);
  Serial.printf("\n[%10lu][INFO][BOOT] Domus Panel booting\n", static_cast<unsigned long>(millis()));
  Serial.println("[INFO][BOOT] Board profile: ESP32-2432S028 / ILI9341 candidate");
  Serial.println("[INFO][BOOT] Serial diagnostics enabled; secrets are never intentionally logged.");
  initDisplay();
  createHomeScreen();
  domus.begin();
}

void loop() {
  const uint32_t now = millis();
  if (now - lastSnapshotMs >= 250) {
    uiSnapshot = domus.snapshot();
    lastSnapshotMs = now;
  }
  updateHomeStatus(now, uiSnapshot);
  lv_tick_inc(now - lastLvTick);
  lastLvTick = now;
  lv_timer_handler();
  delay(5);
}
