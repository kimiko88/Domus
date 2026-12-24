#pragma once
#include <Arduino.h>
#include <Preferences.h>
#include <freertos/FreeRTOS.h>
#include <freertos/queue.h>
#include <freertos/semphr.h>
#include <freertos/task.h>

struct PanelEntity {
  String id;
  String name;
  String domain;
  String state;
  bool available = false;
  bool writable = false;
};

struct DomusSnapshot {
  String status = "Avvio pannello...";
  bool online = false;
  bool wifiConnected = false;
  uint16_t entityCount = 0;
  uint16_t availableCount = 0;
  uint16_t writableCount = 0;
  uint8_t panelEntityCount = 0;
  uint32_t entityRevision = 0;
  PanelEntity panelEntities[12];
};

class DomusClient {
 public:
  void begin();
  // Thread-safe, immutable-by-convention copy for the LVGL task.
  DomusSnapshot snapshot() const;
  // Enqueues a request; all Wi-Fi/TLS/HTTP work stays in the network task.
  bool commandEntity(uint8_t index, uint32_t entityRevision);

 private:
  static constexpr uint8_t kMaxPanelEntities = 12;
  static constexpr uint8_t kCommandQueueLength = 4;
  struct CommandRequest {
    uint8_t index;
    uint32_t entityRevision;
  };
  struct Config {
    String wifiSsid, wifiPassword, serverUrl, username, password, caPem, twoFactorCode;
  } config_;

  Preferences preferences_;
  String statusText_ = "Configurazione richiesta";
  String serialLine_;
  String caInput_;
  bool collectingCA_ = false;
  bool online_ = false;
  bool loginRequired_ = true;
  bool wasWifiConnected_ = false;
  uint16_t entityCount_ = 0, availableCount_ = 0, writableCount_ = 0;
  PanelEntity panelEntities_[kMaxPanelEntities];
  uint8_t panelEntityCount_ = 0;
  uint32_t entityRevision_ = 0;
  uint32_t nextWifiAttemptMs_ = 0, nextPollMs_ = 0, nextLoginMs_ = 0;
  String token_;
  String pendingEntityId_;
  String pendingExpectedState_;
  uint32_t pendingDeadlineMs_ = 0;
  bool timeSynced_ = false;
  bool timeSyncRequested_ = false;
  bool timeSyncWarned_ = false;
  uint32_t timeSyncStartMs_ = 0;
  uint32_t nextTimeSyncMs_ = 0;

  // snapshot_ is written only by the network task and copied under this mutex.
  DomusSnapshot snapshot_;
  mutable SemaphoreHandle_t snapshotMutex_ = nullptr;
  QueueHandle_t commandQueue_ = nullptr;
  TaskHandle_t networkTask_ = nullptr;
  uint32_t lastSnapshotPublishMs_ = 0;
  uint32_t lastDiagnosticsMs_ = 0;

  static void networkTaskEntry(void* context);
  void networkTaskLoop();
  void publishSnapshot();
  void handleSerial();
  void loadConfig();
  bool saveConfig();
  void printHelp();
  void processSerialLine(const String& line);
  bool configured() const;
  void connectWiFi(uint32_t now);
  bool login(uint32_t now);
  bool refreshEntities(uint32_t now);
  bool executeCommand(uint8_t index);
  void processQueuedCommands();
  void tick(uint32_t now);
  void setStatus(const String& value);
};
