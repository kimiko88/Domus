#include "domus_client.h"
#include "network_policy.h"

#include <ArduinoJson.h>
#include <HTTPClient.h>
#include <WiFi.h>
#include <WiFiClientSecure.h>
#include <time.h>
#include <esp_heap_caps.h>
#include <freertos/FreeRTOS.h>
#include <freertos/queue.h>
#include <freertos/semphr.h>
#include <freertos/task.h>

namespace {
constexpr uint32_t kWifiRetryMs = 15000;
constexpr uint32_t kPollIntervalMs = 30000;
constexpr uint32_t kLoginRetryMs = 10000;
constexpr uint16_t kHttpTimeoutMs = 7000;
constexpr size_t kMaxSerialLine = 4096;

String trimTrailingSlash(String value) {
  while (value.endsWith("/")) value.remove(value.length() - 1);
  return value;
}

void logLine(const char* level, const char* component, const char* message) {
  Serial.printf("[%10lu][%s][%s] %s\n", static_cast<unsigned long>(millis()), level, component, message ? message : "");
}
void logHttpResult(const char* operation, int code, uint32_t elapsedMs) {
  if (code >= 200 && code < 400) {
    Serial.printf("[%10lu][INFO][HTTP] %s http=%d elapsed_ms=%lu\n", static_cast<unsigned long>(millis()), operation, code, static_cast<unsigned long>(elapsedMs));
  } else if (code >= 400) {
    const char* level = code >= 500 ? "ERROR" : "WARN";
    Serial.printf("[%10lu][%s][HTTP] %s http=%d elapsed_ms=%lu\n", static_cast<unsigned long>(millis()), level, operation, code, static_cast<unsigned long>(elapsedMs));
  } else {
    const String error = HTTPClient::errorToString(code);
    Serial.printf("[%10lu][ERROR][HTTP] %s transport_error=%d detail=%s elapsed_ms=%lu\n", static_cast<unsigned long>(millis()), operation, code, error.c_str(), static_cast<unsigned long>(elapsedMs));
  }
}
void logRuntimeDiagnostics() {
  const UBaseType_t stackHighWater = uxTaskGetStackHighWaterMark(nullptr);
  const int wifiStatus = static_cast<int>(WiFi.status());
  const int rssi = WiFi.isConnected() ? WiFi.RSSI() : 0;
  Serial.printf("[%10lu][INFO][MEM] free_heap=%lu min_free_heap=%lu largest_8bit_block=%lu stack_hwm_raw=%u wifi_status=%d rssi_dbm=%d\n",
                static_cast<unsigned long>(millis()),
                static_cast<unsigned long>(ESP.getFreeHeap()),
                static_cast<unsigned long>(ESP.getMinFreeHeap()),
                static_cast<unsigned long>(heap_caps_get_largest_free_block(MALLOC_CAP_8BIT)),
                static_cast<unsigned int>(stackHighWater), wifiStatus, rssi);
}
String normalizedState(const String& stateJson) {
  JsonDocument state;
  if (deserializeJson(state, stateJson) == DeserializationError::Ok) {
    if (state["state"].is<const char*>()) return state["state"].as<String>();
    if (state["state"].is<bool>()) return state["state"].as<bool>() ? "ON" : "OFF";
  }
  return stateJson;
}
}  // namespace

void DomusClient::begin() {
  snapshotMutex_ = xSemaphoreCreateMutex();
  commandQueue_ = xQueueCreate(kCommandQueueLength, sizeof(CommandRequest));
  if (!snapshotMutex_ || !commandQueue_) {
    if (commandQueue_) {
      vQueueDelete(commandQueue_);
      commandQueue_ = nullptr;
    }
    logLine("ERROR", "BOOT", "impossibile creare mutex/coda FreeRTOS");
    setStatus("Errore: risorse FreeRTOS non disponibili");
    if (snapshotMutex_) publishSnapshot();
    return;
  }
  if (!preferences_.begin("domus-panel", false)) {
    logLine("ERROR", "NVS", "Preferences.begin non riuscito; task rete non avviato");
    setStatus("Errore: impossibile aprire configurazione NVS");
    publishSnapshot();
    return;
  }
  loadConfig();
  printHelp();
  setStatus(configured() ? "Configurato: avvio task rete..." : "Configura da seriale");
  publishSnapshot();
  // TLS/HTTP needs a generous stack. Pin network I/O to core 0; LVGL stays on loopTask.
  const BaseType_t created = xTaskCreatePinnedToCore(
      networkTaskEntry, "domus-net", 16384, this, 1, &networkTask_, 0);
  if (created != pdPASS) {
    logLine("ERROR", "TASK", "xTaskCreatePinnedToCore non riuscito");
    setStatus("Errore: impossibile avviare il task di rete");
    publishSnapshot();
  }
}

