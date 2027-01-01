# Domus — Audit UX e piano di miglioramento

> **Revisione:** 1 gennaio 2027  
> **Focus:** uso prevalentemente da smartphone, riduzione dei passaggi e prevenzione degli errori.  
> **Ambito:** le funzionalità indicate come applicate sono presenti nel branch; le proposte residue non sono da considerare già implementate.

## Principi di intervento

1. **Azione primaria evidente:** ogni schermata deve avere una sola azione principale ben riconoscibile.
2. **Meno digitazione ripetuta:** ricordare valori non sensibili già usati, senza riutilizzare dati che potrebbero causare azioni errate.
3. **Contesto preservato:** un'azione collegata deve conservare titolo, risorsa e scadenza quando disponibili.
4. **Conferma proporzionata al rischio:** nessuna conferma superflua per azioni reversibili; conferma esplicita per cancellazioni, ripristini e comandi ad alto impatto.
5. **Stato sempre visibile:** salvataggio, caricamento, sincronizzazione, errore e ultima sincronizzazione devono essere distinguibili.
6. **Mobile-first accessibile:** aree touch di almeno 44 px, etichette leggibili, safe-area e layout che non nasconda pulsanti o campi.

## Modifiche applicate in questo branch

### P0 — Collegamento rapido alla Lista Spesa su telefono

La barra inferiore offre Dashboard, Farmaci, Faccende, Lista Spesa e Menu. Dispositivi resta accessibile dal menu laterale.

**Verifica:** link alla route `/shopping`, indicatore `aria-current` corretto, barra nascosta quando il drawer è aperto.

### P0 — Modalità in negozio e stampa completa

La modalità in negozio mostra gli articoli ancora da acquistare, il progresso e una sezione separata per gli articoli completati, ripristinabili. La stampa usa un elenco completo separato dalla vista interattiva: include tutti gli articoli, indipendentemente da filtri e modalità, senza alterare lo stato della schermata.

### P0 — Terapia e inventario farmaci in un'unica transazione

Le terapie richiedono una quantità numerica positiva e un'unità corrispondente a quella della confezione. L'esito **Assunto** e il decremento della giacenza avvengono nella stessa transazione SQLite. Le richieste duplicate sono rifiutate; se la scorta è insufficiente o l'unità non corrisponde, la transazione non registra l'assunzione e non modifica il saldo. **Non assunto** non decrementa la scorta. I vecchi piani senza dose strutturata restano non confermabili come **Assunto** finché un amministratore o operatore non li completa.

**Verifica:** test di successo, doppio invio, scorta insufficiente, rollback, unità non compatibile e piano legacy.

### P1 — Filtri rapidi Faccende

Sono disponibili **Oggi**, **Scadute** e **In arrivo (7 giorni)**. I filtri giorno utilizzano i confini locali convertiti in RFC3339; il server li applica alla query e alla paginazione. La ricerca testuale `q` filtra titolo e descrizione lato database.

### P1 — Azione globale Aggiungi

La barra superiore e il menu compatto mobile aprono una modale unica per creare acquisti, faccende, farmaci e manutenzioni. L'inserimento usa le API delle rispettive sezioni, segnala errori e permessi e notifica la vista già aperta affinché aggiorni il proprio elenco.

**Limite consapevole:** la manutenzione rapida crea un intervento pianificato; l'associazione a impianto, appuntamento e materiale resta un'operazione successiva nella sezione Impianti e manutenzioni.

### P1 — Orizzonte dei suggerimenti pasti configurabile

L'utente sceglie **3, 7 o 14 giorni** e da 1 a 20 persone. Il valore viene inviato all'API; il calcolo dei suggerimenti non modifica l'inventario. Il riepilogo di consumo continua a mostrare le quantità adattate ai commensali prima della conferma.

### P1 — Calendari settimanali mobile-first

Nella vista settimanale delle Faccende e nel programmatore clima, smartphone e schermi stretti presentano un selettore dei giorni e una sola riga attiva per volta. Desktop mantiene la matrice completa.

### P1 — Importazioni JSON con flusso condiviso

Le modali di importazione ricette e dati domestici condividono la stessa struttura: selezione/incolla, validazione, anteprima, conferma, area errori e footer stabile. Cambiare il JSON invalida la validazione precedente.

