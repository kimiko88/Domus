# Domus — Guide de démarrage quotidien

> Pour les membres du foyer et les administrateurs. Consultez le [manuel complet (italien)](USER-MANUAL.md) pour l’installation, les procédures avancées et les limites.

## 1. Navigation

Après connexion, le Tableau de bord est l’écran d’accueil. Le menu regroupe les fonctions dans Vue d’ensemble, Maison et famille, Appareils et espaces, Automatisations et médias, Système et sécurité. Sur téléphone, la barre inférieure donne accès au Tableau de bord, aux Médicaments, aux Tâches, à la Liste de courses et au Menu.

## 2. Grandes listes

Les vues **Recettes, Garde-manger, Médicaments, Dépenses, Tâches et Audit** sont paginées. Choisissez **10, 25 ou 100** éléments par page et utilisez la recherche et les filtres. Le total correspond à tous les résultats du filtre, pas seulement à la page affichée. Les filtres restent actifs lors du changement de page.

La pagination limite les données transférées et affichées. Elle ne supprime aucun historique. La Liste de courses partagée ne fait pas partie des listes paginées mentionnées ici.

## 3. Garde-manger, recettes et repas

1. Dans **Garde-manger et recettes**, enregistrez les aliments, quantités, unités, dates limites et seuils de stock.
2. Dans l’onglet Recettes, créez une recette ou choisissez **Importer JSON**. Le format est domus.recipe-import, version 1, avec 1 à 50 recettes par fichier. Consultez le [modèle](../web/public/templates/recipe-import.template.json), l'[exemple](examples/recipe-import.example.json) et le [schéma](schemas/recipe-import-v1.schema.json). Les titres en double et les champs inconnus sont refusés.
3. Les titres doivent aussi être uniques par rapport aux recettes déjà enregistrées.
4. Ouvrez **Planifier les repas** et indiquez le nombre de personnes.
5. Le planificateur ne charge pas tout le catalogue à l’ouverture : saisissez au moins deux caractères et choisissez parmi dix résultats maximum.
6. Vérifiez les ingrédients manquants et la liste de courses proposée, puis confirmez uniquement les repas souhaités avec **Ajouter au calendrier**.

La recherche utilise un délai d’environ 250 ms après la saisie. Les suggestions ne créent pas automatiquement de plans et ne consomment pas le stock. Le stock diminue uniquement après l’enregistrement de la consommation du repas. Le détail du repas adapte les quantités au nombre de personnes prévu ; avant toute déduction, une confirmation affiche les ingrédients et quantités concernés. Sur petit écran, les cartes recettes sont sur une seule colonne et leurs boutons sont empilés.

## 4. Médicaments et thérapies

Enregistrez le nom, la date d’expiration, le lot et les conditions de conservation ; vérifiez les informations sur l’emballage. Les traitements nécessitent une dose numérique et une unité identique à celle de la boîte. Lorsque le membre affecté confirme **Pris**, Domus enregistre la prise et déduit le stock dans une seule transaction ; **Non pris** ne modifie pas le stock. Si le stock est insuffisant, la prise reste en attente. Un administrateur ou un opérateur doit compléter les anciens plans avant de confirmer **Pris**. Domus est un outil de rappel organisationnel, pas un substitut à une prescription ou à un avis médical.

## 5. Tâches, dépenses et audit

- **Tâches :** utilisez la liste pour filtrer et paginer. Le calendrier est une vue distincte. La rotation de l’assignation est manuelle et tient compte des membres éligibles.
- **Dépenses :** recherchez par texte et appliquez les filtres disponibles. Le tableau est paginé et conserve la recherche lors du changement de page.
- **Audit :** réservé aux administrateurs. La pagination affiche les entrées récentes, le numéro de page et le total.
- **Liste de courses :** partagée avec les membres autorisés et synchronisée en temps réel ; elle ne fait pas partie des listes paginées ci-dessus.

## 6. Notifications, appareils et automatisations

Activez les notifications du navigateur et les préférences pertinentes. Leur livraison nécessite une configuration VAPID valide sur le serveur. En cas d’appareil inaccessible, vérifiez l’alimentation, le réseau, l’intégration et la dernière mise à jour. Avant d’activer une automatisation, examinez déclencheurs, conditions, actions et appareils ciblés. Les simulations n’envoient pas de commandes réelles.

## 7. Langue, sauvegarde et aide

L’interface est disponible en italien, anglais, français, espagnol, allemand et russe. Changez la langue dans la barre supérieure ou les Paramètres ; le choix est enregistré dans le navigateur.

Pour les sauvegardes, restaurations, diagnostics et paramètres, consultez le [manuel complet (italien)](USER-MANUAL.md). API interactive : /docs. Voir [PAGINATION.md](PAGINATION.md) pour le contrat de pagination.

## 8. Courses en magasin et calendriers hebdomadaires

Dans la **Liste de courses**, activez le **Mode courses** au supermarché : seuls les articles restant à acheter sont mis en avant, vous pouvez les cocher et suivre la progression. Les articles achetés restent dans une section séparée et peuvent être rétablis. Les étiquettes de magasin restent informatives et ne filtrent pas la liste dans ce mode.

**Imprimer la liste** inclut tous les articles, y compris ceux déjà achetés, quels que soient les filtres actifs. Les filtres et le mode de l’écran sont conservés après l’impression. Avec **Sélectionner des articles**, vous pouvez attribuer ou retirer un magasin, réorganiser plusieurs articles ou les supprimer en bloc.

Dans le calendrier des **Tâches**, sur téléphone choisissez un jour de la semaine pour afficher uniquement ses activités ; sur ordinateur toute la semaine reste visible. Dans **Programmations**, choisissez un profil et un thermostat, modifiez les plages horaires de chaque jour et enregistrez. Sur téléphone, sélectionnez un jour à la fois ; sur ordinateur, la matrice complète reste affichée.

## 9. Recherche globale, ajout rapide et stock des médicaments

Utilisez **Ajouter** dans la barre supérieure pour créer rapidement un achat, une tâche, un médicament ou une intervention de maintenance sans changer de page. La section déjà ouverte actualise sa liste après l’enregistrement. La saisie rapide d’un médicament demande son nom, la date d’expiration de la boîte, la quantité et l’unité ; complétez les autres informations dans la fiche du médicament.

Utilisez **Rechercher** ou **Ctrl+K** (⌘K sur Mac) pour rechercher des appareils, recettes, médicaments, tâches et manuels. Saisissez au moins deux caractères ; les résultats sont regroupés par type et ouvrent la section correspondante. Le centre de notifications affiche **Ouvrir la section** lorsqu’une alerte est liée à une ressource interne.

Les suggestions de repas proposent un horizon de **3, 7 ou 14 jours** et de 1 à 20 personnes. Avant d’enregistrer un repas comme consommé, vérifiez les quantités d’ingrédients recalculées.

Les traitements nécessitent une dose numérique et une unité identique à celle de la boîte sélectionnée. Confirmer **Pris** enregistre la prise et déduit le stock dans une seule transaction ; **Non pris** ne modifie pas le stock. Si le stock est insuffisant, la prise reste en attente. Les anciens plans doivent être modifiés par un administrateur ou un opérateur pour ajouter une dose structurée avant de pouvoir confirmer **Pris**. Il s’agit de rappels organisationnels, pas d’instructions de dosage.