void DomusClient::loadConfig() {
  config_.wifiSsid = preferences_.getString("ssid", "");
  config_.wifiPassword = preferences_.getString("wifipass", "");
  config_.serverUrl = trimTrailingSlash(preferences_.getString("server", ""));
  config_.username = preferences_.getString("username", "");
  config_.password = preferences_.getString("password", "");
  config_.caPem = preferences_.getString("ca", "");
  config_.twoFactorCode = preferences_.getString("totp", "");
}

bool DomusClient::saveConfig() {
  const auto storeString = [this](const char* key, const String& value) {
    if (value.length() == 0) {
      preferences_.remove(key);
      return !preferences_.isKey(key);
    }
    return preferences_.putString(key, value) > 0;
  };
  bool saved = true;
  saved = storeString("ssid", config_.wifiSsid) && saved;
  saved = storeString("wifipass", config_.wifiPassword) && saved;
  saved = storeString("server", config_.serverUrl) && saved;
  saved = storeString("username", config_.username) && saved;
  saved = storeString("password", config_.password) && saved;
  saved = storeString("ca", config_.caPem) && saved;
  saved = storeString("totp", config_.twoFactorCode) && saved;
  if (!saved) logLine("ERROR", "NVS", "una o piu impostazioni non sono state salvate");
  return saved;
}

bool DomusClient::configured() const {
  return config_.wifiSsid.length() > 0 &&
         config_.serverUrl.startsWith("https://") &&
         config_.username.length() > 0 &&
         config_.password.length() > 0 &&
         config_.caPem.indexOf("-----BEGIN CERTIFICATE-----") >= 0 &&
         config_.caPem.indexOf("-----END CERTIFICATE-----") >= 0;
}

void DomusClient::setStatus(const String& value) {
  statusText_ = value;
  logLine("INFO", "STATE", value.c_str());
}

void DomusClient::printHelp() {
  Serial.println();
  Serial.println("Configurazione iniziale (monitor seriale 115200 baud).");
  Serial.println("Un comando per riga, formato chiave=valore:");
  Serial.println("  ssid=NOME_RETE");
  Serial.println("  wifi_password=PASSWORD_WIFI");
  Serial.println("  server=https://indirizzo-hub:8081");
  Serial.println("  username=UTENTE_DOMUS");
  Serial.println("  password=PASSWORD_DOMUS");
  Serial.println("  two_factor_code=CODICE_TOTP   (solo se richiesto)");
  Serial.println("  ca_pem_begin                  (poi incollare il PEM, terminare con END_CA)");
  Serial.println("  status | help | clear");
  Serial.println("I valori segreti non vengono ristampati. CA PEM: certificato CA attendibile dell'hub.");
  Serial.println();
}

