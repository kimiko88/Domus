# Domus 🏠 — Manuale Utente

> **Versione**: 1.0.0 · **Aggiornato**: 4 dicembre 2026  
> **Piattaforme**: Raspberry Pi 4 ARM64 (Domus OS), Linux/Docker, macOS/Windows (sviluppo)

---

## Indice

1. [Introduzione](#1-introduzione)
2. [Installazione](#2-installazione)
   - 2.1 [Domus OS — Flash immagine su Raspberry Pi 4](#21-domus-os--flash-immagine-su-raspberry-pi-4)
   - 2.2 [Docker Compose](#22-docker-compose)
   - 2.3 [Installazione nativa su Linux](#23-installazione-nativa-su-linux)
   - 2.4 [Sviluppo locale (Go + Node)](#24-sviluppo-locale-go--node)
3. [Primo avvio — Onboarding](#3-primo-avvio--onboarding)
4. [Navigazione nell'interfaccia](#4-navigazione-nellinterfaccia)
5. [Dashboard e Stanze](#5-dashboard-e-stanze)
6. [Dispositivi ed Entità](#6-dispositivi-ed-entità)
7. [Automazioni](#7-automazioni)
8. [Scene](#8-scene)
9. [Cronologia e Grafici](#9-cronologia-e-grafici)
10. [Gestione Famiglia e Permessi](#10-gestione-famiglia-e-permessi)
11. [Impostazioni e Configurazione](#11-impostazioni-e-configurazione)
12. [Diagnostica Hardware (Domus OS)](#12-diagnostica-hardware-domus-os)
13. [Modalità Manutenzione SSH](#13-modalità-manutenzione-ssh)
14. [Backup e Ripristino](#14-backup-e-ripristino)
15. [Log di Audit](#15-log-di-audit)
16. [Riferimento Configurazione (`domus.toml`)](#16-riferimento-configurazione-domustoml)
17. [Tuya Local & Smart Life (LAN-First)](#17-tuya-local--smart-life-lan-first)
18. [Mappa della Casa e Piani (Floor Plan)](#18-mappa-della-casa-e-piani-floor-plan)
19. [Faccende Domestiche e Promemoria (Chores)](#19-faccende-domestiche-e-promemoria-chores)
20. [App Mobile iOS e Android (Capacitor)](#20-app-mobile-ios-e-android-capacitor)
21. [Ottimizzazione Dinamica Tariffe Energetiche (PUN / Nord Pool / Octopus)](#21-ottimizzazione-dinamica-tariffe-energetiche-pun--nord-pool--octopus)
22. [Videosorveglianza & Visione AI (Local NVR)](#22-videosorveglianza--visione-ai-local-nvr-con-onnx)
23. [Flashing Firmware USB da Browser (WebSerial)](#23-flashing-firmware-usb-da-browser-webserial)
24. [Designer Visuale Automazioni a Flowchart (Node-RED Nativo)](#24-designer-visuale-automazioni-a-flowchart-node-red-nativo)
25. [Ridondanza Hardware & High Availability Failover Dual-Hub](#25-ridondanza-hardware--high-availability-failover-dual-hub)
26. [Satelliti Vocali Always-On Multi-Stanza ("Ehi Domus")](#26-satelliti-vocali-always-on-multi-stanza-ehi-domus)
27. [Centrale Allarme Integrata (Alarm Control Panel)](#27-centrale-allarme-integrata-alarm-control-panel)
28. [Accoppiamento LAN 1-Click & Catalogo Marchi Zero-Cloud](#28-accoppiamento-lan-1-click--catalogo-marchi-zero-cloud)
29. [Lista della Spesa Familiare Condivisa](#29-lista-della-spesa-familiare-condivisa)
30. [Risoluzione dei Problemi](#30-risoluzione-dei-problemi)
31. [Domande Frequenti (FAQ)](#31-domande-frequenti-faq)
32. [Storico climatico e analisi delle stanze](#32-storico-climatico-e-analisi-delle-stanze)
33. [Armadietto Farmaci e Dispensa](#33-armadietto-farmaci-e-dispensa)
34. [Tour interattivo e guida multilingue](#34-tour-interattivo-e-guida-multilingue)
35. [Bilancio Casa e gestione delle spese](#35-bilancio-casa-e-gestione-delle-spese)

---

## 1. Introduzione

**Domus** è un hub domotico locale *privacy-first*: il nucleo (automazioni, dispositivi LAN, dashboard e storico) funziona nella rete di casa senza cloud obbligatorio. Le integrazioni cloud opzionali, se configurate, comunicano con il rispettivo fornitore e richiedono Internet. È scritto in Go moderno e Vue 3 + TypeScript, ottimizzato per girare su un Raspberry Pi 4 con meno di 30 MB di RAM di occupazione del backend.

### Caratteristiche principali

| Funzionalità | Descrizione |
|---|---|
| **Local-first** | Automazioni, dashboard e telemetria senza Internet |
| **Ultra leggero** | Backend ~25 MB RAM, database SQLite WAL embedded |
| **MQTT nativo** | Supporto Zigbee2MQTT, ESPHome, MQTT generico |
| **Automazioni DSL** | Motore a regole JSON: trigger, condizioni, azioni |
| **Multi-famiglia RBAC** | Admin, Operator, Viewer con invito tramite link |
| **Domus OS** | Immagine Linux embedded per RPi 4, aggiornamenti A/B atomici |
| **PWA installabile** | Funziona come app nativa su iOS, Android, desktop |
| **5 lingue** | IT EN FR ES DE |

> [!NOTE]
> Domus **non richiede** account su server remoti, abbonamenti o connessione Internet per il funzionamento quotidiano. Internet serve solo per aggiornare Domus stesso.

---

## 2. Installazione

### 2.1 Domus OS — Flash immagine su Raspberry Pi 4

Domus OS è la modalità di installazione consigliata: un'immagine Linux embedded completa e immutabile da scrivere direttamente su SSD/microSD.

#### Requisiti hardware

| Componente | Minimo | Consigliato |
|---|---|---|
| **Board** | Raspberry Pi 4 Model B | Raspberry Pi 4 Model B 4 GB |
| **Storage** | microSD 16 GB (Classe 10) | SSD USB 3.0 64 GB+ |
| **RAM** | 2 GB | 4 GB o 8 GB |
| **Rete** | Ethernet LAN | Ethernet Gigabit |
| **Alimentazione** | USB-C 5V/3A | Alimentatore ufficiale RPi 15W |

#### Procedura di flash

**Su Windows** (con [Raspberry Pi Imager](https://www.raspberrypi.com/software/)):

1. Scarica l'immagine `domus-os-rpi4-arm64.img.xz`.
2. Apri **Raspberry Pi Imager** → scegli **"Use Custom"** → seleziona il file `.img.xz`.
3. Seleziona il tuo SSD/microSD come destinazione.
4. Clicca **Write** e attendi il completamento (la verifica è automatica).

**Su macOS/Linux** (con `dd`):

```bash
# Decomprimere e scrivere in un solo passaggio
xzcat domus-os-rpi4-arm64.img.xz | sudo dd of=/dev/sdX bs=4M status=progress conv=fsync
sync
```

> [!CAUTION]
> Sostituisci `/dev/sdX` con il percorso corretto del tuo dispositivo storage. L'uso errato di `dd` può cancellare irrecuperabilmente altri dischi. Verifica con `lsblk` o `diskutil list`.

#### Primo avvio con Domus OS

1. Inserisci la microSD o collega l'SSD al Raspberry Pi.
2. Connetti il Raspberry Pi alla rete tramite cavo Ethernet.
3. Collega l'alimentazione.
4. Dopo circa 60 secondi, apri un browser e naviga su:

```
http://domus.local
```

Il dispositivo viene annunciato automaticamente nella LAN tramite **mDNS** (Avahi). Non è necessario conoscere l'indirizzo IP assegnato dal router.

> [!TIP]
> Se `domus.local` non funziona su Windows, assicurati che il servizio **Bonjour** sia installato (incluso con iTunes). Su Android, usa un'app "Network Scanner" per trovare l'IP del Raspberry Pi.

---

### 2.2 Docker Compose

Modalità consigliata per ambienti containerizzati e test rapidi.

**Prerequisiti**: Docker Engine 24+ · Docker Compose v2+

```bash
git clone https://github.com/domus-hub/domus.git
cd domus

# Avvia hub Domus + broker MQTT Mosquitto
docker compose -f deployments/docker/docker-compose.yml up -d --build
```

L'hub sarà disponibile su `http://localhost:8080`.

```bash
# Fermare il servizio
docker compose -f deployments/docker/docker-compose.yml down
```

I dati vengono persistiti nel volume Docker `domus_data`.

---

### 2.3 Installazione nativa su Linux

Script di installazione automatizzato per Raspberry Pi OS, Debian e Ubuntu.

```bash
git clone https://github.com/domus-hub/domus.git
cd domus

sudo ./deployments/scripts/install.sh
```

Lo script esegue automaticamente:
- Rilevamento architettura (`arm64` / `amd64`)
- Creazione utente di sistema non privilegiato `domus`
- Compilazione o copia dei binari
- Installazione unità systemd con hardening
- Abilitazione e avvio del servizio

Inoltre genera automaticamente, solo alla prima installazione, una coppia di chiavi **VAPID P-256** per le notifiche Web Push e scrive le variabili `DOMUS_VAPID_PUBLIC_KEY`, `DOMUS_VAPID_PRIVATE_KEY` e `DOMUS_VAPID_SUBJECT` in `/etc/domus/domus.env`. Il file è leggibile dal servizio Domus e protetto con permessi `0640`; le chiavi non vengono mostrate nel terminale e non sono rigenerate durante gli aggiornamenti.

Per usare un recapito reale come identificativo del mittente Web Push, modifica `DOMUS_VAPID_SUBJECT` in `/etc/domus/domus.env`, ad esempio `mailto:admin@example.com`, quindi riavvia il servizio:

```bash
sudo systemctl restart domus
```

**Non cancellare o rigenerare la coppia VAPID dopo aver registrato i browser:** le sottoscrizioni esistenti sono associate alla chiave pubblica originale.

```bash
# Disinstallazione
sudo ./deployments/scripts/uninstall.sh
```

---

### 2.4 Sviluppo locale (Go + Node)

**Prerequisiti**: Go 1.23+ · Node.js 20+

```bash
# Backend Go
make run

# Frontend Vue 3 (secondo terminale)
cd web && npm install && npm run dev
```

- Frontend hot-reload: `http://localhost:5173`
- Backend API: `http://localhost:8080`
- Swagger UI: `http://localhost:8080/docs`

---

## 3. Primo avvio — Onboarding

Al primo accesso, Domus mostra una **procedura guidata** per configurare l'account amministratore principale.

### Creazione account amministratore

Compila i campi nella pagina `/setup`:

| Campo | Descrizione |
|---|---|
| **Nome utente** | Identificativo univoco (es. `admin`, `mario`) |
| **Password** | Minimo 8 caratteri. Hashata con **Argon2id** — mai memorizzata in chiaro |
| **Email** | Opzionale, usata solo per identificazione |

> [!IMPORTANT]
> L'endpoint `/api/v1/auth/setup` è disponibile **una sola volta**. Dopo la creazione del primo admin, viene bloccato automaticamente (`409 Conflict`).

### Configurazione lingua

Vai in **Impostazioni** → seleziona la lingua preferita:  
Italiano · English · Français · Español · Deutsch

La scelta viene salvata nel browser e applicata immediatamente.

---

## 4. Navigazione nell'interfaccia

L'interfaccia è una **Progressive Web App** (PWA) con design glassmorphico in dark mode, installabile su qualsiasi dispositivo come app nativa.

### Barra di navigazione

| Voce | Descrizione |
|---|---|
| **Dashboard** | Panoramica entità, stanze e stato dispositivi |
| **Aree** | Mappa gerarchica stanze/zone della casa |
| **Dispositivi** | Elenco hardware integrato |
| **Automazioni** | Gestione regole e DSL automazioni |
| **Scene** | Preset multi-dispositivo attivabili manualmente |
| **Cronologia** | Grafici storici delle entità |
| **Audit** | Log di sicurezza (solo Admin) |
| **Famiglia** | Gestione membri e inviti (solo Admin) |
| **Impostazioni** | Configurazione, lingua, diagnostica OS |

### Installare la PWA

- **iOS/Safari**: condividi → "Aggiungi alla schermata Home"
- **Android/Chrome**: menu ⋮ → "Aggiungi a schermata Home"
- **Desktop/Chrome**: icona nell'omnibar → "Installa Domus"

---

## 5. Dashboard e Stanze

La dashboard mostra tutte le entità attive. Le card si aggiornano **in tempo reale** via WebSocket.

Ogni card mostra: icona, nome, stato corrente, stanza, disponibilità e controllo rapido (toggle, slider).

### Gestione Aree

1. Vai in **Aree** → **"+ Nuova Area"**
2. Inserisci nome, icona e area genitore opzionale
3. Clicca **"Salva"**

Le aree supportano gerarchie (es. `Casa` → `Primo Piano` → `Camera da Letto`).

---

## 6. Dispositivi ed Entità

### Concetti chiave

| Termine | Significato |
|---|---|
| **Dispositivo** | Hardware fisico (es. lampadina Zigbee, sensore temperatura) |
| **Entità** | Capacità logica esposta da un dispositivo (es. `light.camera_letto`) |
| **Integrazione** | Adattatore che connette un protocollo a Domus |

### Protocolli supportati

| Protocollo | Modalità | Note |
|---|---|---|
| **MQTT generico** | Bidirezionale | Configura mapping topic↔entità in `domus.toml` |
| **Zigbee2MQTT** | Auto-discovery | Rilevamento automatico dispositivi Zigbee |
| **ESPHome** | Telemetria + Comandi | Mapper MQTT per sensori/attuatori ESPHome |
| **Tuya / Xiaomi / eWeLink / VeSync** | Cloud con circuit-breaker | Richiede Internet, con graceful fallback |

### Inviare un comando

Dalla card entità, usa i controlli inline. Per comandi avanzati:

1. Apri il pannello dettaglio dell'entità
2. Clicca **"Invia Comando"**
3. Scegli il servizio (es. `turn_on`, `set_brightness`)
4. Imposta i parametri e conferma

I comandi sono asincroni (`202 Accepted`). L'entità si aggiorna quando il dispositivo risponde via MQTT.

---

## 7. Automazioni

Le automazioni eseguono azioni automaticamente in risposta a eventi, stati o orari.

### Struttura

```
[Trigger] → [Condizioni (opzionale)] → [Azioni]
```

### Tipi di Trigger

| Tipo | `type` DSL | Parametri chiave |
|---|---|---|
| Cambio stato entità | `state` | `entity_id`, `from`, `to` |
| Soglia numerica | `numeric_state` | `entity_id`, `above` / `below` |
| Evento puntuale | `time` | `at` (es. `"07:30"`) |
| Evento applicazione | `event` | `event_type` |

### Tipi di Azione

| Tipo | `type` DSL | Parametri chiave |
|---|---|---|
| Comando entità | `call_service` | `entity_id`, `service`, `params` |
| Attiva scena | `activate_scene` | `scene_id` |
| Attendi | `delay` | `seconds` |

### Esempio: Accendi le luci al tramonto

```json
{
  "name": "Luci tramonto",
  "trigger": { "type": "time", "at": "20:00" },
  "conditions": [
    { "type": "weekday", "weekdays": ["mon","tue","wed","thu","fri","sat","sun"] }
  ],
  "actions": [
    {
      "type": "call_service",
      "entity_id": "light.soggiorno",
      "service": "turn_on",
      "params": { "brightness": 180 }
    }
  ]
}
```

### Modalità di esecuzione

| Modalità | Comportamento |
|---|---|
| `single` | Ignora nuovi trigger se già in esecuzione |
| `restart` | Cancella l'esecuzione corrente e ricomincia |
| `queued` | Accoda le nuove esecuzioni |

---

## 8. Scene

Le scene sono **preset multi-dispositivo** attivabili con un click o da automazioni.

**Creare una scena**:
1. Vai in **Scene** → **"+ Nuova Scena"**
2. Assegna nome e icona
3. Aggiungi azioni (`call_service`)
4. Salva

**Attivare una scena**:
- Manualmente: pulsante **"Attiva"** nella card
- Da automazione: azione `activate_scene` con `scene_id`
- Via API: `POST /api/v1/scenes/{id}/activate`

---

## 9. Cronologia e Grafici

**Cronologia** mostra l'andamento nel tempo di qualsiasi entità numerica.

1. Vai in **Cronologia**
2. Seleziona una o più entità
3. Scegli l'intervallo: **1h / 6h / 24h / 7g / 30g**

> [!NOTE]
> Retention predefinita: 30 giorni per stati sensori, 90 giorni per audit log. Configurabile in `domus.toml` sezione `[retention]`.

---

## 10. Gestione Famiglia e Permessi

Domus supporta più utenti con **permessi differenziati per ruolo** (RBAC).

### Ruoli

| Ruolo | Permessi |
|---|---|
| **Admin** | Gestione completa: utenti, automazioni, dispositivi, impostazioni, backup, audit |
| **Operator** | Comanda entità, attiva scene, gestisce automazioni |
| **Viewer** | Solo lettura: vede stati, cronologia, dashboard |

### Invitare un membro della famiglia

1. Vai in **Famiglia** → **"Invita Membro"**
2. Seleziona il ruolo (`operator` o `viewer`)
3. Scegli la scadenza (default: 48 ore)
4. Copia il link generato (`http://domus.local/register?token=...`)
5. Invia il link al membro

Il destinatario apre il link, crea le proprie credenziali e viene registrato con il ruolo assegnato.

### Gestire i membri (solo Admin)

- **Cambia ruolo**: seleziona il membro → "Modifica Ruolo"
- **Rimuovi membro**: pulsante "Rimuovi"
- **Revoca invito**: nella lista inviti → "Revoca"

> [!WARNING]
> Non è possibile rimuovere o degradare l'**ultimo amministratore** del sistema.

---

## 11. Impostazioni e Configurazione

| Scheda | Contenuto |
|---|---|
| **Generale** | Nome hub, lingua, fuso orario |
| **Profilo** | Cambio password e dati personali |
| **Sistema** | Metriche in tempo reale, versione, uptime |
| **Diagnostica** (Domus OS) | Telemetria SoC, slot A/B, export report |
| **Manutenzione** (Domus OS) | Abilitazione SSH temporanea |

---

## 12. Diagnostica Hardware (Domus OS)

> [!NOTE]
> Disponibile solo con **Domus OS** su Raspberry Pi 4.

### Metriche disponibili

| Metrica | Fonte | Note |
|---|---|---|
| **Temperatura SoC** | `/sys/class/thermal/thermal_zone0/temp` | Verde < 60°C · Ambra 60-75°C · Rosso > 75°C |
| **Carico CPU** | `/proc/loadavg` | Media 1m, 5m, 15m |
| **RAM** | `/proc/meminfo` | MB usati / totali + percentuale |
| **Disco `/data`** | `statvfs` | GB usati / totali su partizione persistente |
| **Slot A/B** | RAUC via D-Bus | Slot attivo e stato conferma |
| **App (container)** | containerd | Numero app attive |

### Export diagnostico

Clicca **"Esporta Report Diagnostico"** per scaricare `domus-diagnostics-YYYY-MM-DD.json`. I dati sensibili vengono automaticamente mascherati con `[REDACTED]`.

---

## 13. Modalità Manutenzione SSH

> [!NOTE]
> Disponibile solo su **Domus OS**. SSH è disattivato per default.

### Attivazione

1. Vai in **Impostazioni** → **"Modalità Manutenzione (SSH)"**
2. Seleziona la durata: 15m · 30m (default) · 60m · 120m (massimo)
3. (Opzionale) Incolla la tua **chiave pubblica SSH** (`ssh-ed25519 AAAA...`)
4. Clicca **"Attiva SSH"**

### Connessione

```bash
ssh root@domus.local
```

### Disattivazione

- **Automatica**: allo scadere del timer impostato
- **Manuale**: clicca **"Disattiva Immediatamente"**

> [!CAUTION]
> La chiave pubblica viene eliminata alla disattivazione. Dovrai reinserirla alla prossima sessione.

---

## 14. Backup e Ripristino

### Creare un backup

```bash
# Backup non cifrato (.tar.gz)
domus-cli backup -db /var/lib/domus/domus.db -config /etc/domus/domus.toml -out /backups

# Backup cifrato AES-256-GCM (.tar.gz.enc) — raccomandato
domus-cli backup -db /var/lib/domus/domus.db -out /backups -passphrase "La-mia-password-sicura"
```

### Ripristinare da backup

> [!WARNING]
> Il ripristino sovrascrive il database corrente. Ferma Domus prima: `sudo systemctl stop domus`

```bash
# Ripristino da backup non cifrato
domus-cli restore -archive /backups/domus-backup-20261004-120000.tar.gz -out /var/lib/domus

# Ripristino da backup cifrato
domus-cli restore \
  -archive /backups/domus-backup-20261004-120000.tar.gz.enc \
  -out /var/lib/domus \
  -passphrase "La-mia-password-sicura"

sudo systemctl start domus
```

### Automazione backup (cron)

```bash
# Backup giornaliero alle 03:00, mantieni ultimi 7 giorni
0 3 * * * /usr/local/bin/domus-cli backup -db /var/lib/domus/domus.db \
  -out /backups -passphrase "$(cat /etc/domus/backup.key)" && \
  find /backups -name "domus-backup-*.tar.gz.enc" -mtime +7 -delete
```

---

## 15. Log di Audit

La sezione **Audit** (solo Admin) registra ogni azione significativa:

| Campo | Descrizione |
|---|---|
| **Data/Ora** | Timestamp UTC |
| **Attore** | Utente che ha eseguito l'azione |
| **Azione** | Tipo di evento (login, entity_command, user_invite, ecc.) |
| **Target** | Oggetto dell'azione (ID entità, ID utente) |
| **Payload** | Dettagli JSON dell'operazione |

I log sono **immutabili**: non cancellabili dall'interfaccia. Retention default: 90 giorni.

---

## 16. Riferimento Configurazione (`domus.toml`)

Percorso: `/etc/domus/domus.toml` (nativa) o `./domus.toml` (locale).  
Tutti i parametri possono essere sovrascritti con variabili d'ambiente `DOMUS_*`.

```toml
[server]
host = "0.0.0.0"          # 0.0.0.0 = tutte le interfacce
port = 8080               # Porta HTTP
cookie_secure = false     # true se dietro reverse proxy HTTPS

[database]
path = "./data/domus.db"  # Percorso SQLite
wal_mode = true           # Write-Ahead Logging (consigliato)
busy_timeout_ms = 5000    # Timeout lock database (ms)
max_open_conns = 1        # 1 per SQLite single-writer

[logging]
level = "info"            # debug | info | warn | error
format = "json"           # json (produzione) | text (sviluppo)

[auth]
session_ttl = "2160h"             # Sessione rinnovata con 90 giorni di inattività
rate_limit_login_per_min = 10     # Tentativi login max per minuto/IP
argon2_time = 1                   # Parametro temporale Argon2id
argon2_memory = 65536             # Memoria Argon2id (64 MiB)
argon2_threads = 4                # Thread Argon2id

[retention]
state_history_days = 30     # Giorni storico stati sensori
audit_log_days = 90         # Giorni retention log audit
automation_run_days = 30    # Giorni retention esecuzioni automazioni
---

## 17. Tuya Local & Smart Life (LAN-First)

Domus supporta la comunicazione diretta via LAN con i dispositivi Tuya e Smart Life (prese smart, lampadine CCT/RGB, termostati, ciabatte smart).

- **Porte UDP 6666/6667**: ascolto dei broadcast di discovery Tuya legacy.
- **Porta UDP 7000**: discovery attiva e risposte dei dispositivi Tuya v3.5 (`REQ_DEVINFO`); deve essere raggiungibile sulla LAN.
- **Porta TCP 6668**: canale dati locale crittografato (protocollo Tuya in base alla versione).
- **Zero Cloud**: dopo aver estratto la `local_key` iniziale, i dispositivi comunicano interamente sulla rete locale senza dipendere dai server Tuya.

---

## 18. Mappa della Casa e Piani (Floor Plan)

La sezione **Mappa Piani** (`/floorplan`) consente di visualizzare la casa suddivisa in livelli (es. Piano Terra, Primo Piano, Giardino).

- **Piani Multi-Livello**: navigazione a schede tra i piani configurati con livello numerico.
- **Posizionamento Visuale (Drag-and-Drop)**: in modalità *Modifica Posizioni*, seleziona un dispositivo e fai clic sulla planimetria per impostare le coordinate X/Y percentuali (responsive su ogni schermo).
- **Controllo Diretto dai Marker**: fai clic su un marker di luce o presa per accenderla/spegnerla istantaneamente con feedback visivo a luminescenza (glow).

---

## 19. Faccende Domestiche e Promemoria (Chores)

La sezione **Faccende** (`/chores`) organizza i compiti domestici e le scadenze:

- **Ricorrenze**: compiti una tantum o ricorrenti (giornalieri, settimanali, mensili).
- **Assegnazione & Priorità**: assegna i compiti ai membri della famiglia con priorità *Bassa*, *Media*, *Alta*, o *Urgente*.
- **Promemoria Notifiche Automatiche**: il background scheduler controlla periodicamente i compiti in scadenza e invia notifiche in-app e push.
- **Completamento con Auto-Riprogrammazione**: contrassegnando un compito ricorrente come completato, Domus genera automaticamente la scadenza successiva.

---

## 20. App Companion Native iOS e Android (Swift 6 & Jetpack Compose)

Domus include companion app **100% native** per iOS e Android, progettate con architettura moderna per offrire massime prestazioni e zero dipendenze da framework ibridi o WebView:

- **iOS Companion App (`mobile/ios`)**: Scritta in **Swift 6** e **SwiftUI**, supporta **WidgetKit** (widget per schermata home e blocco), **ActivityKit** (Live Activities per allarme e compiti in corso), **CarPlay** per il controllo rapido dell'apertura cancelli/garage dall'auto e integrazione **Face ID / Touch ID**.
- **Android Companion App (`mobile/android`)**: Scritta in **Kotlin 2.x** e **Jetpack Compose**, include **Glance AppWidgets** per la home screen, **Quick Settings Tiles** (interruttori rapidi nella tendina di sistema), supporto **BiometricPrompt** e architettura MVI reattiva con StateFlow.

### Funzionalità di Rete e Sicurezza delle App Companion
- **Discovery LAN Automatica via mDNS (`_domus._tcp.local`)**: All'apertura sulla stessa rete Wi-Fi domestica, l'app individua istantaneamente il server Domus Hub in pochi millisecondi.
- **Doppio Trasporto & Fallback Remoto**: Connessione primaria a bassissima latenza via LAN con fallback automatico e trasparente su tunnel sicuro (HTTPS / WireGuard / Tailscale) quando ci si trova fuori casa.
- **Zero Mock / Dati Real-Time**: Tutti i flussi dati (entità, telemetria, cronologia, consumi, faccende e lista della spesa) provengono direttamente dal Core via REST e WebSocket bidirezionale in tempo reale.
- **Notifiche Push Native (APNs & FCM)**: Ricezione notifiche azionabili anche con app chiusa o in background, con canali prioritari e suoni critici per allarme e intrusioni.

---

## 21. Ottimizzazione Tariffe Energetiche

Domus contiene un modello per visualizzare una curva oraria e pianificare carichi flessibili. **La curva generata localmente è una stima dimostrativa, non una quotazione PUN, Nord Pool o Octopus.** È contrassegnata come `synthetic_estimate` e non può comandare dispositivi.

Per abilitare l'attuazione automatica serve un provider che consegni un calendario completo di 24 prezzi orari con data e sorgente verificabili. Le regole di carico possono inoltre specificare `max_price_kwh`: `0` è un limite valido (energia gratuita soltanto), mentre `-1` disabilita esplicitamente il limite. Un valore non finito o un negativo diverso da `-1` viene normalizzato al limite più sicuro (`0`). Per stimare il costo in euro deve essere configurata anche la potenza media del carico (`power_kw`). Senza quest'ultimo dato Domus non mostra stime di costo o risparmio fuorvianti.

La scadenza di una tariffa verificata provoca il tentativo di spegnimento dei carichi che l'ottimizzatore aveva acceso. In caso di errore di pubblicazione il sistema conserva lo stato necessario a ritentare al ciclo successivo.

## 22. Videosorveglianza & Visione AI (Local NVR)

Il repository contiene la pipeline NVR, la gestione delle telecamere, le zone di movimento, gli eventi e le clip. **L'inferenza ML non è attualmente disponibile in produzione.** I precedenti backend Coral, Hailo e CPU non eseguono ancora modelli reali; le risposte sintetiche e gli embedding derivati da hash sono stati rimossi.

Fino all'integrazione di un vero runtime e di modelli versionati:
- il backend AI segnala esplicitamente `unavailable`;
- le API di object detection, face embedding e riconoscimento targhe restituiscono un errore;
- il dispositivo acceleratore presente nel sistema non viene considerato prova di inferenza funzionante;
- i risultati simulati non devono attivare notifiche o allarmi.

Per abilitare la funzione servono modelli reali, runtime ONNX/Coral/Hailo testati e una suite di validazione su filmati reali.

## 23. Flashing Firmware USB da Browser (WebSerial)

Con Domus non servono terminali, script Python o software esterni (come esptool o ESPHome-Flasher) per programmare schede microcontrollore:

- **Standard WebSerial Nativo**: Collegando una scheda via cavo USB al computer o tablet (tramite browser Google Chrome, Edge od Opera), Domus comunica direttamente con la porta seriale USB.
- **Catalogo Firmware Ufficiale Integrato**:
  - **Tasmota**: Per interruttori Sonoff, prese smart Shelly o moduli relè generici.
  - **WLED**: Per strisce LED RGB/ARGB (WS2812B, SK6812) con effetti luminosi avanzati.
  - **ESPHome**: Firmware altamente personalizzabile con integrazione nativa Domus.
  - **Sonoff Zigbee Dongle**: Firmware router o coordinatore per chiavette USB Zigbee (CC2652P, EFR32).
- **Provisioning Wi-Fi Istantaneo**: Prima di avviare il flashing, puoi inserire SSID e password Wi-Fi; Domus inietterà i parametri di rete e la configurazione dell'hub nel firmware, consentendo al dispositivo di connettersi immediatamente alla LAN appena acceso.

> [!NOTE]
> La funzionalità WebSerial richiede un browser basato su Chromium con supporto per l'API WebSerial (Chrome 89+, Edge 89+).

---

## 24. Designer Visuale Automazioni a Flowchart (Node-RED Nativo)

Oltre al costruttore di regole dichiarativo a blocchi, Domus integra un designer grafico di flowchart SVG per creare logiche complesse in stile Node-RED:

- **Canvas Interattivo**: Posiziona ed organizza liberamente i nodi con il mouse o touch screen.
- **Tipologie di Nodi**:
  - **Trigger**: Cambi di stato entità, eventi temporali, coordinate solari, webhook in ingresso, scansione tag NFC.
  - **Condizioni (Gates)**: Confronto numerico, stato persona (a casa/fuori), fasce orarie, modalità allarme attiva.
  - **Azioni**: Controllo dispositivi, invio notifiche push azionabili, riproduzione annunci audio multi-room, attivazione scene.
- **Simulazione Dry-Run in Tempo Reale**: Testa l'automazione simulando eventi fittizi; il grafico evidenzierà visivamente il percorso dei dati e l'esito dei controlli senza alterare lo stato reale dei dispositivi.
- **Sincronizzazione Bidirezionale**: Le modifiche effettuate nel flowchart vengono salvate istantaneamente nel DSL JSON nativo di Domus, garantendo massima coerenza e portabilità.

---

## 25. Ridondanza Hardware & High Availability Failover Dual-Hub

Per installazioni che richiedono ridondanza, Domus include componenti per una configurazione a doppio nodo. L'effettiva disponibilità dipende dalla corretta configurazione e verifica di entrambi gli hub, della rete, della replica e del meccanismo di failover:

- **Indirizzo IP virtuale (VIP)**: può essere configurato un indirizzo condiviso tramite Keepalived. Il tempo di commutazione dipende dalla rete, dai controlli di salute e dalla configurazione effettiva: non è garantita una soglia fissa.
- **Replica SQLite WAL**: la configurazione prevede la replica delle modifiche verso il nodo secondario. Verifica che il follower sia raggiungibile e che il ritardo di replica sia accettabile prima di un cambio di ruolo.
- **Controllo dello stato**: usa gli strumenti di stato e diagnostica per verificare il ruolo dei nodi e la sincronizzazione.
- **Promozione manuale**: eseguila solo dopo aver verificato quale nodo è aggiornato e aver pianificato il passaggio. La presenza di due hub, da sola, non attiva una configurazione HA né garantisce assenza di perdita dati.

---


## 26. Satelliti Vocali Always-On Multi-Stanza ("Ehi Domus")

Domus espone API e componenti per integrare client/satelliti audio distribuiti nelle stanze (ad esempio Raspberry Pi Zero 2 W o ESP32-S3-BOX-3). L'hub non rende automaticamente always-on un microfono collegato: il client, il firmware di acquisizione e il rilevamento wake-word vanno predisposti e verificati separatamente:

- **Wake-Word Locale "Ehi Domus"**: Il riconoscimento della parola chiave avviene interamente a bordo del satellite tramite modello locale ultra-leggero, senza inviare audio continuo sulla rete.
- **Invio audio autenticato via HTTP**: Dopo la wake-word, il client satellite invia il campione PCM mono a 16 kHz al gateway `POST /api/v1/voice/process`; l'hub lo trascrive con Whisper e passa il testo all'assistente Domus.
- **Risoluzione Spaziale del Contesto**: Se dici *"Accendi la luce"* al satellite situato in Cucina, Domus sa automaticamente da quale stanza proviene la richiesta e accende la luce della Cucina, senza dover specificare il nome della stanza.
- **Pulsante Privacy Hardware**: I satelliti supportano un interruttore di disattivazione fisica del microfono con indicatore LED di stato rosso per garantire riservatezza assoluta.

---

## 26.1 Hardware e collegamento dell'assistente vocale

Per una prova in una sola stanza, la dotazione hardware più semplice è un **microfono USB compatibile USB Audio Class** e una **cassa USB alimentata** (oppure microfono USB + uscita audio del Raspberry Pi 4). Verifica i dispositivi ALSA con `arecord -l` e `aplay -l`. Attenzione: collegare fisicamente microfono e cassa non basta da solo. Il repository contiene l'endpoint HTTP e il motore di elaborazione, ma non include ancora un servizio ALSA always-on che acquisisca il microfono, rilevi la wake-word e invii autonomamente i campioni a Domus; serve un client/satellite che svolga questo compito.

Per una casa multi-stanza puoi distribuire un satellite per stanza:
- **ESP32-S3-BOX-3**: soluzione compatta con due microfoni digitali, altoparlante, pulsanti, display e USB-C. È una buona base hardware; per usarlo con Domus serve comunque il firmware client che rileva la wake-word e trasmette PCM all'hub.
- **Raspberry Pi Zero 2 W**: alternativa più personalizzabile, con microfono USB oppure HAT audio I2S (microfono digitale) e amplificatore/cassa I2S o speaker USB. Ha Wi-Fi e 512 MB di RAM; usalo per acquisizione, wake-word e playback, non per eseguire STT/LLM pesanti.

**Formato richiesto da Domus:** audio mono PCM signed 16-bit little-endian a 16 kHz. Dopo la wake-word, il satellite invia il comando a `POST /api/v1/voice/process` con `satellite_id` e `audio_base64`. In alternativa la stessa API accetta `text_prompt`. La risposta contiene la trascrizione, il testo dell'assistente e, se Piper è disponibile, `audio_base64` in formato WAV. L'endpoint è autenticato e richiede l'autorizzazione al controllo dei dispositivi: non esporlo direttamente su Internet.

### Motore STT/TTS e configurazione vocale

Domus usa direttamente il **protocollo Wyoming su TCP** quando gli indirizzi sono configurati:
- Whisper STT: `DOMUS_WHISPER_ADDR=127.0.0.1:10300`
- Piper TTS: `DOMUS_PIPER_ADDR=127.0.0.1:10200`
- Lingua: `DOMUS_VOICE_LANGUAGE=it`
- Modello Piper: `DOMUS_VOICE_MODEL=it_IT-paola-medium`

Whisper e Piper devono essere già installati e avviati: Domus non scarica né installa i modelli vocali. Con Docker Compose, usa i nomi dei container sulla rete Docker oppure un IP host raggiungibile dal container. Il protocollo Wyoming TCP non è un endpoint REST.

Per compatibilità sono mantenuti gli adapter HTTP opzionali: `POST {DOMUS_WHISPER_ENDPOINT}/transcribe` riceve PCM binario e restituisce `{"text":"..." }`; `POST {DOMUS_PIPER_ENDPOINT}/synthesize` riceve `{"text":"...","voice":"it_IT-paola-medium"}` e restituisce WAV. Questi endpoint vengono usati solo quando il rispettivo indirizzo Wyoming non è configurato.

Il satellite Linux richiede `arecord` e `aplay` (pacchetto `alsa-utils`), un servizio Wyoming wake-word configurato su `DOMUS_VOICE_SATELLITE_WAKE_ADDR` e un token Bearer per chiamare Domus. L'audio viene inviato solo dopo la wake-word. Registra il suo ID in `DOMUS_VOICE_SATELLITES_JSON` per associare i comandi alla stanza.

> **Prestazioni:** un Raspberry Pi 4 può gestire Domus e l'acquisizione audio, ma Whisper e un LLM locale possono rendere la risposta vocale lenta se condividono CPU e RAM. Per una conversazione più fluida valuta un mini-PC locale per STT/LLM, mantenendo il Raspberry Pi come hub domotico.

## 26.2 OpenDisplay e-paper

La configurazione, i comandi disponibili e i limiti correnti del bridge OpenDisplay sono descritti in [`docs/integrations/opendisplay.md`](integrations/opendisplay.md).

## 27. Centrale Allarme Integrata (Alarm Control Panel)

La centrale allarme integra sensori e attuatori compatibili per fornire funzioni di sicurezza domotica. Non sostituisce un impianto antintrusione certificato né un servizio di vigilanza:

- **Quattro Modalità di Protezione**:
  - `Disarmed`: Allarme disattivato per normale vita quotidiana.
  - `Arm Home`: Protezione perimetrale (finestre, porte) attiva, sensori di movimento interni disattivati.
  - `Arm Night`: Protezione perimetrale e zone giorno attive, camere da letto escluse.
  - `Arm Away`: Tutti i sensori perimetrali e volumetrici attivi al 100%.
- **PIN di Sicurezza & Ritardi**: Supporto PIN numerico per armo/disarmo, con timer configurabili per ritardo di uscita (es. 45s) e ritardo di ingresso (es. 30s).
- **Zigbee Direct Binding**: quando supportato dal modello e configurato correttamente, alcuni sensori possono comunicare direttamente con le sirene. Verifica il binding e prova la risposta reale dei dispositivi; non presumere che tutti i sensori o tutte le sirene lo supportino.

---

## 28. Accoppiamento LAN 1-Click & Catalogo Marchi Zero-Cloud

Per i dispositivi con protocollo locale supportato, l'aggiunta può avvenire senza account cloud del produttore. La compatibilità dipende da modello, generazione, firmware, protocollo e driver disponibili:

- **Scansione Automatica LAN**: Domus ascolta i pacchetti mDNS, SSDP e broadcast di rete per individuare i dispositivi appena collegati al Wi-Fi.
- **Supporto Marchi Nativo**:
  - **Shelly (Gen1, Gen2, Gen3)**: Controllo via protocollo CoAP o RPC locale su porta 80.
  - **Philips Hue Bridge**: Rilevamento bridge locale via SSDP e associazione con pressione del pulsante fisico.
  - **TP-Link Kasa & Tapo**: Comunicazione crittografata locale su porta 9999 senza cloud TP-Link.
  - **Nanoleaf & Yeelight**: Protocolli API Open locali per barre e pannelli luminosi.
  - **Tuya Local**: Accoppiamento diretto basato sulle chiavi locali per prese, termostati e interruttori Smart Life.
- **Associazione guidata**: quando la discovery identifica un dispositivo supportato, la procedura può proporre l'associazione e la creazione delle entità disponibili. Verifica sempre le capacità rilevate e assegna il dispositivo alla stanza corretta.

---

## 29. Lista della Spesa Familiare Condivisa

Una lista della spesa intelligente pensata per tutta la famiglia:

- **Sincronizzazione Real-Time**: Qualsiasi aggiunta o spunta viene sincronizzata istantaneamente su tutti gli smartphone e tablet dei componenti della famiglia tramite WebSocket.
- **Raggruppamento Intelligente per Reparto**: Gli articoli vengono categorizzati automaticamente (es. Ortofrutta, Latticini, Forno, Bevande, Cura della casa) per facilitare gli acquisti al supermercato.
- **Integrazione con Assistente Vocale**: l'aggiunta tramite voce è disponibile solo se hai configurato un client/satellite vocale funzionante e autorizzato.
- **Archiviazione Rapida**: Con un clic su *"Pulisci completati"* rimuovi tutti i prodotti acquistati mantenendo la lista ordinata.

---

## 30. Risoluzione dei Problemi

### `domus.local` non raggiungibile

1. Verifica che dispositivo e Raspberry Pi siano sulla stessa rete LAN.
2. Su Windows, installa [Bonjour Print Services](https://support.apple.com/kb/DL999).
3. Trova l'IP del Raspberry Pi nel pannello DHCP del router e accedi direttamente: `http://192.168.x.y`.

### Il servizio non si avvia

```bash
sudo journalctl -u domus -n 100 --no-pager
sudo systemctl status domus
```

### Password amministratore dimenticata

```bash
sudo systemctl stop domus
domus-cli reset-password -db /var/lib/domus/domus.db -user admin
sudo systemctl start domus
```

### Entità sempre offline

1. Verifica il broker MQTT: `systemctl status mosquitto`
2. Controlla i log MQTT: `journalctl -u domus | grep mqtt`
3. Verifica che il dispositivo pubblichi sul topic MQTT corretto.

### Database bloccato (`SQLITE_BUSY`)

```toml
[database]
busy_timeout_ms = 10000  # Aumenta a 10 secondi
```

### Temperatura SoC critica (> 75°C)

1. Verifica che il dissipatore sia installato correttamente.
2. Controlla il flusso d'aria attorno al case.
3. Considera un case con ventola attiva per ambienti caldi.

---

## 31. Domande Frequenti (FAQ)

**D: Domus funziona senza connessione Internet?**  
R: Sì. Tutte le funzioni core funzionano completamente offline. Internet serve solo per aggiornare il software, scaricare i prezzi PUN dell'energia o per integrazioni cloud opzionali.

**D: Posso usare Domus senza Raspberry Pi?**  
R: Sì. Domus gira su qualsiasi Linux x86-64 via Docker o installazione nativa.

**D: Quanti dispositivi supporta Domus?**  
R: Non c'è un limite fisso. Su Raspberry Pi 4 con 4 GB RAM, funziona correttamente con centinaia di entità MQTT e flussi video simultanei.

**D: I dati escono dalla mia rete?**  
R: Le funzioni core e lo storico climatico sono locali. Solo le integrazioni cloud opzionali inviano ai rispettivi fornitori i dati necessari al loro funzionamento.

**D: Come aggiorno Domus OS?**  
R: Domus OS usa aggiornamenti **A/B atomici** con RAUC. Un aggiornamento non riuscito ripristina automaticamente la slot precedente.

**D: Posso aggiungere un'integrazione personalizzata?**  
R: Sì. Implementa l'interfaccia `Integration` in Go e aggiungi il tuo adapter in `internal/plugins/`.

---

## 32. Storico climatico e analisi delle stanze

Domus può registrare in modo automatico le misure di temperatura e umidità dei sensori e dei termostati, insieme alla temperatura impostata e allo stato HVAC quando disponibili. La raccolta è eseguita dal backend: continua anche quando nessun browser è collegato.

### Registrazione

- Intervallo selezionabile: 1, 2, 5, 10, 15, 30 o 60 minuti (predefinito: 10 minuti).
- Sensori temperatura, sensori umidità e termostati possono essere inclusi o esclusi separatamente.
- La modalità intelligente registra anche le variazioni che superano le soglie configurate, oltre alla raccolta periodica.
- I sensori offline o non disponibili non vengono registrati come misurazioni valide.
- La temperatura misurata dal termostato è distinta dal setpoint; i valori in Fahrenheit vengono normalizzati in Celsius.

### Conservazione e aggregazioni SQLite

Il database conserva le misurazioni dettagliate per il numero di giorni scelto. La manutenzione compatta automaticamente i campioni più vecchi in aggregati orari (media, minimo, massimo e numero di misurazioni); gli aggregati orari più vecchi diventano aggregati giornalieri. La compattazione e la cancellazione avvengono nella stessa transazione, per evitare perdita di dati in caso di arresto durante la manutenzione. Gli aggregati giornalieri vengono mantenuti come storico a lungo termine.

### Dashboard Clima & storico

Apri **Automazioni & Media → Clima & storico** per consultare:
- Grafici interattivi per temperatura, umidità e setpoint, con selezione di stanze, sensori e termostati.
- Intervalli di 24 ore, 7 giorni, 30 giorni o periodo personalizzato.
- Riepiloghi per stanza con valori correnti, medie, minimi e massimi.
- Avvisi di soglia per temperatura e umidità, indicatori di comfort e rilevamento di variazioni anomale.
- Tasso di riscaldamento/raffreddamento e stima lineare dell'andamento nella prossima ora.
- Esportazione dello storico in CSV.

### Funzioni opzionali

Dalle impostazioni della pagina puoi attivare o disattivare singolarmente raccolta, campi registrati, campionamento intelligente, avvisi di soglia, analisi del comfort, confronto tra stanze, analisi termica, rilevamento anomalie, stima a un'ora e riepilogo climatico per stanza. Le soglie di temperatura e umidità, l'intervallo di raccolta e i periodi di conservazione sono modificabili.

La raccolta e l'analisi sono locali: i campioni climatici vengono archiviati nel database SQLite dell'istanza Domus e non richiedono un servizio cloud.

---


---

## 33. Armadietto Farmaci e Dispensa

Le sezioni **Armadietto Farmaci** (`/medicines`) e **Dispensa & Ricettario** (`/pantry`) aiutano a gestire scorte e date di utilizzo. I dati inseriti sono promemoria organizzativi: controlla sempre confezione, foglietto illustrativo e indicazioni del professionista sanitario. Domus non fornisce diagnosi, prescrizioni o consigli terapeutici.

### Inserimento e identificazione dei farmaci

- **Ricerca AIFA**: cerca per nome o principio attivo. I risultati e i campi precompilati dipendono dalla disponibilità del catalogo e dalla corrispondenza trovata.
- **Codice AIC e GS1 DataMatrix**: puoi incollare o acquisire un codice compatibile. Quando la decodifica e la ricerca hanno esito positivo, Domus può precompilare AIC, nome, lotto e scadenza.
- **Verifica manuale**: controlla sempre nome, dosaggio, principio attivo, AIC, lotto e data riportati sulla confezione prima di salvare.

### Scadenza della confezione, apertura e PAO

- **Scadenza confezione**: è la data riportata sulla confezione e resta distinta dalla data di apertura.
- **Data di apertura**: rimane vuota per una confezione nuova e non aperta. Inseriscila quando apri effettivamente il prodotto.
- **PAO (periodo dopo apertura)**: quando è noto e applicabile, Domus usa il numero di giorni configurato per calcolare la scadenza effettiva dopo l'apertura. La data calcolata non sostituisce le istruzioni del produttore.
- **Confezioni multiple**: l'inserimento in lotti può creare confezioni separate, così da mantenere tracciabilità delle rispettive date e quantità.
- **Conservazione e scorte**: puoi indicare posizione, necessità di frigorifero, quantità residua, unità, soglia minima, prescrizione e note.

Non dedurre il PAO dalla sola data di scadenza: inserisci il periodo solo quando è riportato o verificato per quel prodotto. Per prodotti che richiedono catena del freddo, rispetta le condizioni indicate dal produttore.

### Dispensa e ricette

La Dispensa permette di registrare prodotti alimentari, quantità, unità, soglie di scorta e date di scadenza. Le viste di riepilogo e il ricettario usano le informazioni inserite: aggiorna le quantità quando consumi o acquisti prodotti per mantenere attendibili i suggerimenti.

---

## 34. Tour interattivo e guida multilingue

Il **Tour interattivo** presenta in passaggi brevi le aree principali di Domus. Puoi avanzare, tornare indietro, selezionare un passaggio dai punti di navigazione oppure aprire direttamente la sezione descritta. Aprire una sezione chiude il pannello del tour senza registrare il completamento: puoi riprendere la consultazione dalla pagina Guida & Manuale o dalle Impostazioni.

La **Guida & Manuale** è consultabile dall'elemento di navigazione dedicato e dalle Impostazioni. Include ricerca nei titoli, nelle descrizioni e nei dettagli, filtri per categoria, espansione dei singoli argomenti e comandi per espandere o comprimere tutte le sezioni.

L'interfaccia web e il tour sono localizzati nelle sei lingue gestite da Domus: italiano, inglese, francese, spagnolo, tedesco e russo. La lingua si seleziona dalla barra superiore o dalle Impostazioni. I nomi delle sezioni e i collegamenti di navigazione seguono la lingua selezionata.

La guida descrive le funzioni disponibili e segnala quando una funzione dipende da provider, servizi esterni, hardware compatibile o configurazioni aggiuntive. In particolare, le curve tariffarie sintetiche non comandano dispositivi e l'inferenza AI delle telecamere resta non disponibile finché non viene installato e validato un runtime con modelli reali.

---

## 35. Bilancio Casa e gestione delle spese

La sezione **Bilancio Casa & Spese** (`/finance`) raccoglie le spese domestiche e permette di consultare riepiloghi per periodo. È uno strumento di registrazione e analisi dei dati inseriti, non un servizio bancario né un sistema di consulenza finanziaria.

### Registrare una spesa

1. Apri **Bilancio Casa & Spese** e seleziona il periodo da consultare: giorno, settimana, mese o anno.
2. Premi **Nuova Spesa** e inserisci descrizione, importo, data e categoria.
3. Specifica se il costo è fisso o variabile e, quando disponibile, indica metodo di pagamento e sottocategoria.
4. Aggiungi note e dati facoltativi pertinenti, come energia fatturata in kWh, gas in Smc o scadenza del contratto.
5. Salva la registrazione e verifica che compaia nell'elenco delle transazioni.

Puoi cercare le transazioni per testo e filtrare per categoria. Le registrazioni possono essere modificate o eliminate dalla tabella.

### Budget e riepiloghi

- **Budget mensile**: imposta un limite di spesa per il mese e consulta l'avanzamento nei KPI. Il sistema presenta un avviso quando la soglia configurata viene superata.
- **Indicatori**: il riepilogo mostra totale speso, confronto con il periodo precedente, budget, media giornaliera e rapporto tra spese fisse e variabili.
- **Categorie**: il grafico ad anello mostra la ripartizione delle spese per categoria; il grafico di tendenza visualizza l'andamento degli ultimi dodici mesi quando sono disponibili dati.
- **Suggerimenti**: le indicazioni di risparmio sono generate dai dati registrati e dalle informazioni presenti in Domus. Verifica sempre le registrazioni e le condizioni sottostanti prima di prendere decisioni.

### Qualità e riservatezza dei dati

Inserisci gli importi nella valuta prevista dall'istanza e controlla periodicamente le registrazioni. L'eventuale scadenza di un contratto è un promemoria: non equivale a una disdetta o a una rinegoziazione automatica. Le analisi dipendono dalla completezza dei dati e non costituiscono consulenza finanziaria, fiscale o contrattuale.

## Appendice A: API REST — Panoramica rapida

Documentazione completa e interattiva: `http://domus.local/docs`

| Gruppo | Endpoint principale |
|---|---|
| **Auth** | `POST /api/v1/auth/login` · `GET /api/v1/auth/me` |
| **Onboarding** | `POST /api/v1/auth/setup` |
| **Inviti & Famiglia** | `POST /api/v1/family/invites` · `GET /api/v1/family/members` · `PUT /api/v1/family/members/{id}/role` |
| **Entità** | `GET /api/v1/entities` · `POST /api/v1/entities/{id}/command` · `GET /api/v1/entities/{id}/history` |
| **Dispositivi & Mesh** | `GET /api/v1/devices` · `GET /api/v1/devices/bindings` · `POST /api/v1/devices/bindings` |
| **Aree** | `GET /api/v1/areas` · `POST /api/v1/areas` · `PUT /api/v1/areas/{id}` · `DELETE /api/v1/areas/{id}` |
| **Integrazioni & LAN** | `GET /api/v1/integrations` · `GET /api/v1/integrations/catalog` · `POST /api/v1/integrations/discovery/scan` · `POST /api/v1/integrations/discovery/pair` |
| **Xiaomi MiIO locale** | `POST /api/v1/integrations/xiaomi-home/discovery` · `POST /api/v1/integrations/xiaomi-home/devices` · `POST /api/v1/integrations/xiaomi-home/devices/{id}/commands` |
| **VeSync Cloud** | `GET /api/v1/integrations/vesync/status` · `PUT /api/v1/integrations/vesync/config` · `GET /api/v1/integrations/vesync/devices` · `POST /api/v1/integrations/vesync/devices/{id}/commands` · `POST /api/v1/integrations/vesync/disconnect` |
| **Midea SmartHome locale** | `GET /api/v1/integrations/midea/status` · `POST /api/v1/integrations/midea/discovery/scan` · `GET /api/v1/integrations/midea/devices` · `POST /api/v1/integrations/midea/devices` · `POST /api/v1/integrations/midea/devices/{id}/refresh` · `POST /api/v1/integrations/midea/devices/{id}/commands` · `DELETE /api/v1/integrations/midea/devices/{id}` |
| **Energia & Tariffe** | `GET /api/v1/energy/tariffs` · `GET /api/v1/energy/dynamic-tariffs` · `PUT /api/v1/energy/flexible-loads` · `POST /api/v1/energy/evaluate-tariffs` |
| **Telecamere & NVR** | `GET /api/v1/cameras` · `GET /api/v1/cameras/nvr/status` · `POST /api/v1/cameras/{id}/webrtc` · `GET /api/v1/cameras/events` |
| **Firmware & Flasher** | `GET /api/v1/ota/devices` · `GET /api/v1/ota/flasher/catalog` · `POST /api/v1/ota/flasher/provision` |
| **Alta Disponibilità** | `GET /api/v1/system/failover/status` · `POST /api/v1/system/failover/promote` |
| **Assistente Vocale** | `POST /api/v1/assistant/chat` · `GET /api/v1/assistant/satellites` · `POST /api/v1/assistant/satellites` |
| **Centrale Allarme** | `GET /api/v1/alarm` · `POST /api/v1/alarm/arm` · `POST /api/v1/alarm/disarm` · `PUT /api/v1/alarm/config` |
| **Lista della Spesa** | `GET /api/v1/shopping` · `POST /api/v1/shopping` · `POST /api/v1/shopping/{id}/toggle` · `POST /api/v1/shopping/clear-completed` |
| **Mappa Piani** | `GET /api/v1/floors` · `POST /api/v1/floors` · `GET/PUT /api/v1/floors/{id}/markers` |
| **Faccende Domestiche** | `GET /api/v1/chores` · `POST /api/v1/chores` · `POST /api/v1/chores/{id}/complete` |
| **Notifiche & Push** | `GET /api/v1/notifications` · `POST /api/v1/notifications/push/tokens` · `POST /api/v1/notifications/push/send` |
| **Webhooks (Inbound & Outbound)** | `POST /webhooks/{id}` · `GET/POST /api/v1/webhook-configs` · `GET/POST /api/v1/webhooks/outbound` · `POST /api/v1/webhooks/outbound/{id}/test` |
| **Chiamate Servizio Ecosistema** | `POST /api/v1/services/{domain}/{service}` |
| **Automazioni** | `GET /api/v1/automations` · `POST /api/v1/automations` · `POST /api/v1/automations/{id}/dry-run` |
| **Scene** | `POST /api/v1/scenes/{id}/activate` · `GET /api/v1/scenes` |
| **Storico climatico** | `GET/PUT /api/v1/climate/history/settings` · `GET /api/v1/climate/history/history` · `GET /api/v1/climate/history/summary` · `GET /api/v1/climate/history/export.csv` |
| **Sistema & Metriche** | `GET /api/v1/system/health` · `GET /api/v1/system/metrics` · `GET /api/v1/system/sun` |
| **OS Diagnostica** | `GET /api/v1/system/diagnostics` · `GET /api/v1/system/diagnostics/export` |
| **OS Manutenzione** | `POST /api/v1/system/maintenance/enable` · `POST /api/v1/system/maintenance/disable` |
| **Audit** | `GET /api/v1/audit` |

---

## Appendice B: WebSocket

**Endpoint**: `ws://domus.local/ws`  
**Autenticazione**: cookie di sessione valido (`domus_session`)

### Formato messaggi

```json
{
  "type": "entity_state_changed",
  "entity_id": "light.soggiorno",
  "state": { "on": true, "brightness": 180 },
  "changed_at": "2026-10-04T18:30:00Z"
}
```

---

*Domus v1.2.0 — Novembre 2026 · Licenza MIT*