### P1 — Consumo pasti con riepilogo preventivo

I dettagli del pasto adattano gli ingredienti al numero di commensali. Prima di scalare la dispensa, la modale mostra data, pasto, persone e quantità da consumare; la conferma resta disabilitata se la ricetta non è disponibile.

### P2 — Ricerca globale

La barra superiore e il menu mobile permettono di cercare dispositivi, ricette, farmaci, faccende e manuali. La ricerca usa debounce e minimo due caratteri, raggruppa i risultati per tipo e apre la sezione corrispondente. I percorsi di navigazione sono interni a Domus.

**Limite attuale:** i risultati aprono la sezione di riferimento, non il dettaglio del singolo elemento; le risorse che superano il limite di pagina restituito dalle API potrebbero richiedere un affinamento della ricerca.

### P2 — Centro notifiche azionabile

Una notifica può includere `resource_route`. Il drawer mostra **Apri sezione** solo per rotte interne; i pulsanti d'azione passano allo stato in corso e vengono disabilitati durante la richiesta. Il percorso è propagato nei payload push APNs e FCM.

## Proposte residue ordinate per impatto

| Priorità | Miglioramento | Beneficio | Complessità | Criteri di accettazione |
|---|---|---|---|---|
| P1 | Defaults intelligenti nei moduli | Riduce la digitazione | Media | Ricordare ultimo assegnatario, area, unità e categoria dove sicuro; non riusare quantità, date di scadenza o conferme farmaci senza controllo |
| P1 | Modulo rapido manutenzione contestuale | Riduce passaggi tra archivio e manutenzioni | Media | Da scheda prodotto avviare intervento con impianto precompilato; da manuale aprire o associare il prodotto |
| P1 | Slot occupati nella pianificazione pasti | Previene sovrapposizioni e suggerimenti ridondanti | Media | Mostrare slot già occupati nei periodi 3/7/14 giorni; nessuna modifica inventario prima della conferma |
| P2 | Recenti e Preferiti | Rende immediate le schermate frequenti | Media | Preferiti configurabili per utente, massimo 4–6 scorciatoie, nessuna duplicazione della navigazione |
| P2 | Moduli guidati in due livelli | Riduce la complessità iniziale | Media | Modalità rapida con dati indispensabili e sezione avanzata espandibile; i dati avanzati rimangono modificabili |
| P2 | Import scontrino con revisione batch | Riduce inserimenti ripetitivi | Media-alta | Modificare più righe, quantità e destinazione prima del salvataggio; riepilogo delle variazioni prima di applicarle |
| P3 | Onboarding contestuale per funzione | Riduce la curva di apprendimento | Media | Tour brevi e ignorabili per automazione, terapia, manuale e tariffa; link alla guida completa |

## Vincoli di sicurezza e coerenza dei farmaci

La dose strutturata non converte unità: quantità e unità devono corrispondere esattamente all'inventario della confezione selezionata. Non effettuare decrementi basati su una stringa libera come “1 compressa” o “5 ml”. Le conversioni tra confezioni, compresse, millilitri e gocce richiederebbero una modellazione esplicita e verificata che questo flusso non introduce.

La terapia rimane un promemoria organizzativo e non prescrive dosi. L'azione **Assunto** registra ciò che l'utente assegnato dichiara di aver assunto; non verifica l'assunzione fisica né sostituisce la prescrizione o il consiglio del professionista sanitario.

## Come misurare se la UX migliora davvero

Prima di una modifica più ampia, raccogliere metriche locali e non identificative: numero di tocchi per completare un flusso, tempo tra apertura e salvataggio, tasso di errori/annullamenti, percentuale di moduli lasciati incompleti e numero di richieste duplicate. Confrontare prima/dopo sugli stessi task e sugli stessi dispositivi.

Non introdurre analytics cloud per misurare l'uso domestico. Il test manuale su smartphone piccolo, smartphone grande e desktop deve includere almeno: aggiunta acquisto, faccenda e manutenzione, filtri Faccende, dose assunta con stock sufficiente e insufficiente, piano legacy, ricerca globale, notifica azionabile, pianificazione pasti e import PDF.