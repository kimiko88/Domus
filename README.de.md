# Domus 🏠

> Ein selbst gehosteter, lokaler und datenschutzorientierter Smart-Home-Hub für Raspberry Pi 4.

**Dieses README auf:** [English](README.md) · [Italiano](README.it.md) · [Français](README.fr.md) · [Español](README.es.md) · **Deutsch** · [Русский](README.ru.md)

Domus vereint Automatisierungen, Geräte, Energie und Aufgaben im Haushalt. Der Kern läuft im lokalen Netzwerk; Cloud-Dienste sind optional und müssen ausdrücklich konfiguriert werden.

## Funktionen

- Lokale Automatisierungen mit Auslösern, Bedingungen, Aktionen, Szenen und nicht-destruktiver Simulation.
- Geräte und Integrationen über MQTT, Zigbee2MQTT, ESPHome, LAN-Erkennung und kompatible Adapter.
- Energie und Klima mit Verlauf, Tarifen, flexiblen Verbrauchern und Raumanalysen; Schätzungen werden von verifizierten Daten getrennt.
- Haushaltsverwaltung mit Rollen, Einladungen, Aufgaben, Wartung, Benachrichtigungen und Audit-Protokoll.
- Vorrat und Rezepte mit JSON-Import und Essensplanung; vor dem Verbrauch zeigt Domus die auf die Personenzahl skalierten Zutatenmengen.
- Gemeinsame Einkaufsliste mit Einkaufsmodus, Fortschritt, vollständigem Ausdruck, Mehrfachauswahl und dauerhaft gespeicherter Sortierung.
- Mobile Wochenkalender für Aufgaben und Klima mit Tagesauswahl auf schmalen Bildschirmen; Essensvorschläge für 3, 7 oder 14 Tage.
- Globale Aktion **Hinzufügen** für Einkäufe, Aufgaben, Medikamente und Wartung; globale Suche in Geräten, Rezepten, Medikamenten, Aufgaben und Handbüchern.
- Therapien mit Bestandsabgleich: Einnahmebestätigung und Packungsabzug erfolgen atomar, mit Einheitenprüfung und Schutz vor Teilbuchungen bei unzureichendem Bestand.
- Medikamentenschrank und Therapien mit Ablaufdaten und organisatorischer Einnahmedokumentation.
- Serverseitige Paginierung für Rezepte, Vorrat, Medikamente, Ausgaben, Aufgaben und Audit: 10, 25 oder 100 Einträge pro Seite.
- Responsive Oberfläche auf Italienisch, Englisch, Französisch, Spanisch, Deutsch und Russisch.

Funktionen, die Hardware, Anbieter, Zugangsdaten oder KI-Modelle benötigen, stehen erst nach entsprechender Konfiguration bereit. Prüfen Sie die Einschränkungen, bevor Sie automatische Aktionen verwenden.

## Schnellinstallation

Linux / Raspberry Pi OS:

    git clone https://github.com/domus-hub/domus.git
    cd domus
    sudo ./deployments/scripts/install.sh

Docker Compose:

    docker compose -f deployments/docker/docker-compose.yml up -d --build

Öffnen Sie http://localhost:8080. Für die lokale Entwicklung werden Go 1.23+ und Node.js 20+ benötigt. Starten Sie make run für das Backend sowie npm install und npm run dev im Verzeichnis web für das Frontend.

## Große Listen und Essensplanung

Die Ansichten für Rezepte, Vorrat, Medikamente, Ausgaben, Aufgaben und Audit laden begrenzte Seiten. Wählen Sie 10, 25 oder 100 Einträge; unterstützte Suchen und Filter werden serverseitig angewendet. Der Essensplaner lädt beim Öffnen nicht das gesamte Rezeptarchiv: Die Suche startet ab zwei Zeichen, wartet 250 ms nach der letzten Eingabe und liefert höchstens zehn Treffer. Auf schmalen Bildschirmen wird das Rezept-Raster einspaltig und Kartenaktionen werden untereinander angeordnet.

## Sprachen und Dokumentation

Die Weboberfläche unterstützt sechs Sprachen: Italienisch, Englisch, Französisch, Spanisch, Deutsch und Russisch. Die Auswahl wird im Browser gespeichert.

- [README Englisch](README.md) · [Italienisch](README.it.md) · [Französisch](README.fr.md) · [Spanisch](README.es.md) · [Russisch](README.ru.md)
- Schnellstart: [Deutsch](docs/QUICK-START.de.md) · [Italienisch](docs/QUICK-START.md) · [Englisch](docs/QUICK-START.en.md) · [Französisch](docs/QUICK-START.fr.md) · [Spanisch](docs/QUICK-START.es.md) · [Russisch](docs/QUICK-START.ru.md)
- [Dokumentationsindex](docs/README.md)
- [Vollständiges Benutzerhandbuch (Italienisch)](docs/USER-MANUAL.md)
- [API-Vertrag für Paginierung](docs/PAGINATION.md)
- [JSON-Schema für Rezeptimport](docs/schemas/recipe-import-v1.schema.json)
- [Interaktive API-Dokumentation](http://localhost:8080/docs)

Die Schnellstart-Anleitungen sind in allen sechs Sprachen verfügbar. Das ausführliche Handbuch und die technischen Dokumente bleiben in der jeweils angegebenen Sprache; die integrierte Hilfe und der Rundgang sind in allen sechs Sprachen verfügbar.

MIT-Lizenz. Siehe [CHANGELOG.md](CHANGELOG.md) und [Zuverlässigkeitsstatus](docs/operations/phase-0-reliability.md).
