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

## Test e lingue

La copertura aggiunta comprende:

- test del simulatore per jitter stabile, retry, checkpoint, non duplicazione giornaliera, giorni e modalità disattivata;
- test di validazione per comandi/domìni non consentiti;
- test SQLite per ripristino di orario, giorni, jitter e checkpoint, aggiornamento, cancellazione e rifiuto di dati non validi;
- test HTTP per CRUD, validazione dell'orario, ID server-side e contratto `typical_time`;
- test Vue per caricamento, creazione, cancellazione ed errori delle routine;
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
