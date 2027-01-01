# Domus — Schnellstart für den Alltag

> Für Haushaltsmitglieder und Administratoren. Das [vollständige Benutzerhandbuch (Italienisch)](USER-MANUAL.md) enthält Installation, erweiterte Abläufe und bekannte Einschränkungen.

## 1. Orientierung

Nach der Anmeldung öffnet sich das Dashboard. Das Menü gruppiert die Funktionen in Übersicht, Haus & Familie, Geräte & Räume, Automatisierungen & Medien sowie System & Sicherheit. Auf dem Smartphone bietet die untere Leiste direkte Links zu Dashboard, Medikamente, Aufgaben, Einkaufsliste und Menü.

## 2. Große Listen

Die Ansichten **Rezepte, Vorrat, Medikamente, Ausgaben, Aufgaben und Audit** sind paginiert. Wählen Sie **10, 25 oder 100** Einträge pro Seite und verwenden Sie Suche und Filter. Die Gesamtzahl bezieht sich auf alle passenden Datensätze, nicht nur auf die aktuelle Seite. Filter bleiben beim Seitenwechsel aktiv.

Die Paginierung begrenzt die gleichzeitig übertragenen und angezeigten Datensätze. Sie löscht keine historischen Daten. Die gemeinsame Einkaufsliste gehört nicht zu den hier genannten paginierten Sammlungen.

## 3. Vorrat, Rezepte und Mahlzeiten

1. Erfassen Sie unter **Vorrat & Rezepte** Lebensmittel, Mengen, Einheiten, Ablaufdaten und Mindestbestände.
2. Erstellen Sie im Rezept-Tab ein Rezept oder wählen Sie **JSON importieren**. Das Format lautet domus.recipe-import, Version 1, mit 1–50 Rezepten pro Datei. Verwenden Sie die [Vorlage](../web/public/templates/recipe-import.template.json), das [Beispiel](examples/recipe-import.example.json) und das [Schema](schemas/recipe-import-v1.schema.json). Doppelte Titel und unbekannte Felder werden abgewiesen.
3. Rezepttitel müssen auch gegenüber bereits gespeicherten Rezepten eindeutig sein.
4. Öffnen Sie **Mahlzeiten planen** und legen Sie die Personenzahl fest.
5. Beim Öffnen lädt der Planer nicht das gesamte Rezeptarchiv: Geben Sie mindestens zwei Zeichen ein und wählen Sie aus höchstens zehn Treffern.
6. Prüfen Sie fehlende Zutaten und den Einkaufsvorschlag. Bestätigen Sie nur gewünschte Mahlzeiten mit **Zum Kalender hinzufügen**.

Die Suche wartet etwa 250 ms nach der letzten Eingabe. Vorschläge legen keine Pläne an und verbrauchen keinen Vorrat automatisch. Bestände werden erst reduziert, wenn Sie den Verzehr einer Mahlzeit erfassen. Die Mahlzeitdetails skalieren Zutatenmengen anhand der geplanten Personenzahl; vor dem Abzug zeigt eine Bestätigung die Zutaten und Mengen an. Auf schmalen Bildschirmen wird das Rezept-Raster einspaltig und die Kartenaktionen werden untereinander angeordnet.

## 4. Medikamente und Therapien

Erfassen Sie Name, Ablaufdatum, Charge und Lagerung und gleichen Sie die Angaben mit der Packung ab. Therapien benötigen eine numerische Dosis und eine Einheit, die der ausgewählten Packung entspricht. Bestätigt das zugewiesene Familienmitglied **Eingenommen**, speichert Domus die Einnahme und zieht den Bestand in einer einzigen Datenbanktransaktion ab; **Nicht eingenommen** verändert den Bestand nicht. Bei unzureichendem Bestand bleibt die Einnahme offen. Ältere Pläne müssen von einem Administrator oder Operator ergänzt werden, bevor **Eingenommen** bestätigt werden kann. Domus dient der organisatorischen Erinnerung und ersetzt keine Verordnung oder medizinische Anweisung.

## 5. Aufgaben, Finanzen und Audit

- **Aufgaben:** Filtern und paginieren Sie die Listenansicht. Der Kalender ist eine separate Ansicht. Die Neuverteilung der Zuständigkeit erfolgt manuell und berücksichtigt geeignete Familienmitglieder.
- **Ausgaben:** Suchen Sie nach Text und nutzen Sie die verfügbaren Filter. Die Tabelle ist paginiert und behält die Suche beim Seitenwechsel bei.
- **Audit:** Nur für Administratoren. Die Paginierung zeigt aktuelle Einträge sowie Seiten- und Gesamtzahl.
- **Einkaufsliste:** Mit berechtigten Haushaltsmitgliedern geteilt und in Echtzeit synchronisiert; sie gehört nicht zu den oben genannten paginierten Sammlungen.

