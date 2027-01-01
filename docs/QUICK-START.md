# Domus — Guida rapida all’uso quotidiano

> Per membri della famiglia e amministratori. Per installazione, dettagli e limiti consulta il [manuale completo](USER-MANUAL.md).

## 1. Orientarsi

Dopo l'accesso trovi la Dashboard. Il menu raggruppa le funzioni in Panoramica, Casa e famiglia, Dispositivi e spazi, Automazioni e media, Sistema e sicurezza. Su smartphone la barra inferiore offre Dashboard, Farmaci, Faccende, Lista Spesa e Menu; le altre sezioni restano nel menu.

## 2. Liste e raccolte numerose

Le viste **Ricettario, Dispensa, Farmaci, Spese, Faccende e Audit** usano paginazione: scegli **10, 25 o 100** elementi per pagina e usa ricerca e filtri per restringere i risultati. Il conteggio indica il totale corrispondente ai filtri, non solo gli elementi caricati. Cambiando pagina i filtri restano applicati.

La paginazione riduce il numero di record trasferiti e mostrati alla volta. Non significa che i dati storici vengano cancellati o che la lista della spesa sia paginata.

## 3. Dispensa, ricette e pasti

1. In **Dispensa & Ricettario** registra alimenti, quantità, unità, scadenze e soglie minime.
2. Nella scheda Ricettario crea una ricetta oppure usa **Importa JSON**. Il formato è domus.recipe-import, versione 1; ogni file contiene da 1 a 50 ricette. Usa il [template](../web/public/templates/recipe-import.template.json), l'[esempio](examples/recipe-import.example.json) e lo [schema](schemas/recipe-import-v1.schema.json). I titoli duplicati e i campi non previsti vengono rifiutati.
3. I titoli devono essere univoci anche rispetto alle ricette già presenti.
4. Per pianificare, apri **Pianifica i pasti** e imposta il numero di persone.
5. Il pianificatore non carica tutto il ricettario all'apertura: digita almeno due caratteri, attendi la ricerca e seleziona uno dei massimo dieci risultati.
6. Controlla ingredienti mancanti e lista della spesa suggerita; conferma solo i pasti desiderati con **Aggiungi al calendario**.

La ricerca ricette usa un debounce di circa 250 ms. Le proposte non creano automaticamente piani e non consumano la dispensa. Le scorte vengono ridotte solo quando registri il consumo del pasto. Il dettaglio del pasto adatta le quantità al numero di commensali; prima di scalare la dispensa, una conferma mostra gli ingredienti e le quantità che saranno consumati. Su schermi stretti le schede ricetta sono disposte su una colonna e i relativi pulsanti sono impilati.

## 4. Farmaci e terapie
### Importazione JSON in blocco

Dispensa, pianificazione dei pasti e lista della spesa condivisa supportano l'importazione multipla da file o testo JSON. Usa la [guida completa ai formati, ai campi e ai valori ammessi](HOUSEHOLD-JSON-IMPORT.md), che include template copiabili, esempi e [schema JSON v1](schemas/household-import-v1.schema.json). La modale segnala gli errori con il percorso del campo e non avvia l'importazione finché il documento non è valido. Per i pasti puoi scegliere una ricetta tramite ID, titolo esatto verificato nel ricettario oppure indicare un piatto libero.



Registra nome, scadenza, lotto e informazioni di conservazione; controlla i dati sulla confezione. Le terapie richiedono una quantità numerica e un'unità uguale a quella della confezione. Quando il familiare assegnato conferma **Assunto**, Domus registra l'esito e scala la giacenza in un'unica transazione; **Non assunto** non scala il magazzino. Se la scorta è insufficiente, l'assunzione resta pendente. I vecchi piani vanno completati da un amministratore o operatore prima di poter confermare **Assunto**. Domus è un promemoria organizzativo, non sostituisce prescrizione o indicazioni sanitarie.

## 5. Faccende, finanze e audit

