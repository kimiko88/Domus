# Domus — Everyday Quick Start

> For household members and administrators. See the [full user manual (Italian)](USER-MANUAL.md) for installation details, advanced procedures and limitations.

## 1. Navigation

After signing in, the Dashboard is the home screen. The navigation groups features into Overview, Home & Family, Devices & Spaces, Automations & Media, and System & Security. On phones, the bottom bar links to Dashboard, Medicines, Chores, Shopping List and Menu; other sections remain in the menu.

## 2. Large lists and collections

The **Cookbook, Pantry, Medicines, Expenses, Chores and Audit** views are paginated. Choose **10, 25 or 100** entries per page and use search and filters to narrow results. The total count reflects all matching records, not just the current page. Active filters remain in effect when you change pages.

Pagination limits the number of records transferred and displayed at once. It does not delete historical records, and the shared Shopping List is not one of the paginated collections described here.

## 3. Pantry, recipes and meals

1. In **Pantry & Cookbook**, record food, quantities, units, expiry dates and low-stock thresholds.
2. In the Cookbook tab, create recipes or select **Import JSON**. The format is domus.recipe-import, version 1; each file contains 1–50 recipes. Use the [template](../web/public/templates/recipe-import.template.json), [example](examples/recipe-import.example.json) and [schema](schemas/recipe-import-v1.schema.json). Duplicate titles and unknown fields are rejected.
3. Recipe titles must also be unique against recipes already stored in your instance.
4. Open **Plan Meals** and set the number of people.
5. The planner does not preload the full cookbook when opened: enter at least two characters and select from at most ten matching results.
6. Review missing ingredients and the suggested shopping list. Confirm only the meals you want with **Add to Calendar**.

Recipe search uses an approximately 250 ms debounce. Suggestions do not create meal plans or consume pantry stock automatically. Stock is reduced only when you record meal consumption. Meal details scale ingredient quantities to the planned number of people; before stock is deducted, a confirmation lists the ingredients and quantities to be consumed. On narrow screens, recipe cards use one column and their action buttons stack vertically.

## 4. Medicines and therapies

Record the medicine name, expiry date, batch and storage information; verify all details against the package. Therapies can be assigned to a family member, who records **Taken** or **Not taken**. The action stores the result, time and responding user, but **does not automatically decrement inventory**. Package consumption is a separate action. Domus is an organizational reminder, not a substitute for medical instructions or prescriptions.

## 5. Chores, finance and audit

- **Chores:** use the list view to filter and paginate. The calendar and list are separate views. Assignment rotation is manual and considers eligible family members.
- **Expenses:** search by text and apply available filters. The table is paginated and retains the search when moving between pages.
- **Audit:** available to administrators. Pagination shows recent entries with page and total metadata; the view does not edit log records.
- **Shopping List:** shared with authorized household members and synchronized in real time; it is not part of the paginated collections listed above.

## 6. Notifications, devices and automations

Enable browser notifications and the relevant notification preferences. Delivery requires valid VAPID configuration on the server. If a device is unreachable, check power, network, integration status and last update. Before enabling an automation, review its triggers, conditions, actions and target devices. Simulations do not send real device commands.

## 7. Language, backup and help

The interface is available in Italian, English, French, Spanish, German and Russian. Change the language from the top bar or Settings; the choice is stored in the browser.

For backup, restore, diagnostics and configuration, see the [full user manual (Italian)](USER-MANUAL.md). Interactive API docs: /docs. See [PAGINATION.md](PAGINATION.md) for the pagination contract.

## 8. In-store shopping and weekly calendars

In the **Shopping List**, turn on **Shopping mode** when you are at the store. It focuses on items still to buy, lets you check them off and shows progress. Purchased items stay in a separate section and can be restored. Supermarket labels remain informational and do not filter the list in this mode.

**Print list** always includes every item, including purchased ones, regardless of the active filters. Your screen filters and mode remain unchanged after printing. Use **Select items** to assign or clear a supermarket, reorder several items, or delete them in bulk.

In the **Chores** calendar, phone users can select a weekday to focus on that day's tasks; desktop keeps the full week visible. In **Schedules**, choose a profile and thermostat, edit each day's time slots and save. On phones, select one day at a time; desktop shows the full weekly matrix.

## 9. Global search, quick add and medicine stock

Use **Add** in the top bar to quickly create a shopping item, chore, medicine or maintenance record without changing pages. The section already open refreshes after saving. Quick medicine entry requires a name, package expiry, quantity and unit; complete any other product details from the medicine record.

Use **Search** or **Ctrl+K** (⌘K on Mac) to search devices, recipes, medicines, chores and manuals. Enter at least two characters; results are grouped by type and open the relevant section. The notification center shows **Open section** when an alert is linked to an internal resource.

Meal suggestions let you choose **3, 7 or 14 days** and 1–20 people. Before recording a meal as consumed, review the scaled ingredient quantities.

Therapies require a numeric dose and a unit matching the selected package. Confirming **Taken** records the intake and deducts stock in one database transaction; **Not taken** does not change stock. When stock is insufficient, the intake remains pending. Older plans must be edited by an administrator or operator to add a structured dose before **Taken** can be confirmed. These are organizational reminders, not dosage instructions.
