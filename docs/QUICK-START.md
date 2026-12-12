# Domus — Guida rapida all’uso quotidiano

> **Destinatari:** membri della famiglia e amministratori.  
> **Obiettivo:** trovare rapidamente le procedure più comuni senza dover leggere il manuale completo.  
> **Manuale completo:** [docs/USER-MANUAL.md](USER-MANUAL.md).

Domus riunisce in un unico hub la gestione della casa, dei dispositivi, delle attività familiari e delle informazioni domestiche. La maggior parte delle funzioni principali è locale; notifiche push, provider cloud, dispositivi e servizi esterni richiedono invece la relativa configurazione.

## 1. Orientarsi nell’app

Dopo l’accesso trovi la **Dashboard**, che riassume dispositivi ed entità. Il menu laterale raggruppa le funzioni per area:

| Area | Cosa trovi |
|---|---|
| Panoramica | Dashboard, dashboard personalizzate, mappa dei piani, telecamere |
| Casa e famiglia | Dispensa, lista spesa, farmaci, faccende, manutenzioni, manuali, finanze, famiglia |
| Dispositivi e spazi | Aree, dispositivi, integrazioni, helper, template, rete mesh |
| Automazioni e media | Automazioni, scene, programmazioni, energia, clima, audio multi-room, zone |
| Sistema e sicurezza | Storico, registro eventi, Intelligence, audit, Store, guida, impostazioni |

Su telefono la barra inferiore porta direttamente alle sezioni usate più spesso: **Dashboard, Farmaci, Faccende, Lista Spesa e Menu**. Dispositivi, Impostazioni e tutte le altre sezioni restano nel menu. Quando il menu laterale è aperto, la barra inferiore si nasconde per non sovrapporsi.

## 2. Le operazioni più frequenti

### Aggiungere qualcosa alla lista della spesa

1. Apri **Casa e famiglia → Lista Spesa** (oppure usa il collegamento in basso sul telefono).
2. Scrivi il prodotto, la quantità e, se utile, il supermercato.
3. Conferma l’aggiunta. Gli altri membri autorizzati vedono gli aggiornamenti quando sono connessi.
4. Quando acquisti un prodotto, contrassegnalo come acquistato.
5. Puoi trasferire gli articoli acquistati nella Dispensa; controlla la quantità prima di confermare.

La scansione dello scontrino può aiutare a confrontare le righe lette con la lista. Verifica gli abbinamenti prima di importare: descrizioni e quantità sugli scontrini non sono sempre univoche.

### Creare e completare una faccenda

1. Apri **Faccende** e scegli la vista elenco o calendario.
2. Premi **Nuova faccenda**.
3. Inserisci un titolo; aggiungi una scadenza, una priorità, un assegnatario e una ricorrenza quando servono.
4. Salva. Dalla scheda puoi segnare la faccenda come completata.
5. Se l’assegnazione deve passare a un altro familiare, usa l’azione di rotazione: Domus sceglie un membro idoneo considerando il carico delle attività aperte. Gli account disabilitati e i profili ospite non vengono selezionati.

La rotazione è un’azione esplicita, non un’assegnazione automatica eseguita a ogni creazione. Le notifiche e la sincronizzazione con calendari esterni dipendono dalle rispettive configurazioni.

### Registrare un farmaco

1. Apri **Armadietto Farmaci** e scegli **Inserimento rapido**.
2. Inserisci il nome e la scadenza riportata sulla confezione. Quando disponibile, puoi usare il codice AIC o un GS1 DataMatrix per tentare la precompilazione.
3. Controlla sempre i dati sulla confezione prima di salvare.
4. Usa **Campi avanzati** per lotto, principio attivo, PAO, data di apertura, confezioni multiple, conservazione, soglia e note.
5. Quando apri davvero una confezione, registra la data di apertura. Non inserirla in anticipo.

Puoi registrare una terapia per un familiare con ruolo autorizzato alla gestione: seleziona il farmaco, il destinatario, la dose descrittiva, gli orari, l’intervallo di date e le istruzioni. Il destinatario vede le azioni **Assunto** e **Non assunto** per le proprie assunzioni programmate.

**Attenzione:** la conferma di una terapia registra l’esito, l’ora e l’utente che ha risposto. Non riduce automaticamente la quantità dell’armadietto. Per aggiornare le scorte usa l’azione separata di consumo sulla confezione. Domus è un registro organizzativo e non sostituisce confezione, foglietto illustrativo o indicazioni del professionista sanitario.

### Usare Dispensa, ricette e suggerimenti pasti

1. In **Dispensa & Ricettario**, registra gli alimenti con quantità, unità e, quando utile, scadenza e soglia minima.
2. Aggiungi le ricette e collega gli ingredienti alle scorte quando possibile.
   - Per inserire più ricette in una volta, apri la scheda Ricettario, premi **Importa JSON**, scarica il template, compilalo e ricarica il file. Controlla l’anteprima e correggi eventuali errori prima di confermare.
3. Apri **Pianifica i pasti** e imposta il numero di persone.
4. Domus propone slot per i sette giorni successivi, tenendo conto dei piani già presenti, degli ingredienti disponibili e dei prodotti in scadenza.
5. Esamina gli ingredienti mancanti e la lista della spesa suggerita.
6. Premi **Aggiungi al calendario** solo per i pasti che vuoi confermare.