void DomusClient::processSerialLine(const String& rawLine) {
  String line = rawLine;
  line.trim();
  if (line.length() == 0) return;

  if (collectingCA_) {
    if (line == "END_CA") {
      collectingCA_ = false;
      config_.caPem = caInput_;
      caInput_ = "";
      if (saveConfig()) setStatus("Certificato CA salvato");
      else setStatus("Errore: certificato CA non salvato in NVS");
      return;
    }
    if (caInput_.length() + line.length() + 2 > 3500) {
      collectingCA_ = false;
      caInput_ = "";
      setStatus("CA troppo lungo: configurazione annullata");
      return;
    }
    caInput_ += line;
    caInput_ += "\n";
    return;
  }

  if (line == "help") { printHelp(); return; }
  if (line == "status") {
    Serial.printf("Wi-Fi=%s, endpoint=%s, CA=%s, utente=%s\n",
                  WiFi.isConnected() ? "connesso" : "non connesso",
                  config_.serverUrl.length() ? "configurato" : "assente",
                  config_.caPem.length() ? "configurato" : "assente",
                  config_.username.length() ? "configurato" : "assente");
    Serial.println("Password e token non vengono mostrati.");
    logRuntimeDiagnostics();
    return;
  }
  if (line == "clear") {
    if (!preferences_.clear()) logLine("ERROR", "NVS", "cancellazione configurazione non riuscita");
    token_ = "";
    setStatus("Configurazione cancellata; riavvio");
    delay(250);
    ESP.restart();
    return;
  }
  if (line == "ca_pem_begin") {
    collectingCA_ = true;
    caInput_ = "";
    Serial.println("Incolla il certificato PEM. Termina con una riga contenente END_CA.");
    return;
  }

  const int separator = line.indexOf('=');
  if (separator <= 0) {
    Serial.println("Comando non riconosciuto. Digita help.");
    return;
  }
  const String key = line.substring(0, separator);
  const String value = line.substring(separator + 1);
  if (key == "ssid" || key == "wifi_password") {
    if (key == "ssid") config_.wifiSsid = value;
    else config_.wifiPassword = value;
    WiFi.disconnect(false, false);
    nextWifiAttemptMs_ = 0;
  } else if (key == "server") config_.serverUrl = trimTrailingSlash(value);
  else if (key == "username") config_.username = value;
  else if (key == "password") config_.password = value;
  else if (key == "two_factor_code") config_.twoFactorCode = value;
  else {
    Serial.println("Chiave non riconosciuta. Digita help.");
    return;
  }
  const bool configSaved = saveConfig();
  token_ = "";
  loginRequired_ = true;
  online_ = false;
  setStatus(configSaved ? "Impostazione salvata" : "Errore: impostazione non salvata in NVS");
}

void DomusClient::handleSerial() {
  while (Serial.available() > 0) {
    const char ch = static_cast<char>(Serial.read());
    if (ch == '\r') continue;
    if (ch == '\n') {
      processSerialLine(serialLine_);
      serialLine_ = "";
      continue;
    }
    if (serialLine_.length() < kMaxSerialLine) serialLine_ += ch;
    else {
      serialLine_ = "";
      Serial.println("Riga troppo lunga, ignorata.");
    }
  }
}

void DomusClient::connectWiFi(uint32_t now) {
  if (WiFi.isConnected() || !domus_panel::deadlineReached(now, nextWifiAttemptMs_)) return;
  nextWifiAttemptMs_ = now + kWifiRetryMs;
  logLine("INFO", "WIFI", "avvio tentativo di connessione");
  setStatus("Connessione Wi-Fi...");
  WiFi.disconnect(false, false);
  WiFi.begin(config_.wifiSsid.c_str(), config_.wifiPassword.c_str());
}

bool DomusClient::login(uint32_t now) {
  if (!domus_panel::deadlineReached(now, nextLoginMs_)) return false;
  nextLoginMs_ = now + kLoginRetryMs;
  WiFiClientSecure tls;
  tls.setCACert(config_.caPem.c_str());
  HTTPClient http;
  http.setTimeout(kHttpTimeoutMs);
  if (!http.begin(tls, config_.serverUrl + "/api/v1/auth/login")) {
    logLine("ERROR", "TLS", "HTTPClient.begin login non riuscito; verificare URL e CA");
    setStatus("Impossibile iniziare TLS/login");
    return false;
  }
  http.addHeader("Content-Type", "application/json");
  http.addHeader("X-Domus-Auth-Mode", "bearer");
  JsonDocument request;
  request["username"] = config_.username;
  request["password"] = config_.password;
  if (config_.twoFactorCode.length()) request["two_factor_code"] = config_.twoFactorCode;
  String payload;
  serializeJson(request, payload);
  const uint32_t requestStartedMs = millis();
  const int code = http.POST(payload);
  logHttpResult("login", code, millis() - requestStartedMs);
  payload = "";
  if (code != HTTP_CODE_OK) {
    const String response = code > 0 ? http.getString() : "";
    http.end();
    if (code == HTTP_CODE_ACCEPTED && response.indexOf("requires_2fa") >= 0) {
      setStatus("2FA richiesta: imposta two_factor_code da seriale");
    } else if (code == HTTP_CODE_UNAUTHORIZED) {
      setStatus("Credenziali o codice 2FA non validi");
    } else if (code == HTTP_CODE_FORBIDDEN) {
      setStatus("Accesso negato: account disabilitato o IP bloccato");
    } else {
      setStatus("Login fallito (HTTP " + String(code) + ")");
    }
    token_ = "";
    return false;
  }
  JsonDocument response;
  const DeserializationError parseError = deserializeJson(response, http.getStream());
  http.end();
  if (parseError || !response["token"].is<const char*>()) {
    logLine("ERROR", "JSON", "risposta login non valida o token mancante");
    setStatus("Risposta login non valida o token assente");
    return false;
  }
  token_ = response["token"].as<String>();
  if (config_.twoFactorCode.length() > 0) {
    config_.twoFactorCode = "";
    if (!preferences_.remove("totp")) logLine("WARN", "NVS", "codice 2FA temporaneo non rimosso; verificare NVS");
  }
  loginRequired_ = false;
  setStatus("Autenticato; sincronizzazione entità...");
  return token_.length() > 0;
}