- **Faccende**: usa la vista elenco per filtrare e paginare; calendario e vista elenco sono modalità distinte. La rotazione dell'assegnatario è manuale e considera i membri familiari idonei.
- **Spese**: cerca per testo e applica i filtri disponibili; la tabella è paginata e mantiene la ricerca quando cambi pagina.
- **Audit**: visibile agli amministratori; la paginazione mostra voci recenti con conteggio e pagina. I log non sono modificabili dalla vista.
- **Lista della spesa**: condivisa tra i membri autorizzati e sincronizzata in tempo reale; non fa parte delle raccolte paginabili descritte sopra.

## 6. Notifiche, dispositivi e automazioni

Abilita le notifiche nel browser e le preferenze pertinenti. La consegna richiede una configurazione VAPID valida sul server. Per dispositivi non raggiungibili verifica alimentazione, rete, integrazione e ultimo aggiornamento. Prima di attivare un'automazione, controlla trigger, condizioni, azioni e dispositivi bersaglio. Le simulazioni non inviano comandi reali.

## 7. Lingua, backup e assistenza

L'interfaccia è disponibile in italiano, inglese, francese, spagnolo, tedesco e russo. La scelta si trova nella barra superiore o nelle Impostazioni ed è salvata nel browser.

Per backup, ripristino, diagnostica e configurazione consulta il [manuale completo](USER-MANUAL.md). API interattive: /docs. Per lo schema di paginazione consulta [PAGINATION.md](PAGINATION.md).

## 8. Spesa in negozio e calendari settimanali

Nella **Lista della Spesa**, attiva **Modalità spesa** quando sei al supermercato: vedrai gli articoli ancora da acquistare, potrai spuntarli e seguire il progresso. Gli articoli già acquistati restano separati e possono essere ripristinati. I supermercati associati agli articoli sono informativi e non filtrano la lista in questa modalità.

**Stampa lista** prepara l'elenco completo, inclusi gli articoli acquistati, indipendentemente dai filtri attivi. Dopo la stampa la schermata mantiene filtri e modalità precedenti. Con **Seleziona prodotti** puoi selezionare più voci, assegnare o rimuovere un supermercato, riordinare gli articoli o eliminarli in blocco.

Nel calendario delle **Faccende**, su smartphone scegli un giorno nella vista settimanale per visualizzare solo le attività di quel giorno; su desktop resta visibile l'intera settimana. In **Programmazioni**, seleziona profilo e termostato, modifica le fasce orarie dei singoli giorni e salva: su telefono scegli un giorno alla volta, mentre su desktop puoi vedere tutta la settimana.

## 9. Ricerca, aggiunta rapida e farmaci

Dalla barra superiore usa **Aggiungi** per inserire rapidamente un acquisto, una faccenda, un farmaco o una manutenzione senza cambiare pagina. La sezione già aperta aggiorna l'elenco dopo il salvataggio. Per i farmaci l'inserimento rapido richiede nome, scadenza, quantità e unità: completa gli altri dettagli dalla scheda del prodotto.

Usa **Cerca** oppure **Ctrl+K** (su Mac **⌘K**) per cercare dispositivi, ricette, farmaci, faccende e manuali. Digita almeno due caratteri; i risultati sono raggruppati per categoria e aprono la sezione corrispondente. Nel centro notifiche compare **Apri sezione** quando la notifica è collegata a una risorsa interna.

I suggerimenti dei pasti consentono di scegliere **3, 7 o 14 giorni** e da 1 a 20 commensali. Prima di consumare un pasto controlla il riepilogo delle quantità scalate.

Le terapie richiedono una quantità numerica e un'unità uguale a quella della confezione. Confermando **Assunto**, Domus registra l'esito e scala la giacenza in un'unica transazione; **Non assunto** non scala il magazzino. Se la scorta è insufficiente, l'assunzione resta pendente. I piani creati in precedenza devono essere modificati da un amministratore o operatore per inserire la dose strutturata prima di poter confermare **Assunto**. Queste funzioni sono promemoria organizzativi e non indicazioni sul dosaggio.