Il suggerimento non crea automaticamente i piani e non consuma le scorte. La quantità in dispensa viene ridotta quando registri il consumo del pasto dal calendario.

### Archiviare un manuale o un documento di un prodotto

1. Apri **Manuali elettrodomestici** per il solo archivio, oppure **Impianti e manutenzioni → Documenti**.
2. Premi **Aggiungi documento**.
3. Carica un PDF dal dispositivo oppure scegli l’importazione da URL per un PDF raggiungibile online.
4. Associa il documento a un impianto e, se pertinente, a un intervento di manutenzione.
5. Ricerca e filtra l’archivio; usa il comando di download per riaprire il file.

Per sfruttare l’archivio, registra prima l’impianto con marca, modello, matricola e data di acquisto. L’importazione da URL richiede un PDF pubblico raggiungibile via HTTPS (non accetta host locali o IP privati) e salva una copia locale. Il link originale viene conservato come riferimento, ma la fonte può cambiare o sparire. Le azioni di gestione dei documenti richiedono i permessi previsti dall’app.

### Pianificare una manutenzione

1. In **Impianti e manutenzioni**, registra l’elettrodomestico o l’impianto.
2. Crea un intervento con scadenza, appuntamento, ricorrenza, tecnico e costo previsto.
3. Quando disponibili, usa le opzioni per creare una faccenda, un appuntamento in calendario o una voce nella lista della spesa.
4. Controlla lo stato dell’intervento e contrassegnalo come completato quando il lavoro è terminato.

I promemoria di manutenzione prevedono scadenze a 30, 7 e 1 giorno. La consegna via push richiede che il server e il dispositivo siano configurati e che il destinatario abbia attivato le preferenze pertinenti.

### Controllare i dispositivi e le scene

- Dalla **Dashboard** usa i controlli rapidi delle entità disponibili.
- Da **Dispositivi** apri il dettaglio per controllare capacità e stato.
- Usa **Scene** per applicare un insieme di impostazioni già preparato.
- Se un dispositivo non risponde, verifica alimentazione, rete, integrazione e ultimo aggiornamento prima di modificare automazioni.

### Consultare le automazioni senza azionare dispositivi

Apri **Automazioni** e usa il designer visuale per leggere o comporre il flusso. Il collaudo Dry-Run del canvas serve a esplorare valori e condizioni del flusso; il test scenario lato server accetta eventi sintetici, orario e fuso IANA. La simulazione di scenario è non distruttiva: non invia comandi ai dispositivi, non modifica entità e non salva un’esecuzione reale.

Prima di abilitare una regola, controlla trigger, condizioni, azioni, entità bersaglio e modalità di esecuzione. Un collaudo non equivale a un’esecuzione sul dispositivo reale.

## 3. Energia, notifiche e Intelligence

**Energia & Solare** raccoglie flussi, tariffe, carichi flessibili, wallbox e previsioni solari quando le relative fonti sono configurate. L’importazione tariffaria richiede una curva completa di 24 valori orari e un’etichetta della fonte. La fonte viene memorizzata come dichiarata dall’utente, non verificata da Domus. Le curve sintetiche sono stime e non devono essere trattate come prezzi di mercato verificati né come base per attuazioni automatiche.

**Domus Intelligence** mostra correlazioni tra eventi con gravità, confidenza, contesto e spiegazione. È una vista di sola lettura: non prende decisioni e non esegue azioni automatiche. Le evidenze sono mantenute in memoria e le informazioni scadono; non sono un archivio permanente.

**Notifiche push:** abilita i permessi del browser/dispositivo e le preferenze per il tipo di avviso. Il server deve avere una configurazione VAPID valida e raggiungibile. Un browser che ha negato le notifiche non può riceverle finché il permesso non viene ripristinato dalle impostazioni del sistema.

## 4. Invitare un familiare e assegnare i permessi

1. Un amministratore apre **Famiglia** e crea un invito.
2. Sceglie il ruolo e la scadenza del link.
3. Invia il link alla persona invitata, che completa la registrazione dal proprio dispositivo.
4. Verifica che il ruolo assegnato corrisponda alle responsabilità della persona.

Usa il principio del privilegio minimo: Viewer per consultazione, Operator per le operazioni consentite, Admin solo per chi deve gestire configurazione e account. Le autorizzazioni specifiche possono limitare ulteriormente aree, entità, viste e dispositivi.

## 5. Tre abitudini utili

- **Aggiorna le scorte quando accade l’evento:** dopo un acquisto, trasferisci i prodotti dalla lista alla Dispensa; dopo il consumo, aggiorna il quantitativo.
- **Registra i riferimenti una volta:** marca, modello, seriale, data d’acquisto e manuale rendono più veloci le manutenzioni future.
- **Verifica prima di automatizzare:** prova il flusso, controlla il destinatario e limita le azioni alle entità indispensabili.

## 6. Dove trovare altro aiuto

- [Manuale utente completo](USER-MANUAL.md): tutte le sezioni, limiti e procedure.
- [Roadmap UX](UX-ROADMAP.md): miglioramenti già applicati e proposte ordinate per impatto.
- **Guida & Manuale** nell’app: ricerca per argomento, filtri e tour interattivo.
- `/docs` sul server: riferimento REST/OpenAPI per sviluppatori e integrazioni.

