# Domus 🏠 — Manuale Utente

> **Revisione manuale**: 1.4 · **Aggiornato**: 1 gennaio 2027  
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
26. [Satelliti Vocali Multi-Stanza (wake-word esterna)](#26-satelliti-vocali-always-on-multi-stanza-ehi-domus)
27. [Centrale Allarme Integrata (Alarm Control Panel)](#27-centrale-allarme-integrata-alarm-control-panel)
28. [Accoppiamento LAN 1-Click & Catalogo Marchi Zero-Cloud](#28-accoppiamento-lan-1-click--catalogo-marchi-zero-cloud)
29. [Lista della Spesa Familiare Condivisa](#29-lista-della-spesa-familiare-condivisa)
30. [Risoluzione dei Problemi](#30-risoluzione-dei-problemi)
31. [Domande Frequenti (FAQ)](#31-domande-frequenti-faq)
32. [Storico climatico e analisi delle stanze](#32-storico-climatico-e-analisi-delle-stanze)
33. [Armadietto Farmaci e Dispensa](#33-armadietto-farmaci-e-dispensa)
34. [Tour interattivo e guida multilingue](#34-tour-interattivo-e-guida-multilingue)
35. [Bilancio Casa e gestione delle spese](#35-bilancio-casa-e-gestione-delle-spese)
36. [Impianti, manutenzioni e archivio manuali](#36-impianti-manutenzioni-e-archivio-manuali)
37. [Terapie e registrazione delle assunzioni](#37-terapie-e-registrazione-delle-assunzioni)
38. [Assegnazione e rotazione delle faccende](#38-assegnazione-e-rotazione-delle-faccende)
39. [Suggerimenti per la pianificazione dei pasti](#39-suggerimenti-per-la-pianificazione-dei-pasti)
40. [Importazione tariffe energetiche e previsioni solari](#40-importazione-tariffe-energetiche-e-previsioni-solari)
41. [Simulazione degli scenari di automazione](#41-simulazione-degli-scenari-di-automazione)
42. [Domus Intelligence](#42-domus-intelligence)
43. [Uso da smartphone e scorciatoie](#43-uso-da-smartphone-e-scorciatoie)
44. [Paginazione e raccolte numerose](#44-paginazione-e-raccolte-numerose)
45. [Programmazione settimanale del clima](#45-programmazione-settimanale-del-clima)
46. [Ricerca globale, aggiunta rapida e notifiche azionabili](#46-ricerca-globale-aggiunta-rapida-e-notifiche-azionabili)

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
| **6 lingue** | IT EN FR ES DE RU |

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
Italiano · English · Français · Español · Deutsch · Русский

La scelta viene salvata nel browser e applicata immediatamente.

---

## 4. Navigazione nell'interfaccia

L'interfaccia è una **Progressive Web App** (PWA) con design glassmorphico in dark mode, installabile su qualsiasi dispositivo come app nativa.

### Barra di navigazione

La navigazione laterale è organizzata per attività:

| Gruppo | Voci principali |
|---|---|
| **Panoramica** | Dashboard, dashboard personalizzate, mappa dei piani, telecamere |
| **Casa e famiglia** | Dispensa, lista spesa, farmaci, faccende, impianti e manutenzioni, manuali, finanze, famiglia |
| **Dispositivi e spazi** | Aree, dispositivi, integrazioni, helper virtuali, entità template, mesh |
| **Automazioni e media** | Automazioni, scene, programmazioni, energia, clima predittivo e storico, audio multi-room, zone |
| **Sistema e sicurezza** | Storico, registro eventi, Domus Intelligence, audit, Store, guida, impostazioni |

Su smartphone la barra inferiore espone scorciatoie per **Dashboard, Farmaci, Faccende, Lista Spesa e Menu**. La voce Dispositivi e tutte le altre sezioni rimangono disponibili nella navigazione laterale. Aprendo il menu laterale, la barra inferiore viene nascosta per evitare sovrapposizioni.

La disponibilità di una voce dipende dal ruolo e dai permessi dell'utente.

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

I log sono **immutabili**: non cancellabili dall'interfaccia. Retention default: 90 giorni. La vista Audit usa paginazione: scegli 10, 25 o 100 voci per pagina e consulta il totale dei risultati e il numero di pagina. L'accesso resta riservato agli amministratori. Le richieste API che omettono page e page_size mantengono il formato legacy.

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
- **Completamento con auto-riprogrammazione**: contrassegnando un compito ricorrente come completato, Domus genera automaticamente la scadenza successiva.
- **Paginazione elenco**: scegli 10, 25 o 100 faccende per pagina; i filtri restano applicati quando cambi pagina. La vista calendario ha una navigazione temporale separata.
- **Calendario settimanale su smartphone**: nella vista settimana compare un selettore dei sette giorni; scegli un giorno per mostrare solo le relative faccende. Su desktop resta visibile la settimana completa.

---

## 20. App Companion Native iOS e Android (Swift & Jetpack Compose)

Domus include companion app **100% native** per iOS e Android, progettate con architettura moderna per offrire massime prestazioni e zero dipendenze da framework ibridi o WebView:

- **iOS Companion App (`mobile/ios`)**: Scritta in **Swift** e **SwiftUI**, supporta **WidgetKit** (widget per schermata home e blocco), **ActivityKit** (Live Activities per allarme e compiti in corso), **CarPlay** per il controllo rapido dell'apertura cancelli/garage dall'auto e integrazione **Face ID / Touch ID**.
- **Android Companion App (`mobile/android`)**: Scritta in **Kotlin 2.x** e **Jetpack Compose**, include **Glance AppWidgets** per la home screen, **Quick Settings Tiles** (interruttori rapidi nella tendina di sistema), supporto **BiometricPrompt** e architettura MVI reattiva con StateFlow.

### Funzionalità di Rete e Sicurezza delle App Companion
- **Discovery LAN Automatica via mDNS (`_domus._tcp.local`)**: All'apertura sulla stessa rete Wi-Fi domestica, l'app individua istantaneamente il server Domus Hub in pochi millisecondi.
- **Doppio Trasporto & Fallback Remoto**: Connessione primaria a bassissima latenza via LAN con fallback automatico e trasparente su tunnel sicuro (HTTPS / WireGuard / Tailscale) quando ci si trova fuori casa.
- **Dati reali o vuoto**: le schermate mostrano solo dati del Core via REST/WebSocket; su errore o risultato vuoto restano vuote, senza dati campione mostrati come reali.
- **Notifiche Push Native (APNs & FCM)**: Ricezione notifiche azionabili anche con app chiusa o in background, con canali prioritari e suoni critici per allarme e intrusioni.

---

## 21. Ottimizzazione Tariffe Energetiche

Domus contiene un modello per visualizzare una curva oraria e pianificare carichi flessibili. **La curva generata localmente è una stima dimostrativa, non una quotazione PUN, Nord Pool o Octopus.** È contrassegnata come `synthetic_estimate` e non può comandare dispositivi.

Per abilitare l'attuazione automatica serve un provider che consegni un calendario completo di 24 prezzi orari con data e sorgente verificabili. Le regole di carico possono inoltre specificare `max_price_kwh`: `0` è un limite valido (energia gratuita soltanto), mentre `-1` disabilita esplicitamente il limite. Un valore non finito o un negativo diverso da `-1` viene normalizzato al limite più sicuro (`0`). Per stimare il costo in euro deve essere configurata anche la potenza media del carico (`power_kw`). Senza quest'ultimo dato Domus non mostra stime di costo o risparmio fuorvianti.

La scadenza di una tariffa verificata provoca il tentativo di spegnimento dei carichi che l'ottimizzatore aveva acceso. In caso di errore di pubblicazione il sistema conserva lo stato necessario a ritentare al ciclo successivo.

## 22. Videosorveglianza & Visione AI (Local NVR)

Domus offre **ingestione RTSP reale per telecamera** (`POST /api/v1/cameras/{id}/nvr/start`, autenticazione Basic/Digest, RTP interleaved su TCP, reconnect con backoff) con depacchettizzazione H.264 e contatori misurati (dimensioni, FPS da timestamp RTP, keyframe, pacchetti/frame persi) nello stato NVR. Con `DOMUS_NVR_RECORD_DIR` registra segmenti raw (`.rtpseg`, CRC32) e **MP4 frammentati riproducibili** (`.mp4`) con retention per età/dimensione. Lo **streaming WebRTC** (`POST /api/v1/cameras/{id}/webrtc`, admin autenticato con permesso camera) serve lo stesso H.264 via pion/webrtc; senza stream attivo risponde `409` invece di SDP fabbricati. La decodifica pixel è opt-in (`DOMUS_NVR_PIXEL_DECODE=1`) tramite ffmpeg esterno; senza ffmpeg lo stato dichiara `pixel_decode=unavailable`. **L'inferenza ML non è attualmente disponibile in produzione.** I precedenti backend Coral, Hailo e CPU non eseguono ancora modelli reali; le risposte sintetiche e gli embedding derivati da hash sono stati rimossi.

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

**Base HA opt-in (heartbeat/lease/fencing), non alta disponibilità completa.** Impostando `DOMUS_FAILOVER_PEER_URL`, `DOMUS_FAILOVER_HEARTBEAT_TOKEN` e `DOMUS_FAILOVER_LEASE_PATH`, gli hub si scambiano heartbeat e la leadership è un lease con epoch di fencing monotoni: la promozione avviene solo acquisendo il lease e un nodo "fenced" si dimette. **Non** ci sono Keepalived/VIP né replica WAL, e il lease coordina solo nodi che condividono il file di lease (stesso host o storage condiviso): non è un protocollo di consenso. Senza configurazione lo stato riporta `disabled` e le operazioni falliscono in modo esplicito. Non fare affidamento su Domus per continuità automatica del servizio.

---


## 26. Satelliti Vocali Multi-Stanza (wake-word esterna)

Domus espone API e componenti per integrare client/satelliti audio distribuiti nelle stanze (ad esempio Raspberry Pi Zero 2 W o ESP32-S3-BOX-3). L'hub non rende automaticamente always-on un microfono collegato: il client, il firmware di acquisizione e il rilevamento wake-word vanno predisposti e verificati separatamente:

- **Wake-word esterna richiesta**: Domus non include nessun modello wake-word (nessun modello "Ehi Domus" incluso). Il satellite invia i frame audio a un servizio Wyoming/openWakeWord fornito dall'operatore, e `wake_words` deve nominare esplicitamente un modello che quel servizio fornisce. È disponibile un privacy mute software/file che scarta l'audio localmente.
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

Il satellite Linux richiede `arecord` e `aplay` (pacchetto `alsa-utils`) e un token Bearer dedicato per chiamare Domus. Per la wake-word ci sono due modalità: `DOMUS_VOICE_SATELLITE_WAKE_MODE=local` usa un modello template on-device (registra almeno 3 ripetizioni della frase e crea il modello con `domus-wake-enroll -name ehi_domus -out ehi_domus.json take1.wav take2.wav take3.wav`, poi `DOMUS_VOICE_SATELLITE_LOCAL_WAKE_MODEL=ehi_domus.json`): nessun audio lascia il dispositivo per la detection. In alternativa un servizio Wyoming su `DOMUS_VOICE_SATELLITE_WAKE_ADDR`, che però invia l'audio del microfono fuori dal dispositivo e richiede il consenso esplicito `DOMUS_VOICE_SATELLITE_ALLOW_WAKE_EGRESS=true`. Anche l'invio del comando catturato all'hub richiede `DOMUS_VOICE_SATELLITE_ALLOW_COMMAND_EGRESS=true`; senza, il comando viene scartato. Registra il suo ID in `DOMUS_VOICE_SATELLITES_JSON` per associare i comandi alla stanza.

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

- **Scansione Automatica LAN**: Domus interroga mDNS (DNS-SD) e SSDP sulla rete locale e identifica i candidati con probe HTTP; la discovery non attraversa VLAN o isolamento client Wi-Fi. TP-Link Kasa/Tapo, Nanoleaf e Yeelight **non** sono implementati né rilevati automaticamente.
- **Supporto Marchi Nativo**:
  - **Shelly (Gen1, Gen2, Gen3)**: Controllo via protocollo CoAP o RPC locale su porta 80.
  - **Philips Hue Bridge**: Rilevamento bridge locale via SSDP e associazione con pressione del pulsante fisico.
  - **WLED, Tasmota, Sonoff LAN**: controllo locale via HTTP.
  - **Tuya Local**: Accoppiamento diretto basato sulle chiavi locali per prese, termostati e interruttori Smart Life.
- **Associazione guidata**: quando la discovery identifica un dispositivo supportato, la procedura può proporre l'associazione e la creazione delle entità disponibili. Verifica sempre le capacità rilevate e assegna il dispositivo alla stanza corretta.

---

## 29. Lista della Spesa Familiare Condivisa

Una lista della spesa intelligente pensata per tutta la famiglia:

- **Sincronizzazione Real-Time**: Qualsiasi aggiunta o spunta viene sincronizzata istantaneamente su tutti gli smartphone e tablet dei componenti della famiglia tramite WebSocket.
- **Raggruppamento Intelligente per Reparto**: Gli articoli vengono categorizzati automaticamente (es. Ortofrutta, Latticini, Forno, Bevande, Cura della casa) per facilitare gli acquisti al supermercato.
- **Integrazione con Assistente Vocale**: l'aggiunta tramite voce è disponibile solo se hai configurato un client/satellite vocale funzionante e autorizzato.
- **Archiviazione rapida**: con *Pulisci completati* rimuovi gli articoli acquistati mantenendo ordinata la lista.
- **Modalità in negozio**: attiva *Modalità spesa* per concentrarti sugli articoli ancora da acquistare. Spunta ogni prodotto quando lo trovi; il progresso mostra quanti articoli restano. Gli articoli già acquistati sono raccolti in un'area separata e possono essere ripristinati. In questa modalità i nomi dei supermercati restano informativi e non filtrano la lista.
- **Selezione multipla**: seleziona più articoli per eliminarli, assegnare un supermercato o rimuovere l'assegnazione; puoi anche spostarli in alto, in basso o di una posizione. L'ordine e le assegnazioni vengono salvati.
- **Stampa completa**: *Stampa lista* include tutti gli articoli, acquistati e da acquistare, anche quando la schermata usa filtri o la modalità in negozio. Dopo la stampa, filtri e modalità della schermata restano invariati.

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

La Dispensa permette di registrare prodotti alimentari, quantità, unità, soglie di scorta e date di scadenza. Le viste di riepilogo e il ricettario usano le informazioni inserite: aggiorna le quantità quando consumi o acquisti prodotti per mantenere attendibili i suggerimenti. L'inventario e il ricettario sono paginati: puoi scegliere 10, 25 o 100 elementi per pagina; ricerca e filtri supportati vengono applicati lato server e il totale riflette tutti i risultati corrispondenti. La griglia ricette si adatta agli schermi stretti con una sola colonna.

#### Importazione rapida di ricette in formato JSON

Nella scheda **Ricettario** premi **Importa JSON**. Puoi selezionare un file JSON, incollare direttamente il contenuto oppure scaricare il template pronto da compilare. Domus valida l'intero documento e mostra l'elenco delle ricette riconosciute; il pulsante di importazione resta disabilitato finché esiste anche un solo errore. La conferma salva le ricette una alla volta tramite l'API del ricettario. Se la connessione si interrompe durante l'operazione, Domus segnala quante ricette sono state salvate e su quale si è fermata, senza dichiarare riuscita l'importazione completa.

Il formato è versionato e rigoroso:
- **format** deve essere **domus.recipe-import** e **version** deve essere il numero **1**.
- **recipes** è un array da 1 a 50 ricette. Ogni ricetta richiede **title**, **category**, **portions_base**, **prep_time_minutes**, **cook_time_minutes** e almeno un **ingredient**.
- Le categorie ammesse sono **first_course**, **main_course**, **side_dish**, **single_dish**, **breakfast**, **dessert** e **snack**.
- Ogni ingrediente richiede **name**, **quantity** numerica positiva e **unit**. Le unità ammesse sono **g**, **kg**, **pz**, **ml**, **l** e **pack**. **is_optional** è facoltativo e, se omesso, vale **false**.
- **steps** è facoltativo; se presente contiene oggetti con **text** e **time_minutes** (facoltativo, predefinito a zero). I passaggi vengono convertiti nel formato interno **instructions** già utilizzato dal ricettario.
- **description** è facoltativa. Il file è limitato a 1 MB. I campi sconosciuti sono rifiutati per evitare importazioni ambigue.
- Non inserire ID, **pantry_item_id**, **recipe_id**, timestamp o quantità di magazzino: sono dati specifici della singola installazione e non fanno parte del formato portabile.

I titoli vengono confrontati senza distinzione tra maiuscole/minuscole e spazi esterni: se una ricetta esiste già nel ricettario o compare due volte nel file, l'intero documento viene bloccato prima del salvataggio. Correggi il JSON e ripeti la validazione.

**Template e schema:** [template JSON scaricabile](../web/public/templates/recipe-import.template.json), [esempio JSON](examples/recipe-import.example.json) e [JSON Schema v1](schemas/recipe-import-v1.schema.json). Il validatore nell'interfaccia applica gli stessi vincoli essenziali dello schema.

### Terapie familiari e assunzioni programmate

La pianificazione delle terapie è distinta dall'inventario delle confezioni. Un amministratore o un operatore autorizzato può creare una terapia associando un medicinale a un membro della famiglia. La scheda richiede destinatario, dose descrittiva, almeno un orario, data iniziale e data finale; consente di aggiungere istruzioni e di scegliere se notificare la famiglia. Gli orari sono configurabili fino al limite previsto dall'interfaccia.

Il destinatario assegnato può visualizzare le proprie assunzioni programmate e registrare **Assunto** oppure **Non assunto**. La risposta viene collegata all'utente autenticato e alla singola assunzione; un'assunzione già risolta non può essere confermata una seconda volta.

**Importante:** registrare l'esito della terapia non decrementa automaticamente le scorte del farmaco. Il consumo della confezione è un'azione separata nell'armadietto. La dose della terapia è attualmente un testo descrittivo, non una quantità strutturata che possa essere convertita in sicurezza nell'unità dell'inventario. Non fare affidamento sul registro delle assunzioni come saldo automatico delle confezioni.

Queste funzioni sono promemoria organizzativi. Verifica sempre principio attivo, dosaggio, confezione, prescrizione e indicazioni del professionista sanitario. Domus non stabilisce dosi, non prescrive terapie e non sostituisce il foglietto illustrativo.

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

Puoi cercare le transazioni per testo e filtrare per categoria. Le registrazioni possono essere modificate o eliminate dalla tabella. L'elenco delle spese è paginato: scegli 10, 25 o 100 righe per pagina. La ricerca e i filtri rimangono applicati mentre navighi tra le pagine; il totale indica tutte le spese corrispondenti.

### Budget e riepiloghi

- **Budget mensile**: imposta un limite di spesa per il mese e consulta l'avanzamento nei KPI. Il sistema presenta un avviso quando la soglia configurata viene superata.
- **Indicatori**: il riepilogo mostra totale speso, confronto con il periodo precedente, budget, media giornaliera e rapporto tra spese fisse e variabili.
- **Categorie**: il grafico ad anello mostra la ripartizione delle spese per categoria; il grafico di tendenza visualizza l'andamento degli ultimi dodici mesi quando sono disponibili dati.
- **Suggerimenti**: le indicazioni di risparmio sono generate dai dati registrati e dalle informazioni presenti in Domus. Verifica sempre le registrazioni e le condizioni sottostanti prima di prendere decisioni.

### Qualità e riservatezza dei dati

Inserisci gli importi nella valuta prevista dall'istanza e controlla periodicamente le registrazioni. L'eventuale scadenza di un contratto è un promemoria: non equivale a una disdetta o a una rinegoziazione automatica. Le analisi dipendono dalla completezza dei dati e non costituiscono consulenza finanziaria, fiscale o contrattuale.

## 36. Impianti, manutenzioni e archivio manuali

La sezione **Impianti e manutenzioni** permette di conservare una scheda dei prodotti e degli impianti domestici, pianificare interventi e collegare promemoria ad altre funzioni. La voce separata **Manuali elettrodomestici** apre direttamente l'archivio documenti.

### Registrare un impianto o un prodotto

Apri **Impianti e manutenzioni → Nuovo impianto** e inserisci almeno il nome. Quando disponibili, aggiungi categoria, marca, modello, matricola, posizione, installatore, data di installazione, data di acquisto, fine garanzia, durata utile stimata e note. I riferimenti a un'area o a un dispositivo Domus sono facoltativi. Registra la data di acquisto per rendere immediatamente riconoscibile il riferimento temporale del prodotto.

### Pianificare un intervento

Apri **Pianifica intervento** e seleziona l'impianto, se noto. Inserisci titolo, tipo di intervento, scadenza, appuntamento, ricorrenza, fornitore e costo previsto. Le opzioni di collegamento possono creare:
- una **Faccenda** per l'attività da svolgere;
- un **appuntamento** nel calendario;
- una voce nella **Lista Spesa** per il materiale da acquistare.

I collegamenti sono operazioni esplicite: la registrazione dell'intervento non significa che un tecnico sia stato prenotato o che un prodotto sia stato acquistato. Controlla l'esito di ciascun collegamento dopo il salvataggio. Gli interventi possono essere completati dalla relativa scheda; non cancellare la registrazione se vuoi conservare lo storico.

Il sistema pianifica promemoria ai traguardi di 30, 7 e 1 giorno prima della scadenza. La consegna push dipende dalle preferenze del membro, dalle autorizzazioni sul dispositivo e dalla configurazione Web Push del server. I promemoria non sostituiscono le scadenze o gli obblighi indicati dal produttore o dal tecnico.

### Archiviare manuali e documenti

Da **Manuali elettrodomestici** o dalla scheda di un impianto, premi **Aggiungi documento**:
1. scegli il titolo e la categoria;
2. seleziona il prodotto a cui associare il file e, facoltativamente, l'intervento;
3. carica un PDF dal dispositivo oppure passa alla modalità di importazione tramite URL;
4. verifica che il documento compaia nell'archivio e che possa essere scaricato.

L'importazione da URL richiede un indirizzo **HTTPS pubblico** che restituisca un PDF verificabile. Gli host locali e gli indirizzi IP privati non sono ammessi: non è un metodo per caricare file da NAS o dispositivi della rete domestica. Domus applica limiti di rete, timeout e verifiche del contenuto; non inserire URL che contengano credenziali o token. Il link originale viene conservato come provenienza con la rimozione dei parametri sensibili riconosciuti, ma la disponibilità futura del server remoto non è garantita.

I documenti sono conservati nel database e, quando la cifratura documentale è configurata, i contenuti vengono cifrati a riposo. La compressione viene conservata solo se riduce davvero la dimensione; i file già compressi non vengono gonfiati artificialmente. L'elenco documenti espone metadati senza caricare ogni volta l'intero contenuto. Usa ricerca e filtri per ritrovare rapidamente marca, modello, titolo o categoria. Le azioni di modifica e gestione richiedono i permessi appropriati; l'importazione e la cancellazione sono operazioni amministrative.

## 37. Terapie e registrazione delle assunzioni

Le terapie sono gestite dall'area **Armadietto Farmaci** e non sono la stessa cosa dell'inventario. Un amministratore o operatore autorizzato può aprire il pianificatore, scegliere un farmaco e assegnarlo a un membro della famiglia.

### Creare una terapia

1. Apri l'armadietto e scegli **Pianifica terapia**.
2. Seleziona il medicinale e il familiare destinatario.
3. Inserisci la dose descrittiva e le istruzioni necessarie.
4. Imposta uno o più orari (fino al limite previsto dal modulo), la data iniziale e la data finale.
5. Scegli se notificare la famiglia e salva.

La data finale è obbligatoria. La terapia è separata dalle singole confezioni: una terapia può riferirsi al medicinale anche quando l'inventario è costituito da più confezioni.

### Confermare una dose

Il membro assegnato vede le azioni **Assunto** e **Non assunto** per le proprie assunzioni. La registrazione memorizza l'esito, l'utente che ha risposto e l'istante di gestione. Le azioni non sono mostrate ai membri non assegnati. Una dose già risolta non deve essere confermata nuovamente.

**Aggiornamento delle scorte:** ogni terapia deve avere, oltre alla descrizione leggibile, una quantità numerica positiva e un'unità che corrisponde all'unità della confezione selezionata. Quando il membro assegnato sceglie **Assunto**, Domus registra l'esito e decrementa la scorta nella stessa transazione SQLite. Le richieste duplicate sono rifiutate e non scalano nuovamente il magazzino. Se la quantità disponibile è insufficiente, l'assunzione resta pendente e la scorta non cambia. **Non assunto** registra l'esito senza decrementare la confezione.

I piani creati prima dell'introduzione della dose numerica sono indicati come incompleti: il pulsante **Assunto** resta disabilitato finché un amministratore o un operatore non modifica il piano e inserisce quantità e unità corrette. Se l'unità del piano non corrisponde più a quella della confezione, la conferma viene rifiutata. Non usare quantità approssimative o conversioni implicite tra compresse, millilitri, gocce e confezioni: la quantità deve essere espressa esattamente nell'unità dell'inventario.

Le notifiche dipendono da Web Push, dai permessi concessi dal dispositivo e dalle impostazioni di notifica della terapia. I dati registrati aiutano a ricordare e tracciare le attività; non costituiscono indicazioni mediche.

## 38. Assegnazione e rotazione delle faccende

In **Faccende** puoi alternare vista elenco e calendario, navigare tra giorno, settimana e mese e tornare rapidamente a oggi. Nell'elenco sono disponibili i filtri rapidi **Oggi**, **Scadute** e **In arrivo (7 giorni)**, oltre ai filtri di stato ordinari. **Oggi** considera la giornata nel fuso orario locale; **In arrivo** mostra le attività pendenti dalla mezzanotte del giorno successivo fino ai sette giorni successivi. Crea una faccenda indicando titolo, descrizione, area, assegnatario, priorità, scadenza e ricorrenza. Puoi completarla, modificarla o eliminarla.

La rotazione dell'assegnazione è un'azione manuale disponibile sulla faccenda. Domus sceglie tra i membri familiari attivi e idonei considerando il carico delle faccende aperte, il peso della priorità e lo stato di ritardo; in caso di parità usa i criteri di assegnazione più datata e un identificativo stabile. Gli account disabilitati, gli ospiti e gli ospiti scaduti sono esclusi. La funzione non gira automaticamente ogni volta che una faccenda viene creata: l'utente decide quando ruotare l'assegnatario.

Nella vista calendario, la modalità settimana usa un selettore giornaliero su schermi piccoli per evitare sette colonne troppo strette: tocca il giorno desiderato per visualizzarne le faccende. Su desktop la matrice settimanale resta interamente visibile.

Il collegamento a Google Calendar richiede l'autorizzazione e la configurazione del provider. Non confondere una faccenda con un evento già confermato da un servizio di calendario esterno.

## 39. Suggerimenti per la pianificazione dei pasti

In **Dispensa & Ricettario** il pulsante **Pianifica i pasti** propone un orizzonte selezionabile di **3, 7 o 14 giorni**. Il numero di persone può essere impostato prima della richiesta (da 1 a 20). Il motore considera ricette, ingredienti disponibili, piani già presenti e prodotti prossimi alla scadenza. Nella modale di pianificazione la ricerca ricette è lazy: l'apertura non carica il catalogo. Digita almeno due caratteri; dopo circa 250 ms senza ulteriori input il server restituisce al massimo dieci risultati. Una ricetta preselezionata viene recuperata per ID se non è già disponibile nella pagina corrente.

Ogni proposta mostra:
- giorno e tipo di pasto;
- disponibilità percentuale degli ingredienti;
- ingredienti mancanti e relative quantità;
- ingredienti che conviene utilizzare a breve.

La lista della spesa suggerita consolida le quantità mancanti. Serve come promemoria: verifica gli articoli e le quantità prima di aggiungerli alla spesa.

Il calcolo dei suggerimenti è **non distruttivo**: non crea piani e non modifica la dispensa. Premi **Aggiungi al calendario** per confermare uno slot. La quantità delle scorte viene aggiornata solo quando registri il consumo del pasto. Aprendo il dettaglio di un pasto, le quantità degli ingredienti sono adattate al numero di persone pianificato rispetto alle porzioni base della ricetta. Quando scegli di registrare il consumo, una finestra di conferma riepiloga pasto, data, commensali e quantità di ciascun ingrediente che verranno scalate: controlla il riepilogo e conferma esplicitamente. Se il caricamento della ricetta collegata fallisce, puoi riprovare; la conferma resta disabilitata finché il dettaglio non è disponibile. Un pasto personalizzato senza ricetta collegata può essere registrato senza scalare ingredienti. Se la dispensa non è aggiornata, anche la disponibilità proposta può essere imprecisa.

## 40. Importazione tariffe energetiche e previsioni solari

La vista **Energia & Solare** raccoglie andamento dei consumi, tariffe, carichi flessibili, componenti fotovoltaiche e wallbox quando sono configurati i relativi dispositivi e dati.

### Importare una curva tariffaria

Se disponibile il riquadro di importazione amministrativa:
1. inserisci un'etichetta che identifichi la fonte;
2. incolla la curva JSON prevista dal modulo, composta da 24 valori orari completi per la data;
3. controlla unità, data, intervalli e valori;
4. invia e verifica il risultato.

Il campo fonte conserva il testo dichiarato dall'utente: Domus non certifica che i dati provengano davvero dal fornitore indicato. La struttura accettata è una curva giornaliera `DailyTariffSchedule`: `date` in formato `YYYY-MM-DD`, `market` (per esempio `PUN_ITALY`, `NORD_POOL`, `OCTOPUS_AGILE` o `CUSTOM_SLOTS`), `currency: "EUR"`, `source`, `is_estimate: false` e `hourly_prices` con esattamente 24 elementi. Ogni elemento deve avere un `hour` univoco da 0 a 23 e un `price_per_kwh` numerico finito. Il server ricalcola media, minimo, massimo e ore più economiche; i campi derivati non devono essere calcolati a mano.

Esempio **solo dimostrativo**: i prezzi qui sotto sono tutti fittizi e non devono essere importati come quotazioni reali.

```json
{
  "date": "2026-12-12",
  "market": "PUN_ITALY",
  "currency": "EUR",
  "source": "esempio-locale-da-sostituire",
  "is_estimate": false,
  "hourly_prices": [
    {"hour": 0, "price_per_kwh": 0.12},
    {"hour": 1, "price_per_kwh": 0.12},
    {"hour": 2, "price_per_kwh": 0.12},
    {"hour": 3, "price_per_kwh": 0.12},
    {"hour": 4, "price_per_kwh": 0.12},
    {"hour": 5, "price_per_kwh": 0.12},
    {"hour": 6, "price_per_kwh": 0.12},
    {"hour": 7, "price_per_kwh": 0.12},
    {"hour": 8, "price_per_kwh": 0.12},
    {"hour": 9, "price_per_kwh": 0.12},
    {"hour": 10, "price_per_kwh": 0.12},
    {"hour": 11, "price_per_kwh": 0.12},
    {"hour": 12, "price_per_kwh": 0.12},
    {"hour": 13, "price_per_kwh": 0.12},
    {"hour": 14, "price_per_kwh": 0.12},
    {"hour": 15, "price_per_kwh": 0.12},
    {"hour": 16, "price_per_kwh": 0.12},
    {"hour": 17, "price_per_kwh": 0.12},
    {"hour": 18, "price_per_kwh": 0.12},
    {"hour": 19, "price_per_kwh": 0.12},
    {"hour": 20, "price_per_kwh": 0.12},
    {"hour": 21, "price_per_kwh": 0.12},
    {"hour": 22, "price_per_kwh": 0.12},
    {"hour": 23, "price_per_kwh": 0.12}
  ]
}
```

Non importare una curva incompleta o costruita a partire da valori stimati spacciandoli per prezzi reali. Il campo `is_estimate` deve essere `false` per l'import; ciò non prova l'autenticità della fonte. Le curve sintetiche restano visualizzazioni di stima e non sono fonti verificate per l'attuazione automatica.

Per usare le funzioni solari configura le coordinate della casa e i dati dell'impianto fotovoltaico dove richiesto. Per stimare il costo di un carico flessibile occorre anche la potenza media del carico. Controlla sempre la fonte dei prezzi, l'intervallo e l'entità associata prima di abilitare un programma automatico.

## 41. Simulazione degli scenari di automazione

Le automazioni combinano trigger, condizioni e azioni. Il designer visuale aiuta a leggere e comporre i flussi; il pannello Dry-Run permette di cambiare alcuni ingressi simulati e osservare il percorso delle condizioni.

Sono presenti due livelli di verifica da non confondere:

- **Collaudo del canvas:** simula i preset e i valori mostrati nel designer, per comprendere la sequenza logica.
- **Simulazione scenario lato server:** l'endpoint di scenario accetta eventi sintetici, orario di valutazione e fuso orario IANA. Valuta i trigger configurati e restituisce tracce, condizioni e azioni che sarebbero candidate.

La simulazione server-side non invia comandi ai dispositivi, non modifica lo stato delle entità e non salva un'esecuzione reale. Un risultato positivo indica che lo scenario fornito soddisfa la logica configurata, non che il dispositivo reale risponderà. Prima di abilitare una regola controlla entità bersaglio, permessi, orari, fuso, condizioni e conseguenze delle azioni.

## 42. Domus Intelligence

**Domus Intelligence** è una vista di correlazione e consultazione, non un motore autonomo di controllo. Mostra gli insight rilevati, la categoria, la gravità, la confidenza, il contesto, gli eventi correlati, i tempi e una spiegazione testuale. È possibile aggiornare l'elenco manualmente.

Il correlatore considera finestre temporali limitate (15 minuti per associare evidenze) e gli insight esposti scadono dopo 24 ore. L'evidenza è mantenuta in memoria: gli insight non sono uno storico durevole e possono scomparire al riavvio del server. La schermata è di sola lettura e non esegue azioni automatiche; la confidenza è un indicatore del correlatore, non una probabilità clinica o una certezza causale.

Per indagare un elemento, usa gli identificativi e i tipi di evento correlati per aprire il Registro Eventi o la sezione del dominio interessato. Verifica sempre gli eventi originali prima di intervenire.

## 43. Uso da smartphone e scorciatoie

Domus è una PWA responsive e può essere aggiunta alla schermata Home del telefono. In modalità mobile la barra inferiore offre cinque destinazioni rapide: Dashboard, Armadietto Farmaci, Faccende, Lista Spesa e Menu. Le altre funzioni — inclusi Dispositivi, Manuali, Energia e Impostazioni — sono nel menu laterale.

Suggerimenti per l'uso rapido:
- usa la Lista Spesa direttamente dalla barra inferiore mentre fai acquisti;
- usa **Aggiungi** nella barra superiore, o nel menu compatto su smartphone, per creare un acquisto, una faccenda, un farmaco o una manutenzione senza cambiare sezione;
- apri la **Ricerca globale** dalla barra superiore o premi **Ctrl+K** (su Mac **⌘K**) per trovare dispositivi, ricette, farmaci, faccende e manuali; digita almeno due caratteri e seleziona un risultato per aprire la relativa sezione;
- registra una confezione in modalità rapida e apri i campi avanzati solo quando servono;
- assegna una faccenda e imposta la scadenza nel momento in cui la crei; usa i filtri **Oggi**, **Scadute** e **In arrivo** per ridurre l'elenco;
- registra data d'acquisto e manuale quando aggiungi un nuovo elettrodomestico, così saranno disponibili durante la manutenzione;
- dal centro notifiche usa **Apri sezione** quando la notifica è collegata a una risorsa. Le azioni della notifica mostrano lo stato di esecuzione e non devono essere premute ripetutamente.

I pulsanti sono dimensionati per il tocco e la barra inferiore tiene conto delle safe-area del dispositivo. Per schermi piccoli, la griglia ricette usa una colonna e le azioni delle schede vengono impilate; anche il pannello dei pasti suggeriti può essere compresso, espanso o chiuso. Ruota il telefono se un grafico o una tabella richiede più larghezza; non è necessario usare la modalità desktop per le operazioni quotidiane.

---

## 44. Paginazione e raccolte numerose

Per evitare di caricare migliaia di record quando si apre una sezione, Domus usa pagine limitate nelle viste **Ricettario, Dispensa, Farmaci, Spese, Faccende e Audit**. Il controllo in fondo all'elenco permette di scegliere **10, 25 o 100** elementi per pagina, spostarsi tra le pagine e consultare il totale dei risultati.

La paginazione si applica dopo i filtri: il conteggio rappresenta tutti i record corrispondenti a ricerca e filtri, non solo quelli visibili. Quando cambi filtro, la vista riparte dalla prima pagina; quando cambi pagina o dimensione, i filtri correnti vengono mantenuti.

### Dettagli per sezione

- **Ricettario e Dispensa:** ricerca testuale, categoria e filtri disponibili vengono inviati al server; anche la verifica delle ricette cucinabili viene richiesta per gli ID della pagina visibile. La modale di pianificazione pasti cerca le ricette in modo separato, con almeno due caratteri e massimo dieci risultati.
- **Farmaci:** il numero di righe visibili è indipendente dai riepiloghi e dagli avvisi. Sono disponibili filtri per posizione, testo e stati come scaduto, in scadenza, catena del freddo e scorta bassa.
- **Spese:** ricerca testuale e filtri temporali/categoria restano applicati durante la navigazione.
- **Faccende:** la paginazione riguarda la vista elenco; calendario e navigazione giorno/settimana/mese sono separati.
- **Audit:** la vista è riservata agli amministratori e mostra pagine di eventi con totale complessivo.

### Contratto API

Le richieste REST usano page (predefinito 1) e page_size (predefinito 25, valori ammessi 10, 25, 100). Se nessuno dei due parametri è presente, Domus mantiene il formato legacy per la compatibilità con i client esistenti. Se viene richiesta la modalità paginata, le risorse standard restituiscono items, total, page, page_size e total_pages; l'audit usa entries al posto di items. Un parametro non valido restituisce HTTP 400 con codice INVALID_PAGINATION.

La Lista della Spesa condivisa non fa parte di questo gruppo di elenchi paginati. Per percorsi, filtri ed esempi di risposta consulta [PAGINATION.md](PAGINATION.md).

---

## 45. Programmazione settimanale del clima

Apri **Programmazioni** per gestire i profili settimanali dei termostati. Nella scheda del programmatore seleziona il profilo e il termostato da controllare. Domus mostra un avviso quando l'entità selezionata non espone un setpoint programmabile.

Per ogni giorno puoi aggiungere più fasce indicando ora iniziale, ora finale e temperatura obiettivo. Dopo aver modificato il profilo premi **Salva programmazione**. Le azioni rapide **Copia lunedì ai giorni lavorativi** e **Copia sabato a domenica** aiutano a riutilizzare fasce ricorrenti; controlla sempre i giorni di destinazione prima di salvare.

Su desktop la matrice mostra tutti e sette i giorni. Su smartphone compare un selettore con i giorni e il numero di fasce presenti: scegli un giorno per modificare soltanto la relativa riga. I dati degli altri giorni restano nel profilo e non vengono cancellati quando cambi selezione.

La vista Programmazioni contiene anche la sezione del calendario/eventi sincronizzati. La modifica di una fascia non conferma che il termostato abbia eseguito il comando: verifica la compatibilità del dispositivo, il salvataggio del profilo e lo stato reale dell'entità.

## 46. Ricerca globale, aggiunta rapida e notifiche azionabili

La barra superiore mette a disposizione due strumenti globali, disponibili senza dover prima tornare alla Dashboard.

### Aggiunta rapida

Premi **Aggiungi** per aprire una modale unica con quattro tipi di record:
- **Spesa:** nome e quantità facoltativa; l'articolo viene inserito nella lista condivisa.
- **Faccenda:** titolo, descrizione e scadenza facoltativa; viene creata come attività pendente, con priorità media e senza ricorrenza.
- **Farmaco:** nome, scadenza della confezione, quantità e unità. È una registrazione rapida: completa in seguito ingredienti attivi, lotto, posizione, PAO, catena del freddo e altri dati dalla sezione Armadietto Farmaci.
- **Manutenzione:** titolo, descrizione e scadenza facoltativa; viene creato un intervento pianificato. Collega in seguito l'impianto, la faccenda, l'appuntamento o il materiale da acquistare dalla sezione Impianti e manutenzioni.

Dopo il salvataggio, la sezione già aperta aggiorna il proprio elenco senza richiedere un cambio di pagina. L'azione rapida rispetta i permessi: in caso di rifiuto del server mostra un errore e non segnala la creazione come riuscita.

### Ricerca globale

Premi il pulsante **Cerca** nella barra superiore oppure **Ctrl+K** (su macOS **⌘K**). Digita almeno due caratteri. La ricerca raggruppa i risultati per **Dispositivi**, **Ricette**, **Farmaci**, **Faccende** e **Manuali**; per i manuali usa titolo e nome del file, senza scaricare il PDF. Seleziona un risultato per aprire la sezione corrispondente. I risultati restano soggetti ai permessi e alla disponibilità delle API delle rispettive sezioni.

### Notifiche azionabili

Il centro notifiche può mostrare il comando **Apri sezione** quando il mittente ha associato un percorso Domus alla notifica. Il collegamento è limitato alle rotte interne dell'applicazione. Le azioni mostrano uno stato di elaborazione e vengono disabilitate durante la richiesta per evitare invii ripetuti. Una notifica senza percorso associato continua a mostrare soltanto il messaggio e le eventuali azioni.

---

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
| **Telecamere & NVR** | `GET /api/v1/cameras` · `GET /api/v1/cameras/nvr/status` · `POST /api/v1/cameras/{id}/nvr/start` · `POST /api/v1/cameras/{id}/nvr/stop` · `POST /api/v1/cameras/{id}/webrtc` · `GET /api/v1/cameras/events` |
| **Firmware & Flasher** | `GET /api/v1/ota/devices` · `GET /api/v1/ota/flasher/catalog` · `POST /api/v1/ota/flasher/provision` |
| **Alta Disponibilità** | `GET /api/v1/system/failover/status` · `POST /api/v1/system/failover/promote` |
| **Assistente Vocale** | `POST /api/v1/assistant/chat` · `GET /api/v1/assistant/satellites` · `POST /api/v1/assistant/satellites` |
| **Centrale Allarme** | `GET /api/v1/alarm` · `POST /api/v1/alarm/arm` · `POST /api/v1/alarm/disarm` · `PUT /api/v1/alarm/config` |
| **Lista della Spesa** | `GET /api/v1/shopping` · `POST /api/v1/shopping` · `POST /api/v1/shopping/{id}/toggle` · `PUT /api/v1/shopping/{id}` · `POST /api/v1/shopping/reorder` · `DELETE /api/v1/shopping/{id}` · `POST /api/v1/shopping/clear-completed` |
| **Dispensa & Ricettario** | `GET /api/v1/pantry/items` · `GET /api/v1/recipes` |
| **Farmaci** | `GET /api/v1/medicines` |
| **Spese Casa** | `GET /api/v1/finance/expenses` |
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

La Lista della Spesa include una modalità dedicata all’acquisto in negozio, con articoli ancora da comprare ben visibili e spunta rapida degli articoli acquistati. La selezione multipla consente di eliminare prodotti, assegnare o rimuovere in blocco il supermercato e spostare gli articoli in cima, in fondo o di una posizione; l’ordinamento è persistente e condiviso. Il comando **Stampa lista** prepara una versione essenziale su carta, includendo tutti gli articoli e i relativi supermercati.

Gli endpoint di Dispensa, Ricettario, Farmaci, Spese, Faccende e Audit supportano la paginazione con `page` e `page_size` quando è richiesta la nuova risposta paginata. I valori ammessi per `page_size` sono 10, 25 e 100. Quando entrambi i parametri sono omessi, le risposte legacy restano disponibili. La Lista della Spesa non usa questo contratto.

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

*Domus v1.2.0 — Manuale aggiornato il 1 gennaio 2027 · Licenza MIT*