bool DomusClient::refreshEntities(uint32_t now) {
  (void)now;
  WiFiClientSecure tls;
  tls.setCACert(config_.caPem.c_str());
  HTTPClient http;
  http.setTimeout(kHttpTimeoutMs);
  if (!http.begin(tls, config_.serverUrl + "/api/v1/entities")) {
    logLine("ERROR", "TLS", "HTTPClient.begin entities non riuscito; verificare URL e CA");
    setStatus("Impossibile iniziare TLS/entità");
    return false;
  }
  http.addHeader("Authorization", "Bearer " + token_);
  const uint32_t requestStartedMs = millis();
  const int code = http.GET();
  logHttpResult("entities", code, millis() - requestStartedMs);
  if (code != HTTP_CODE_OK) {
    http.end();
    if (code == HTTP_CODE_UNAUTHORIZED) {
      token_ = "";
      loginRequired_ = true;
      setStatus("Sessione scaduta: nuovo login");
    } else if (code == HTTP_CODE_FORBIDDEN) {
      setStatus("Account senza permesso di lettura entità");
    } else {
      setStatus("Lettura entità fallita (HTTP " + String(code) + ")");
    }
    return false;
  }

  JsonDocument response;
  const DeserializationError parseError = deserializeJson(response, http.getStream());
  http.end();
  if (parseError || !response.is<JsonArray>()) {
    logLine("ERROR", "JSON", "risposta entities non valida o non e un array");
    setStatus("Formato elenco entità non valido");
    return false;
  }

  uint16_t total = 0, available = 0, writable = 0;
  uint8_t panelCount = 0;
  for (JsonVariant item : response.as<JsonArray>()) {
    if (!item.is<JsonObject>()) continue;
    ++total;
    const bool isAvailable = item["available"].as<bool>();
    const bool isWritable = item["writable"].as<bool>();
    if (isAvailable) ++available;
    if (isWritable) ++writable;

    const String domain = item["domain"] | "";
    if ((domain != "light" && domain != "switch") || panelCount >= kMaxPanelEntities) continue;
    PanelEntity& target = panelEntities_[panelCount++];
    target.id = item["id"].as<String>();
    target.name = item["name"].as<String>();
    if (target.name.length() == 0) target.name = target.id;
    target.domain = domain;
    target.state = normalizedState(item["state"].as<String>());
    target.available = isAvailable;
    target.writable = isWritable;
  }
  entityCount_ = total;
  availableCount_ = available;
  writableCount_ = writable;
  panelEntityCount_ = panelCount;
  ++entityRevision_;
  online_ = true;
  setStatus("Online: " + String(total) + " entità, " + String(panelCount) + " luci/prese");
  return true;
}