## 6. Benachrichtigungen, Geräte und Automatisierungen

Aktivieren Sie Browser-Benachrichtigungen und die gewünschten Einstellungen. Die Zustellung erfordert eine gültige VAPID-Konfiguration auf dem Server. Wenn ein Gerät nicht erreichbar ist, prüfen Sie Stromversorgung, Netzwerk, Integration und letzten Status. Kontrollieren Sie vor dem Aktivieren einer Automatisierung Auslöser, Bedingungen, Aktionen und Zielgeräte. Simulationen senden keine echten Gerätebefehle.

## 7. Sprache, Sicherung und Hilfe

Die Oberfläche ist auf Italienisch, Englisch, Französisch, Spanisch, Deutsch und Russisch verfügbar. Ändern Sie die Sprache in der oberen Leiste oder in den Einstellungen; die Auswahl wird im Browser gespeichert.

Informationen zu Backup, Wiederherstellung, Diagnose und Konfiguration finden Sie im [vollständigen Benutzerhandbuch (Italienisch)](USER-MANUAL.md). Interaktive API-Dokumentation: /docs. Der Paginierungsvertrag steht in [PAGINATION.md](PAGINATION.md).

## 8. Einkaufen im Geschäft und Wochenkalender

Aktivieren Sie in der **Einkaufsliste** im Geschäft den **Einkaufsmodus**. Er hebt die noch zu kaufenden Artikel hervor, lässt sie abhaken und zeigt den Fortschritt. Bereits gekaufte Artikel bleiben in einem separaten Bereich und können wiederhergestellt werden. Supermarktkennzeichnungen sind in diesem Modus nur informativ und filtern die Liste nicht.

**Liste drucken** enthält immer alle Artikel, auch bereits gekaufte, unabhängig von den aktiven Filtern. Nach dem Drucken bleiben die Filter und der aktuelle Modus erhalten. Mit **Artikel auswählen** können Sie mehreren Artikeln einen Supermarkt zuweisen oder entfernen, sie neu sortieren oder gesammelt löschen.

Im Kalender **Aufgaben** können Smartphone-Nutzer einen Wochentag auswählen und nur dessen Aufgaben anzeigen; auf dem Desktop bleibt die ganze Woche sichtbar. Unter **Zeitpläne** wählen Sie Profil und Thermostat, bearbeiten die Zeitfenster der einzelnen Tage und speichern. Auf dem Smartphone wird jeweils ein Tag angezeigt, auf dem Desktop die gesamte Wochenmatrix.

## 9. Globale Suche, Schnell hinzufügen und Medikamentenbestand

Mit **Hinzufügen** in der oberen Leiste können Sie einen Einkauf, eine Aufgabe, ein Medikament oder eine Wartung anlegen, ohne die Seite zu wechseln. Die aktuell geöffnete Ansicht aktualisiert ihre Liste nach dem Speichern. Für die Schnelleingabe eines Medikaments sind Name, Packungsablauf, Menge und Einheit erforderlich; weitere Angaben können Sie im Medikamenteneintrag ergänzen.

Verwenden Sie **Suchen** oder **Strg+K** (⌘K auf dem Mac), um Geräte, Rezepte, Medikamente, Aufgaben und Handbücher zu finden. Geben Sie mindestens zwei Zeichen ein; die Ergebnisse sind nach Typ gruppiert und öffnen den passenden Bereich. Das Benachrichtigungszentrum zeigt **Bereich öffnen**, wenn eine Meldung mit einer internen Ressource verknüpft ist.

Für Essensvorschläge können Sie **3, 7 oder 14 Tage** und 1 bis 20 Personen wählen. Prüfen Sie vor der Erfassung des Verzehrs die skalierten Zutatenmengen.

Therapien benötigen eine numerische Dosis und eine Einheit, die der ausgewählten Packung entspricht. **Eingenommen** speichert die Einnahme und zieht den Bestand in einer einzigen Datenbanktransaktion ab; **Nicht eingenommen** verändert den Bestand nicht. Bei unzureichendem Bestand bleibt die Einnahme offen. Ältere Pläne müssen von einem Administrator oder Operator bearbeitet werden, um eine strukturierte Dosis hinzuzufügen, bevor **Eingenommen** bestätigt werden kann. Dies sind organisatorische Erinnerungen und keine Dosierungsanweisungen.
