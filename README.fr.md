# Domus 🏠

> Hub domotique auto-hébergé, local-first et respectueux de la vie privée, conçu pour Raspberry Pi 4.

**Lire ce README en :** [English](README.md) · [Italiano](README.it.md) · **Français** · [Español](README.es.md) · [Deutsch](README.de.md) · [Русский](README.ru.md)

Domus rassemble automatisations, appareils, énergie et tâches du foyer. Le cœur fonctionne sur le réseau local ; les services cloud sont facultatifs et nécessitent une configuration explicite.

## Fonctionnalités

- Automatisations locales avec déclencheurs, conditions, actions, scènes et simulation sans effet réel.
- Appareils et intégrations via MQTT, Zigbee2MQTT, ESPHome, découverte LAN et adaptateurs compatibles.
- Énergie et climat : historique, tarifs, charges flexibles et analyses par pièce ; les estimations sont distinctes des données vérifiées.
- Gestion du foyer avec rôles, invitations, tâches, maintenance, notifications et journal d’audit.
- Garde-manger et recettes avec import JSON, planification des repas et aperçu des quantités adaptées aux convives avant consommation.
- Liste de courses partagée avec mode magasin, progression, impression complète, sélection multiple et réorganisation persistante.
- Calendriers hebdomadaires des tâches et du climat adaptés au mobile, avec sélection d’un jour à la fois ; suggestions de repas sur 3, 7 ou 14 jours.
- Action globale **Ajouter** pour les courses, tâches, médicaments et maintenances ; recherche globale des appareils, recettes, médicaments, tâches et manuels.
- Thérapies liées au stock : confirmation de prise et déduction de la boîte dans une transaction unique, avec contrôle d’unité et de quantité disponible.
- Armoire à médicaments et thérapies avec suivi des dates et journal organisationnel des prises.
- Pagination côté serveur pour recettes, garde-manger, médicaments, dépenses, tâches et audit : 10, 25 ou 100 lignes par page.
- Interface responsive en italien, anglais, français, espagnol, allemand et russe.

Les fonctions dépendant d’un matériel, d’un fournisseur, d’identifiants ou de modèles IA ne sont disponibles qu’après configuration. Vérifiez leurs limites avant d’activer un contrôle automatique.

## Installation rapide

Linux / Raspberry Pi OS :

    git clone https://github.com/domus-hub/domus.git
    cd domus
    sudo ./deployments/scripts/install.sh

Docker Compose :

    docker compose -f deployments/docker/docker-compose.yml up -d --build

Ouvrez http://localhost:8080. Pour le développement local, il faut Go 1.23+ et Node.js 20+ ; lancez make run pour le backend, puis npm install et npm run dev dans le dossier web.

## Grandes listes et planification des repas

Les vues Recettes, Garde-manger, Médicaments, Dépenses, Tâches et Audit chargent des pages limitées. Choisissez 10, 25 ou 100 lignes ; les recherches et filtres pris en charge sont appliqués côté serveur. Le planificateur ne charge pas tout le catalogue à son ouverture : la recherche commence à deux caractères, attend 250 ms après la saisie et renvoie au maximum dix résultats. Sur les petits écrans, les recettes s’affichent sur une colonne et les actions des cartes sont empilées.

## Langues et documentation

L’interface web prend en charge six langues : italien, anglais, français, espagnol, allemand et russe. Le choix est enregistré dans le navigateur.

- [README anglais](README.md) · [italien](README.it.md) · [espagnol](README.es.md) · [allemand](README.de.md) · [russe](README.ru.md)
- Guides rapides : [français](docs/QUICK-START.fr.md) · [italien](docs/QUICK-START.md) · [anglais](docs/QUICK-START.en.md) · [espagnol](docs/QUICK-START.es.md) · [allemand](docs/QUICK-START.de.md) · [russe](docs/QUICK-START.ru.md)
- [Index de la documentation](docs/README.md)
- [Manuel utilisateur complet (italien)](docs/USER-MANUAL.md)
- [Contrat API de pagination](docs/PAGINATION.md)
- [Schéma JSON d’import des recettes](docs/schemas/recipe-import-v1.schema.json)
- [Documentation API interactive](http://localhost:8080/docs)

Les guides rapides sont traduits dans les six langues. Le manuel détaillé et les documents techniques conservent la langue indiquée dans chaque fichier ; le guide intégré et le parcours de découverte sont disponibles dans les six langues.

Licence MIT. Voir [CHANGELOG.md](CHANGELOG.md) et [l’état de fiabilité](docs/operations/phase-0-reliability.md).
