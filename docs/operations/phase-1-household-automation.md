# Fase 1 — Automazione delle routine domestiche

**Stato:** implementazione incrementale sul branch `feat/domus-household-automation-roadmap`.
**Data:** 11 dicembre 2026.

Questa fase collega i moduli Domus già esistenti, evitando di introdurre un secondo motore per faccende, calendario, lista della spesa o notifiche.

## Modalità Vacanza: routine persistenti e controllate

Le routine sono salvate nella tabella SQLite `vacation_actions`. Il simulatore ripristina le azioni al boot, viene avviato e fermato insieme al server HTTP e conserva l'ultimo checkpoint dopo l'accettazione del comando.

Caratteristiche implementate:

- Orario `HH:MM` coerente tra interfaccia e API; il backend accetta anche il campo legacy `time_of_day_s`.
- Ripetizione facoltativa per uno o più giorni della settimana. Una lista vuota significa ogni giorno.
- Jitter deterministico per routine e data: il ritardo non cambia a ogni polling e resta stabile per tutta la giornata.
- Retry entro una finestra limitata quando il dispatcher rifiuta il comando; un'azione non viene marcata come eseguita prima dell'accettazione.
- Checkpoint SQLite di giorni, jitter e ultima esecuzione; lettura compatibile con le righe legacy.
- ID generati dal server e API per elencare, creare ed eliminare le routine.
- Comandi limitati a luci, interruttori, coperture e lettori multimediali. Serrature, allarmi, sensori e domini arbitrari sono rifiutati dal backend.

API:
- `GET/POST /api/v1/presence/vacation`
- `GET/POST /api/v1/presence/vacation/actions`
- `DELETE /api/v1/presence/vacation/actions/{id}`

Il dispatcher conferma l'accettazione della richiesta sul canale configurato; ciò non equivale a una verifica fisica dello stato del dispositivo. Per una verifica end-to-end serve un feedback del relativo adapter o un read-back dell'entità.

## Manutenzioni: collegamenti automatici opt-in

Durante la pianificazione di un intervento l'amministratore può selezionare separatamente:

- creare una faccenda familiare tramite il servizio Chores;
- inserire un appuntamento nel calendario Domus;
- aggiungere il materiale/ricambio alla lista della spesa.

Il record manutentivo viene salvato per primo. I tre collegamenti vengono poi richiesti in modo indipendente attraverso gli endpoint già presenti. Un errore parziale non annulla il record né gli altri collegamenti riusciti; la UI segnala quale collegamento va completato e ricarica la scheda.

Le opzioni sono solo stato transitorio del form e non vengono inviate al modello di dominio HomeCare. L'utente deve selezionare esplicitamente ciascuna automazione.

## Armadietto Farmaci: terapie familiari e conferma delle dosi

La confezione registrata nell'inventario resta distinta dal piano terapeutico. Una terapia collega un farmaco a un membro della famiglia e conserva dose, istruzioni, uno o più orari giornalieri, data iniziale e data finale (entrambe incluse). La data finale deve essere scelta esplicitamente; non viene applicata una durata farmacologica predefinita.

Caratteristiche:

- Creazione del piano da una scheda farmaco, con scelta del familiare destinatario.
- Da uno a otto orari giornalieri distinti, normalizzati in ordine cronologico.
- Periodo di validità con controllo delle date e termine esplicito della terapia.
- Storico distinto per ogni occorrenza: in attesa, assunto, non assunto.
- Conferma possibile una sola volta; una seconda richiesta restituisce un conflitto e non sovrascrive l'esito.
- Scheduler al minuto sul fuso `Europe/Rome`. Ogni occorrenza è creata una sola volta; le dosi rimaste in attesa durante un'interruzione restano consultabili nell'app senza inviare notifiche tardive.
- Le conferme rappresentano una dichiarazione dell'utente, non una verifica fisica dell'assunzione.

### Destinatari delle notifiche

Il piano offre due modalità:

1. **Avviso alla famiglia:** l'assegnatario riceve il promemoria azionabile; gli altri membri con notifiche Farmaci abilitate ricevono un messaggio soltanto informativo, senza pulsanti e senza identificativi utilizzabili per confermare la dose.
2. **Solo assegnatario:** il promemoria viene inviato esclusivamente all'assegnatario.

La preferenza Push `medicine_intake_alerts` è configurabile per ogni utente. Il service worker aggiunge i pulsanti nativi solo al payload `medicine_intake_due`. Se il browser non supporta le azioni native, la persona assegnataria trova nella schermata Farmaci le dosi di oggi ancora in attesa e può confermarle da lì.

L'autorizzazione non dipende dal contenuto della notifica: l'API verifica l'utente autenticato, l'assegnatario della terapia e la corrispondenza tra occorrenza e terapia. I profili familiari non amministrativi vedono soltanto i piani assegnati al proprio account; solo amministratori/operatori possono creare, modificare o terminare i piani.

API:
- `GET/POST /api/v1/medicines/therapies`
- `GET/PUT/DELETE /api/v1/medicines/therapies/{id}`
- `GET /api/v1/medicines/therapies/{id}/intakes`
- `POST /api/v1/medicines/therapies/{id}/intakes/{intakeID}/action`

Migrazioni: `000033_medicine_therapies` e `000034_medicine_intake_notifications`.

## Test e lingue

La copertura aggiunta comprende:

- test del simulatore per jitter stabile, retry, checkpoint, non duplicazione giornaliera, giorni e modalità disattivata;
- test di validazione per comandi/domìni non consentiti;
- test SQLite per ripristino di orario, giorni, jitter e checkpoint, aggiornamento, cancellazione e rifiuto di dati non validi;
- test HTTP per CRUD, validazione dell'orario, ID server-side e contratto `typical_time`;
- test Vue per caricamento, creazione, cancellazione ed errori delle routine;
- test per piani terapeutici, persistenza delle occorrenze, idempotenza delle conferme, privacy delle notifiche e autorizzazione esclusiva dell'assegnatario;
- test Vue per link manutentivi opt-in, fallimento parziale e prerequisiti;
- test i18n per le nuove stringhe.

Le nuove stringhe sono state aggiunte nei cataloghi italiano, inglese, francese, spagnolo, tedesco e russo.

## Elementi ancora da completare nella roadmap

Questa consegna non dichiara completate le altre fasi della roadmap. I prossimi incrementi consigliati sono:

1. promemoria manutentivi automatici a 30, 7 e 1 giorno, con deduplicazione per utente/intervento/scadenza e preferenze di famiglia;
2. simulazione What-if completa del motore automazioni, inclusi eventi e trigger temporali;
3. previsioni e tariffe energetiche basate su provider reali prima di abilitare decisioni automatiche;
4. pianificazione familiare e della dispensa più predittiva;
5. verifica hardware reale e progressi media/TTS/NVR solo quando driver e modelli effettivi sono disponibili.

L'esito della CI per il branch deve essere controllato prima di considerare questa consegna validata per il rilascio.
