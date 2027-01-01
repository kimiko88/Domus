# Importazioni JSON: dispensa, pasti e lista della spesa

Questa guida descrive i formati JSON v1 accettati da Domus per inserire in blocco prodotti nella dispensa, pianificazioni dei pasti e articoli nella lista della spesa condivisa. I formati sono distinti: usa il file corrispondente al flusso che vuoi importare.

## Regole comuni

- Il documento deve essere un oggetto JSON valido, codificato in UTF-8.
- `format` identifica il tipo di importazione e `version` deve essere il numero `1`.
- Ogni importazione può contenere da 1 a 100 elementi; il file caricato dalla UI non può superare 1 MB.
- Le proprietà non documentate vengono rifiutate: correggi i nomi dei campi, non aggiungere campi arbitrari.
- Le date devono essere date di calendario valide nel formato `YYYY-MM-DD`.
- I valori delle enumerazioni sono sensibili a maiuscole/minuscole e devono corrispondere esattamente a quelli riportati sotto.
- Domus valida l'intero documento prima di avviare i salvataggi. Se trova errori, mostra il percorso del campo (per esempio `$.items[0].category`) e non importa nessun elemento.

## 1. Prodotti della dispensa e scorte

Scarica il [template JSON della dispensa](../web/public/templates/household-pantry-import.template.json).

```json
{
  "format": "domus.pantry-import",
  "version": 1,
  "items": [
    {
      "name": "Latte intero",
      "category": "dairy",
      "quantity": 2,
      "unit": "l",
      "min_threshold": 1,
      "location": "fridge",
      "expiration_date": "2026-12-27",
      "cost": 3.2
    }
  ]
}
```

| Campo | Obbligatorio | Regole |
|---|---:|---|
| `name` | Sì | Testo, massimo 150 caratteri. |
| `category` | Sì | `produce`, `dairy`, `meat_fish`, `bakery`, `pantry`, `frozen`, `drinks`, `condiments`, `snacks`, `household`, `other`. |
| `quantity` | Sì | Numero da 0 a 1.000.000. |
| `unit` | Sì | `pz`, `g`, `kg`, `ml`, `l`, `pack`. |
| `min_threshold` | No | Numero da 0 a 1.000.000; predefinito `1`. |
| `location` | Sì | `fridge`, `freezer`, `pantry`, `cellar`, `other`. |
| `expiration_date` | No | Data valida `YYYY-MM-DD`. |
| `barcode` | No | Testo, massimo 128 caratteri. |
| `cost` | No | Numero da 0 a 1.000.000; predefinito `0`. |
| `unit_cost` | No | Numero da 0 a 1.000.000. |

## 2. Pianificazione dei pasti

Scarica il [template JSON dei pasti](../web/public/templates/household-meals-import.template.json). Ogni elemento deve descrivere un pasto e deve indicare esattamente una delle tre modalità di scelta del piatto:

- `recipe_id`: ID di una ricetta già presente nel ricettario. È la scelta più precisa.
- `recipe_title`: titolo esatto di una ricetta presente nel ricettario. Domus verifica che la corrispondenza sia univoca; se non riesce a identificarla con certezza, chiede di usare `recipe_id`.
- `custom_title`: nome del piatto. Durante la verifica Domus cerca automaticamente una ricetta con titolo corrispondente (ignorando maiuscole/minuscole e spazi ripetuti): se trova una sola corrispondenza collega il pasto alla ricetta; se non trova corrispondenze mantiene il piatto come voce libera. Se il titolo è ambiguo, l'importazione viene bloccata e va specificato `recipe_id`.

```json
{
  "format": "domus.meal-plan-import",
  "version": 1,
  "meal_plans": [
    {
      "plan_date": "2026-12-21",
      "meal_type": "dinner",
      "recipe_title": "Pasta al pomodoro",
      "persons_count": 2,
      "notes": "Preparare anche una porzione extra"
    },
    {
      "plan_date": "2026-12-22",
      "meal_type": "lunch",
      "custom_title": "Insalata di riso",
      "persons_count": 3
    }
  ]
}
```

| Campo | Obbligatorio | Regole |
|---|---:|---|
| `plan_date` | Sì | Data valida `YYYY-MM-DD`. |
| `meal_type` | Sì | `breakfast`, `lunch`, `dinner`, `snack`, `dessert`. |
| `recipe_id` | Una delle tre scelte | ID ricetta esistente. |
| `recipe_title` | Una delle tre scelte | Titolo esatto e univoco nel ricettario. |
| `custom_title` | Una delle tre scelte | Testo libero, massimo 200 caratteri. |
| `persons_count` | Sì | Intero maggiore o uguale a 1. |
| `notes` | No | Testo, massimo 500 caratteri. |

Non specificare più di uno tra `recipe_id`, `recipe_title` e `custom_title`. Se specifichi `recipe_title`, attendi la verifica del ricettario nella modale prima di importare.

## 3. Lista della spesa condivisa

Scarica il [template JSON della lista della spesa](../web/public/templates/household-shopping-import.template.json). Gli elementi vengono aggiunti alla lista condivisa.

```json
{
  "format": "domus.shopping-list-import",
  "version": 1,
  "items": [
    {
      "name": "Pomodori",
      "quantity": "1 kg",
      "category": "frutta_verdura",
      "supermarket": "Coop"
    },
    {
      "name": "Detersivo piatti",
      "quantity": "1 flacone",
      "category": "casa"
    }
  ]
}
```

| Campo | Obbligatorio | Regole |
|---|---:|---|
| `name` | Sì | Testo non vuoto, massimo 150 caratteri. |
| `quantity` | No | Testo, massimo 80 caratteri. |
| `category` | Sì | `alimentari`, `frutta_verdura`, `bevande`, `igiene`, `casa`, `altro`. |
| `supermarket` | No | Testo, massimo 120 caratteri. |

## Correzione degli errori

La modale mostra ogni errore con il percorso JSON e una spiegazione. Alcuni esempi:

| Percorso | Significato | Correzione |
|---|---|---|
| `$.items[0].category` | Categoria non ammessa. | Usa uno dei valori elencati per quel formato. |
| `$.items[1].quantity` | Quantità non numerica nella dispensa. | Inserisci un numero JSON, per esempio `2.5`, senza virgolette. |
| `$.meal_plans[0].plan_date` | Data mancante o non valida. | Usa una data reale nel formato `YYYY-MM-DD`. |
| `$.meal_plans[0].recipe_title` | Ricetta non trovata o titolo non univoco. | Correggi il titolo, usa `recipe_id` oppure scegli `custom_title` per un piatto libero. |
| `$.items[0].unknown` | Proprietà non riconosciuta. | Elimina il campo o correggine il nome secondo questa guida. |

Correggi il contenuto nell'editor e ripeti la verifica. Il pulsante di importazione resta disabilitato finché ci sono errori o finché non è terminato il controllo delle ricette.

## Riferimenti

- [Schema JSON unificato v1](schemas/household-import-v1.schema.json)
- [Template dispensa](../web/public/templates/household-pantry-import.template.json)
- [Template pianificazione pasti](../web/public/templates/household-meals-import.template.json)
- [Template lista della spesa](../web/public/templates/household-shopping-import.template.json)
- [Guida rapida](QUICK-START.md)
