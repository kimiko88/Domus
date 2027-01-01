# Domus — Guía rápida de uso diario

> Para miembros del hogar y administradores. Consulte el [manual completo (italiano)](USER-MANUAL.md) para instalación, procedimientos avanzados y limitaciones.

## 1. Navegación

Después de iniciar sesión se muestra el Panel. El menú agrupa las funciones en Resumen, Casa y familia, Dispositivos y espacios, Automatizaciones y medios, y Sistema y seguridad. En el móvil, la barra inferior ofrece accesos al Panel, Medicamentos, Tareas, Lista de la compra y Menú.

## 2. Listas grandes

Las vistas de **Recetas, Despensa, Medicamentos, Gastos, Tareas y Auditoría** están paginadas. Elija **10, 25 o 100** elementos por página y utilice la búsqueda y los filtros. El total representa todos los resultados que cumplen los filtros, no solo la página actual. Los filtros se mantienen al cambiar de página.

La paginación limita los registros transferidos y mostrados. No elimina el historial. La Lista de la compra compartida no forma parte de las colecciones paginadas indicadas aquí.

## 3. Despensa, recetas y comidas

1. En **Despensa y Recetas**, registre alimentos, cantidades, unidades, fechas de caducidad y umbrales mínimos.
2. En la pestaña Recetas, cree una receta o elija **Importar JSON**. El formato es domus.recipe-import, versión 1, con 1–50 recetas por archivo. Consulte la [plantilla](../web/public/templates/recipe-import.template.json), el [ejemplo](examples/recipe-import.example.json) y el [esquema](schemas/recipe-import-v1.schema.json). Se rechazan títulos duplicados y campos desconocidos.
3. Los títulos también deben ser únicos respecto a las recetas ya guardadas.
4. Abra **Planificar comidas** e indique el número de personas.
5. El planificador no carga todo el catálogo al abrirse: escriba al menos dos caracteres y elija entre un máximo de diez resultados.
6. Revise los ingredientes que faltan y la lista sugerida; confirme solo las comidas deseadas con **Añadir al calendario**.

La búsqueda espera aproximadamente 250 ms después de dejar de escribir. Las sugerencias no crean planes ni consumen existencias automáticamente. El stock solo disminuye al registrar el consumo de la comida. El detalle del menú adapta las cantidades al número de comensales; antes de descontar existencias, una confirmación muestra los ingredientes y cantidades que se consumirán. En pantallas estrechas, las recetas se muestran en una columna y los botones se apilan.

## 4. Medicamentos y terapias

Registre nombre, caducidad, lote y conservación; compruebe los datos del envase. Las terapias requieren una dosis numérica y una unidad igual a la del envase. Cuando el familiar asignado confirma **Tomado**, Domus registra la toma y descuenta existencias en una sola transacción; **No tomado** no cambia el inventario. Si no hay existencias suficientes, la toma queda pendiente. Un administrador u operador debe completar los planes antiguos antes de poder confirmar **Tomado**. Domus es un recordatorio organizativo, no sustituye una receta ni las indicaciones sanitarias.

## 5. Tareas, finanzas y auditoría

- **Tareas:** use la vista de lista para filtrar y paginar. El calendario es una vista distinta. La rotación de asignación es manual y tiene en cuenta a los miembros elegibles.
- **Gastos:** busque por texto y aplique los filtros disponibles. La tabla está paginada y conserva la búsqueda al cambiar de página.
- **Auditoría:** disponible para administradores. La paginación muestra entradas recientes, página y total.
- **Lista de la compra:** compartida con miembros autorizados y sincronizada en tiempo real; no forma parte de las colecciones paginadas anteriores.

## 6. Notificaciones, dispositivos y automatizaciones

Active las notificaciones del navegador y las preferencias pertinentes. La entrega requiere una configuración VAPID válida en el servidor. Si un dispositivo no responde, compruebe alimentación, red, integración y última actualización. Antes de activar una automatización, revise disparadores, condiciones, acciones y dispositivos de destino. Las simulaciones no envían comandos reales.

## 7. Idioma, copias de seguridad y ayuda

La interfaz está disponible en italiano, inglés, francés, español, alemán y ruso. Cambie el idioma desde la barra superior o Ajustes; la selección se guarda en el navegador.

Para copias de seguridad, restauración, diagnóstico y configuración, consulte el [manual completo (italiano)](USER-MANUAL.md). API interactiva: /docs. Consulte [PAGINATION.md](PAGINATION.md) para el contrato de paginación.

## 8. Compra en tienda y calendarios semanales

En la **Lista de la compra**, activa el **Modo compra** cuando estés en el supermercado: verás primero los artículos pendientes, podrás marcarlos y seguir el progreso. Los artículos comprados permanecen en una sección separada y se pueden restaurar. Las etiquetas de supermercado son informativas y no filtran la lista en este modo.

**Imprimir lista** incluye todos los artículos, también los ya comprados, independientemente de los filtros activos. La pantalla conserva sus filtros y modo después de imprimir. Con **Seleccionar artículos** puedes asignar o quitar un supermercado, reordenar varios artículos o eliminarlos en bloque.

En el calendario de **Tareas**, desde el móvil elige un día de la semana para ver solo sus actividades; en escritorio se mantiene visible toda la semana. En **Programaciones**, elige un perfil y termostato, modifica las franjas horarias de cada día y guarda. En móvil se selecciona un día cada vez; en escritorio se muestra la matriz semanal completa.

## 9. Búsqueda global, añadido rápido e inventario de medicamentos

Usa **Añadir** en la barra superior para crear rápidamente una compra, una tarea, un medicamento o un mantenimiento sin cambiar de página. La sección abierta actualiza su lista después de guardar. La entrada rápida de medicamentos requiere nombre, caducidad del envase, cantidad y unidad; completa los demás datos en la ficha del medicamento.

Usa **Buscar** o **Ctrl+K** (⌘K en Mac) para buscar dispositivos, recetas, medicamentos, tareas y manuales. Escribe al menos dos caracteres; los resultados se agrupan por tipo y abren la sección correspondiente. El centro de notificaciones muestra **Abrir sección** cuando un aviso está vinculado a un recurso interno.

Las sugerencias de comidas permiten elegir **3, 7 o 14 días** y de 1 a 20 personas. Antes de registrar una comida como consumida, revisa las cantidades de ingredientes ajustadas.

Las terapias requieren una dosis numérica y una unidad igual a la del envase seleccionado. Confirmar **Tomado** registra la toma y descuenta existencias en una sola transacción; **No tomado** no modifica el inventario. Si no hay existencias suficientes, la toma queda pendiente. Un administrador u operador debe editar los planes antiguos para añadir una dosis estructurada antes de poder confirmar **Tomado**. Son recordatorios organizativos, no instrucciones de dosificación.
