# Domus — Audit UX e piano di miglioramento

> **Revisione:** 1 gennaio 2027  
> **Focus:** uso prevalentemente da smartphone, riduzione dei passaggi e prevenzione degli errori.  
> **Ambito:** analisi delle viste e dei flussi presenti nel repository; le idee non ancora implementate sono proposte, non funzionalità già disponibili.

## Principi di intervento

1. **Azione primaria evidente:** ogni schermata deve avere una sola azione principale ben riconoscibile.
2. **Meno digitazione ripetuta:** ricordare valori non sensibili già usati, senza riutilizzare dati che potrebbero causare azioni errate.
3. **Contesto preservato:** un’azione collegata (per esempio da manutenzione a faccenda) deve conservare titolo, impianto e scadenza.
4. **Conferma proporzionata al rischio:** nessuna conferma superflua per azioni reversibili; conferma esplicita per cancellazioni, ripristini e comandi ad alto impatto.
5. **Stato sempre visibile:** salvato, in caricamento, sincronizzazione in corso, errore e ultima sincronizzazione devono essere distinguibili.
6. **Mobile-first accessibile:** aree touch di almeno 44 px, tastiera mobile appropriata, etichette leggibili, safe-area e layout che non nasconda pulsanti o campi.

## Modifiche applicate in questo branch

### P0 — Collegamento rapido alla Lista Spesa su telefono

La barra inferiore passa da Dashboard, Farmaci, Faccende, Dispositivi e Menu a Dashboard, Farmaci, Faccende, Lista Spesa e Menu. Lista Spesa è un’operazione domestica ricorrente, mentre Dispositivi resta accessibile dal menu laterale. Il menu non perde funzionalità; cambia soltanto la scorciatoia mobile.

**Criteri di verifica:** link alla route `/shopping`, indicatore `aria-current` corretto, barra nascosta quando il drawer è aperto, dispositivi ancora raggiungibili dal menu.

### P1 — Numero di persone nei suggerimenti dei pasti

Il numero di persone non è più fissato a due: l’utente può impostare da 1 a 20 partecipanti prima di richiedere i suggerimenti. Il valore viene limitato a tale intervallo anche lato UI prima della richiesta. L’orizzonte resta di sette giorni; modificare anche la durata è una possibile evoluzione separata.

**Criteri di verifica:** valore iniziale 2, input mobile utilizzabile, valori limitati, richiesta API coerente, nessuna modifica alle scorte finché l’utente non pianifica/consuma il pasto.


## Modifiche applicate dopo l'audit iniziale

### P0 — Modalità in negozio e stampa completa della lista

La modalità in negozio mostra gli articoli ancora da acquistare, il progresso e una sezione separata per gli articoli completati, ripristinabili. Le etichette dei supermercati non agiscono da filtro in questa modalità. La stampa usa un elenco completo separato dalla vista interattiva: include tutti gli articoli indipendentemente da filtri e modalità, senza alterare lo stato della schermata dopo la stampa.

**Criteri di verifica:** articoli acquistati e da acquistare entrambi presenti nell'anteprima di stampa; filtri, modalità e selezioni invariati dopo l'azione; articoli completati ripristinabili.

### P1 — Azioni multiple e ordine persistente della spesa

La selezione multipla permette di assegnare o rimuovere il supermercato, eliminare voci e spostare gli elementi selezionati in alto, in basso o di una posizione. L'ordine e le assegnazioni persistono sul backend.

**Criteri di verifica:** seleziona tutto agisce sugli elementi visibili; operazioni fallite producono feedback e refresh; riordino ripristinato dopo ricarica.

### P1 — Calendari settimanali mobile-first

Nella vista settimanale delle Faccende e nel programmatore clima, smartphone e schermi stretti presentano un selettore dei giorni e una sola riga attiva per volta. Desktop mantiene la matrice completa. La scelta del giorno non elimina né riscrive le altre righe.

**Criteri di verifica:** selezione accessibile con `aria-pressed`; una sola riga visibile su mobile; sette righe visibili su desktop; dati e conteggi coerenti.

### P1 — Consumo pasti con riepilogo preventivo

I dettagli del pasto adattano gli ingredienti al numero di commensali pianificato. Prima di scalare la dispensa, la modale mostra data, pasto, persone e quantità da consumare; la conferma resta disabilitata se la ricetta non è disponibile.

**Criteri di verifica:** quantità nel riepilogo coerenti con ricetta e persone; nessuna modifica inventario all'apertura; una sola conferma per operazione; pasto personalizzato senza ricetta non produce decrementi.

### P1 — Importazioni JSON con flusso condiviso

Le modali di importazione ricette e dati domestici condividono la stessa struttura: selezione/incolla, validazione, anteprima, conferma, area errori e footer stabile. Cambiare il JSON invalida la validazione precedente e richiede una nuova verifica.

**Criteri di verifica:** nessun salvataggio prima della conferma; errori visibili anche su mobile; conferma disabilitata finché la versione corrente non è valida.

