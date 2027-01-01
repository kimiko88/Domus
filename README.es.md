# Domus 🏠

> Centro domótico autoalojado, local-first y centrado en la privacidad, diseñado para Raspberry Pi 4.

**Leer este README en:** [English](README.md) · [Italiano](README.it.md) · [Français](README.fr.md) · **Español** · [Deutsch](README.de.md) · [Русский](README.ru.md)

Domus reúne automatizaciones, dispositivos, energía y tareas del hogar. El núcleo funciona en la red local; los servicios en la nube son opcionales y requieren configuración explícita.

## Funciones principales

- Automatizaciones locales con disparadores, condiciones, acciones, escenas y simulación no destructiva.
- Dispositivos e integraciones mediante MQTT, Zigbee2MQTT, ESPHome, descubrimiento LAN y adaptadores compatibles.
- Energía y clima con historial, tarifas, cargas flexibles y análisis por estancia; las estimaciones se distinguen de los datos verificados.
- Gestión familiar con roles, invitaciones, tareas domésticas, mantenimiento, notificaciones y registro de auditoría.
- Despensa y recetas con importación JSON y planificación de comidas; el consumo muestra las cantidades adaptadas a los comensales antes de descontar existencias.
- Lista de la compra compartida con modo tienda, progreso, impresión completa, selección múltiple y orden persistente.
- Calendarios semanales de tareas y clima adaptados al móvil, con selección de un día cada vez; sugerencias de comidas configurables para 3, 7 o 14 días.
- Acción global **Añadir** para compras, tareas, medicamentos y mantenimiento; búsqueda global de dispositivos, recetas, medicamentos, tareas y manuales.
- Terapias vinculadas al inventario: la confirmación de una toma y el descuento del envase se realizan en una única transacción, con control de unidad y existencias.
- Botiquín y terapias con seguimiento de caducidades y registro organizativo de tomas.
- Paginación en el servidor para recetas, despensa, medicamentos, gastos, tareas y auditoría: 10, 25 o 100 filas por página.
- Interfaz adaptable en italiano, inglés, francés, español, alemán y ruso.

Las funciones que dependen de hardware, proveedores, credenciales o modelos de IA solo están disponibles después de configurarlos. Revise las limitaciones antes de confiar en una actuación automática.

## Instalación rápida

Linux / Raspberry Pi OS:

    git clone https://github.com/domus-hub/domus.git
    cd domus
    sudo ./deployments/scripts/install.sh

Docker Compose:

    docker compose -f deployments/docker/docker-compose.yml up -d --build

Abra http://localhost:8080. Para desarrollo local se necesita Go 1.23+ y Node.js 20+; ejecute make run para el backend y npm install y npm run dev desde web para el frontend.

## Colecciones grandes y planificación de comidas

Las vistas de Recetas, Despensa, Medicamentos, Gastos, Tareas y Auditoría cargan páginas limitadas. Elija 10, 25 o 100 filas; las búsquedas y filtros compatibles se aplican en el servidor. El planificador no carga todo el catálogo al abrirse: busca después de introducir dos caracteres, espera 250 ms desde la última tecla y muestra como máximo diez resultados. En móviles, las recetas se muestran en una columna y las acciones se apilan.

## Idiomas y documentación

La interfaz web admite seis idiomas: italiano, inglés, francés, español, alemán y ruso. La selección se guarda en el navegador.

- [README en inglés](README.md) · [italiano](README.it.md) · [francés](README.fr.md) · [alemán](README.de.md) · [ruso](README.ru.md)
- Guías rápidas: [español](docs/QUICK-START.es.md) · [italiano](docs/QUICK-START.md) · [inglés](docs/QUICK-START.en.md) · [francés](docs/QUICK-START.fr.md) · [alemán](docs/QUICK-START.de.md) · [ruso](docs/QUICK-START.ru.md)
- [Índice de documentación](docs/README.md)
- [Manual completo de usuario (italiano)](docs/USER-MANUAL.md)
- [Contrato de la API de paginación](docs/PAGINATION.md)
- [Esquema JSON de importación de recetas](docs/schemas/recipe-import-v1.schema.json)
- [Documentación interactiva de la API](http://localhost:8080/docs)

Las guías rápidas están traducidas a los seis idiomas. El manual detallado y los documentos técnicos conservan el idioma indicado en cada archivo; la guía integrada y el recorrido inicial están disponibles en los seis idiomas.

Licencia MIT. Consulte [CHANGELOG.md](CHANGELOG.md) y el [estado de fiabilidad](docs/operations/phase-0-reliability.md).