bool DomusClient::executeCommand(uint8_t index) {
  if (pendingEntityId_.length() > 0) {
    setStatus("Attendi la conferma del comando precedente");
    return false;
  }
  const PanelEntity* entity = index < panelEntityCount_ ? &panelEntities_[index] : nullptr;
  if (!online_ || !entity || !entity->available || !entity->writable ||
      !domus_panel::isControllableDomain(entity->domain.c_str())) {
    setStatus("Entità non disponibile o non autorizzata");
    return false;
  }

  const domus_panel::ToggleAction action = domus_panel::actionForState(entity->state.c_str());
  if (action == domus_panel::ToggleAction::kNone) {
    setStatus("Stato non riconosciuto: comando annullato");
    return false;
  }
  const String service = action == domus_panel::ToggleAction::kTurnOn ? "turn_on" : "turn_off";

  WiFiClientSecure tls;
  tls.setCACert(config_.caPem.c_str());
  HTTPClient http;
  http.setTimeout(kHttpTimeoutMs);
  const String url = config_.serverUrl + "/api/v1/entities/" + entity->id + "/command";
  if (!http.begin(tls, url)) {
    logLine("ERROR", "TLS", "HTTPClient.begin command non riuscito; verificare URL e CA");
    setStatus("Impossibile iniziare TLS/comando");
    return false;
  }
  http.addHeader("Authorization", "Bearer " + token_);
  http.addHeader("Content-Type", "application/json");
  JsonDocument request;
  request["service"] = service;
  request["params"].to<JsonObject>();
  String payload;
  serializeJson(request, payload);
  const uint32_t requestStartedMs = millis();
  const int code = http.POST(payload);
  logHttpResult("entity_command", code, millis() - requestStartedMs);
  http.end();

  if (code == HTTP_CODE_ACCEPTED) {
    pendingEntityId_ = entity->id;
    pendingExpectedState_ = service == "turn_on" ? "ON" : "OFF";
    pendingDeadlineMs_ = millis() + 10000;
    nextPollMs_ = millis() + 1000;
    setStatus("Comando accettato; attendo conferma dello stato");
    return true;
  }
  if (code == HTTP_CODE_UNAUTHORIZED) {
    token_ = "";
    loginRequired_ = true;
    online_ = false;
    setStatus("Sessione scaduta: nuovo login");
  } else if (code == HTTP_CODE_FORBIDDEN) {
    setStatus("Domus ha negato il comando");
  } else {
    setStatus("Comando rifiutato (HTTP " + String(code) + ")");
  }
  return false;
}

void DomusClient::tick(uint32_t now) {
  if (!configured()) { online_ = false; return; }
  if (!WiFi.isConnected()) {
    if (wasWifiConnected_) logLine("WARN", "WIFI", "connessione persa; sessione Bearer invalidata");
    wasWifiConnected_ = false;
    online_ = false;
    token_ = "";
    loginRequired_ = true;
    connectWiFi(now);
    return;
  }
  if (!wasWifiConnected_) {
    wasWifiConnected_ = true;
    const String ip = String("connesso; IP=") + WiFi.localIP().toString();
    logLine("INFO", "WIFI", ip.c_str());
  }
  // mbedTLS validates certificate validity dates; synchronize the ESP32 clock
  // before the first TLS handshake instead of weakening certificate checks.
  if (!timeSynced_) {
    if (!timeSyncRequested_ || domus_panel::deadlineReached(now, nextTimeSyncMs_)) {
      configTime(0, 0, "pool.ntp.org", "time.cloudflare.com");
      timeSyncRequested_ = true;
      timeSyncStartMs_ = now;
      timeSyncWarned_ = false;
      nextTimeSyncMs_ = now + 60000;
      setStatus("Sincronizzazione orologio NTP...");
    }
    const time_t currentTime = time(nullptr);
    if (currentTime < 1735689600) {
      if (!timeSyncWarned_ && static_cast<int32_t>(now - timeSyncStartMs_) >= 15000) {
        timeSyncWarned_ = true;
        logLine("WARN", "NTP", "orologio non sincronizzato; HTTPS resta sospeso");
        setStatus("Ora non sincronizzata: TLS sospeso, verificare NTP");
      }
      return;
    }
    timeSynced_ = true;
    setStatus("Orologio sincronizzato; avvio HTTPS");
  }
  if (loginRequired_ || token_.length() == 0) {
    online_ = false;
    if (login(now)) nextPollMs_ = 0;
    return;
  }
  if (pendingEntityId_.length() > 0) {
    if (!domus_panel::deadlineReached(now, nextPollMs_)) return;
    nextPollMs_ = now + 1500;
    if (!refreshEntities(now)) {
      online_ = false;
      return;
    }
    bool confirmed = false;
    for (uint8_t i = 0; i < panelEntityCount_; ++i) {
      if (panelEntities_[i].id == pendingEntityId_ &&
          panelEntities_[i].state.equalsIgnoreCase(pendingExpectedState_)) {
        confirmed = true;
        break;
      }
    }
    if (confirmed) {
      pendingEntityId_ = "";
      pendingExpectedState_ = "";
      setStatus("Stato aggiornato confermato da Domus");
    } else if (domus_panel::deadlineReached(now, pendingDeadlineMs_)) {
      pendingEntityId_ = "";
      pendingExpectedState_ = "";
      setStatus("Comando accettato, ma stato non ancora confermato");
    } else {
      setStatus("Comando accettato; attendo aggiornamento del dispositivo");
    }
    return;
  }
  if (domus_panel::deadlineReached(now, nextPollMs_)) {
    nextPollMs_ = now + kPollIntervalMs;
    if (!refreshEntities(now)) online_ = false;
  }
}

