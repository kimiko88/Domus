#pragma once
#include <Arduino.h>
#include <Preferences.h>

struct PanelEntity {
  String id;
  String name;
  String domain;
  String state;
  bool available = false;
  bool writable = false;
};

class DomusClient {
 public:
  void begin();
  void tick(uint32_t now);
  void handleSerial();
  const char* status() const { return statusText_.c_str(); }
  bool online() const { return online_; }
  uint16_t entityCount() const { return entityCount_; }
  uint16_t availableCount() const { return availableCount_; }
  uint16_t writableCount() const { return writableCount_; }
  uint8_t panelEntityCount() const { return panelEntityCount_; }
  uint32_t entityRevision() const { return entityRevision_; }
  const PanelEntity* panelEntity(uint8_t index) const;
  bool commandEntity(uint8_t index);

 private:
  static constexpr uint8_t kMaxPanelEntities = 12;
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

  void loadConfig();
  void saveConfig();
  void printHelp();
  void processSerialLine(const String& line);
  bool configured() const;
  void connectWiFi(uint32_t now);
  bool login(uint32_t now);
  bool refreshEntities(uint32_t now);
  void setStatus(const String& value);
};
