# Domus 🏠

> Hub domotico self-hosted, local-first e orientato alla privacy, progettato per Raspberry Pi 4.

**Leggi questo README in:** [English](README.md) · **Italiano** · [Français](README.fr.md) · [Español](README.es.md) · [Deutsch](README.de.md) · [Русский](README.ru.md)

Domus riunisce automazioni, dispositivi, consumi, attività familiari e strumenti per la gestione della casa. Il nucleo funziona nella rete locale; i servizi cloud sono opzionali e richiedono una configurazione esplicita.

## Funzionalità principali

- Automazioni locali con trigger, condizioni, azioni, scene e simulazione non distruttiva.
- Dispositivi e integrazioni tramite MQTT, Zigbee2MQTT, ESPHome, discovery LAN e adapter compatibili.
- Energia e clima con cronologia, tariffe, carichi flessibili e analisi delle stanze; le stime sono distinte dai dati verificati.
- Gestione familiare con ruoli, inviti, faccende, manutenzioni, notifiche e registro di audit.
- Dispensa e ricettario con importazione JSON, pianificazione pasti, ingredienti mancanti e lista della spesa.
- Armadietto farmaci e terapie con scadenze e registrazione organizzativa delle assunzioni.
- Paginazione lato server per ricette, dispensa, medicinali, spese, faccende e audit: 10, 25 o 100 elementi per pagina.
- Interfaccia responsive in italiano, inglese, francese, spagnolo, tedesco e russo.

Le funzioni che richiedono hardware, provider, credenziali o modelli AI sono disponibili solo dopo la relativa configurazione. Consulta i limiti delle singole funzioni prima di affidare a Domus un'attuazione automatica.

## Installazione rapida

Linux / Raspberry Pi OS:

    git clone https://github.com/domus-hub/domus.git
    cd domus
    sudo ./deployments/scripts/install.sh

Docker Compose:

    docker compose -f deployments/docker/docker-compose.yml up -d --build

Apri http://localhost:8080. Per lo sviluppo locale servono Go 1.23+ e Node.js 20+: avvia make run per il backend e, in web, npm install e npm run dev per il frontend.

## Configurazione e precedenza delle sorgenti

Domus compone la configurazione in questo ordine, dal valore meno prioritario al più prioritario:

1. valori predefiniti incorporati;
2. chiavi presenti nel file TOML indicato con `-config`;
3. variabili d'ambiente riconosciute con prefisso `DOMUS_*`.

Una variabile d'ambiente non vuota prevale quindi sulla corrispondente chiave TOML. Se non è impostata (o è vuota), resta valido il valore proveniente dal TOML o, in sua assenza, il valore predefinito. Dopo la composizione, Domus applica la stessa validazione semantica all'intera configurazione, indipendentemente dalla sorgente: un valore non valido impedisce l'avvio e non viene ignorato.

Le durate usano la sintassi Go, ad esempio `168h` (7 giorni) o `720h` (30 giorni). `auth.session_ttl` non può superare 720 ore: ad esempio `DOMUS_AUTH_SESSION_TTL=4320h` viene rifiutata anche se il TOML contiene un valore valido. Le variabili possono essere fornite tramite il file d'ambiente caricato da systemd (ad esempio `/etc/domus/domus.env`) oppure dall'ambiente del processo.

All'avvio, il log strutturato riporta `config_toml_loaded`, `config_source_precedence` e i nomi delle variabili `DOMUS_*` effettivamente applicate in `config_env_overrides`. Per sicurezza vengono registrati solo i nomi, mai i valori: token e credenziali non vengono esposti.

## Raccolte numerose e pianificazione dei pasti

Ricettario, Dispensa, Farmaci, Spese, Faccende e Audit caricano pagine limitate. Puoi scegliere 10, 25 o 100 righe; ricerca e filtri supportati vengono applicati lato server. Il pianificatore non carica l'intero ricettario all'apertura: cerca dopo almeno due caratteri, attende 250 ms dall'ultima digitazione e mostra al massimo dieci risultati. Su smartphone la griglia ricette passa a una colonna e i pulsanti delle schede vengono impilati.

## Lingue e documentazione

L'interfaccia web supporta sei lingue: italiano, inglese, francese, spagnolo, tedesco e russo. La preferenza viene salvata nel browser.

- [README in inglese](README.md) · [francese](README.fr.md) · [spagnolo](README.es.md) · [tedesco](README.de.md) · [russo](README.ru.md)
- [Guida rapida italiana](docs/QUICK-START.md) · [inglese](docs/QUICK-START.en.md) · [francese](docs/QUICK-START.fr.md) · [spagnolo](docs/QUICK-START.es.md) · [tedesco](docs/QUICK-START.de.md) · [russo](docs/QUICK-START.ru.md)
- [Indice documentazione](docs/README.md)
- [Manuale utente completo](docs/USER-MANUAL.md)
- [Contratto API della paginazione](docs/PAGINATION.md)
- [Schema JSON ricette](docs/schemas/recipe-import-v1.schema.json)
- [API interattive](http://localhost:8080/docs)

La guida rapida è disponibile in tutte le lingue dell'interfaccia. Il manuale dettagliato e i documenti tecnici mantengono la lingua indicata nel file; la guida in-app e il tour sono localizzati in tutte e sei le lingue.

Licenza MIT. Vedi [CHANGELOG.md](CHANGELOG.md) e [stato affidabilità](docs/operations/phase-0-reliability.md).