DomusSnapshot DomusClient::snapshot() const {
  DomusSnapshot copy;
  if (!snapshotMutex_) return copy;
  if (xSemaphoreTake(snapshotMutex_, pdMS_TO_TICKS(20)) == pdTRUE) {
    copy = snapshot_;
    xSemaphoreGive(snapshotMutex_);
  }
  return copy;
}

void DomusClient::publishSnapshot() {
  if (!snapshotMutex_) return;
  DomusSnapshot next;
  next.status = statusText_;
  next.online = online_;
  next.wifiConnected = WiFi.isConnected();
  next.entityCount = entityCount_;
  next.availableCount = availableCount_;
  next.writableCount = writableCount_;
  next.panelEntityCount = panelEntityCount_;
  next.entityRevision = entityRevision_;
  for (uint8_t i = 0; i < panelEntityCount_ && i < kMaxPanelEntities; ++i) {
    next.panelEntities[i] = panelEntities_[i];
  }
  if (xSemaphoreTake(snapshotMutex_, pdMS_TO_TICKS(100)) == pdTRUE) {
    snapshot_ = next;
    xSemaphoreGive(snapshotMutex_);
  }
}

bool DomusClient::commandEntity(uint8_t index, uint32_t entityRevision) {
  if (!commandQueue_ || index >= kMaxPanelEntities) return false;
  CommandRequest request;
  request.index = index;
  request.entityRevision = entityRevision;
  return xQueueSend(commandQueue_, &request, 0) == pdTRUE;
}

void DomusClient::processQueuedCommands() {
  CommandRequest request;
  // Execute at most one command per pass; never block the UI task.
  if (commandQueue_ && xQueueReceive(commandQueue_, &request, 0) == pdTRUE) {
    if (!domus_panel::commandRevisionIsCurrent(request.entityRevision, entityRevision_)) {
      logLine("WARN", "COMMAND", "scartato tocco riferito a un elenco entita superato");
      setStatus("Elenco aggiornato: riprova il comando");
      return;
    }
    executeCommand(request.index);
  }
}

void DomusClient::networkTaskEntry(void* context) {
  static_cast<DomusClient*>(context)->networkTaskLoop();
}

void DomusClient::networkTaskLoop() {
  WiFi.mode(WIFI_STA);
  WiFi.setSleep(false);
  logLine("INFO", "TASK", "domus-net avviato su core 0; stack configurato 16384 byte");
  logRuntimeDiagnostics();
  for (;;) {
    handleSerial();
    processQueuedCommands();
    const uint32_t now = millis();
    tick(now);
    // Avoid allocating/copying the String-heavy snapshot at the 100 Hz task rate.
    if (now - lastSnapshotPublishMs_ >= 250) {
      publishSnapshot();
      lastSnapshotPublishMs_ = now;
    }
    if (now - lastDiagnosticsMs_ >= 60000) {
      logRuntimeDiagnostics();
      lastDiagnosticsMs_ = now;
    }
    vTaskDelay(pdMS_TO_TICKS(10));
  }
}