## Proposte ordinate per impatto

| Priorità | Miglioramento | Beneficio | Complessità | Criteri di accettazione |
|---|---|---|---|---|
| P0 | Coerenza tra assunzione terapia e quantità del farmaco | Evita divergenze tra registro terapia e scorte | Alta, richiede modifica di dominio/API | Dose numerica e unità esplicite; decremento atomico e idempotente solo dopo conferma dell’assegnatario; comportamento definito per quantità insufficienti e dosi saltate |
| P1 | Azione globale **Aggiungi** | Evita di tornare alla home per creare una voce | Media | Un solo menu contestuale per spesa, faccenda, farmaco, spesa finanziaria e manutenzione; apertura del modulo appropriato e ritorno alla pagina precedente |
| P1 | Defaults intelligenti nei moduli | Riduce la digitazione | Media | Ricordare ultimo assegnatario, area, unità e categoria dove sicuro; non riusare quantità, date di scadenza o conferme di farmaci senza controllo |
| P1 | Modulo rapido per manutenzione da manuale/asset | Riduce passaggi tra archivio e manutenzioni | Media | Da scheda prodotto avviare intervento con asset precompilato; da manuale aprire il prodotto collegato |
| P1 | Filtro “Da fare oggi / Scadute / In arrivo” in Faccende | Evidenzia le attività urgenti | Bassa-media | Filtri persistenti nella sessione, conteggi coerenti e vista calendario raggiungibile in un tocco |
| P1 | Suggerimenti pasti configurabili | Pianifica in base al nucleo familiare | Media | Oltre alle persone, scegliere 3/7/14 giorni; mostrare slot già occupati; non modificare inventario fino a conferma |
| P2 | Ricerca globale | Evita di sapere in quale sezione si trova un’informazione | Alta | Ricerca su dispositivi, aree, manuali, farmaci, faccende e ricette; risultati con tipo e destinazione; rispetto dei permessi |
| P2 | Recenti e Preferiti | Rende immediate le schermate frequenti | Media | Preferiti configurabili per utente, massimo 4–6 scorciatoie, nessuna duplicazione della navigazione |
| P2 | Moduli guidati in due livelli | Riduce la complessità iniziale | Media | Modalità rapida con soli dati indispensabili e sezione avanzata espandibile; i dati avanzati rimangono salvati e modificabili |
| P2 | Import scontrino con revisione batch | Riduce inserimenti ripetitivi | Media-alta | Modificare più righe, quantità e destinazione prima del salvataggio; riepilogo delle variazioni prima di applicarle |
| P2 | Centro notifiche azionabile | Riduce il tempo per risolvere avvisi | Media | Ogni notifica apre la risorsa interessata, mostra già l’assegnatario e offre azioni compatibili con i permessi |
| P3 | Onboarding contestuale per funzione | Riduce la curva di apprendimento | Media | Tour brevi e ignorabili per la prima creazione di automazione, terapia, manuale e tariffa; link alla guida completa |

## Punto da risolvere con particolare attenzione: terapia e magazzino

Attualmente il pulsante **Assunto** / **Non assunto** risolve la singola assunzione programmata registrando stato, ora e utente che ha risposto. La quantità del medicinale viene invece aggiornata dal flusso separato di consumo della confezione. Non bisogna documentare o presentare questi due passaggi come se fossero già un’unica transazione.

La soluzione consigliata è estendere la terapia con una dose strutturata (valore numerico + unità riconciliata con il farmaco) e implementare un’operazione server atomica che:

- verifichi che l’assunzione sia ancora pendente e appartenga alla terapia indicata;
- verifichi l’identità dell’utente assegnatario;
- registri l’assunzione una sola volta e decrementi la quantità solo per l’esito **Assunto**;
- non decrementi per **Non assunto**;
- gestisca esplicitamente quantità insufficienti, unità incompatibili e richieste duplicate;
- registri un audit trail e restituisca il nuovo saldo.

Prima di implementare questo flusso occorre definire se una terapia può usare un farmaco condiviso tra più confezioni e come arrotondare dosi frazionarie. Non effettuare decrementi basati su una stringa libera come “1 compressa” o “5 ml”: non è una quantità affidabile per una transazione di inventario.

## Come misurare se la UX migliora davvero

Prima di una modifica più ampia, raccogliere metriche locali e non identificative: numero di tocchi per completare un flusso, tempo tra apertura e salvataggio, tasso di errori/annullamenti, percentuale di moduli lasciati incompleti e numero di richieste duplicate. Confrontare prima/dopo sugli stessi task e sugli stessi dispositivi.

Non introdurre analytics cloud per misurare l’uso domestico. Un test manuale su smartphone piccolo, smartphone grande e desktop deve includere almeno: aggiunta acquisto, completamento faccenda, registrazione farmaco, creazione terapia, import manuale PDF e pianificazione manutenzione.


