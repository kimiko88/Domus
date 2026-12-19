package com.domus.app.domain.model

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import java.util.UUID

@Serializable
data class AutomationTrigger(
    val id: String = UUID.randomUUID().toString(),
    val platform: String = "time", // "time", "state", "sun", "geofence", "event"
    @SerialName("entity_key") val entityKey: String? = null,
    val from: String? = null,
    val to: String? = null,
    val at: String? = null, // "HH:mm:ss"
    @SerialName("event_type") val eventType: String? = null,
    @SerialName("for_seconds") val forSeconds: Int? = null
) {
    val displayTitle: String
        get() = when (platform) {
            "time" -> "Orario: ${at ?: "07:30"}"
            "sun" -> "Alba / Tramonto"
            "state" -> "${entityKey ?: "Sensore"} diventa ${to ?: "attivo"}"
            "geofence" -> "Presenza: ${eventType ?: "Uscita/Ingresso"}"
            else -> "Evento: $platform"
        }

    val displayIcon: String
        get() = when (platform) {
            "time" -> "⏰"
            "sun" -> "☀️"
            "state" -> "🚶"
            "geofence" -> "📍"
            else -> "⚡"
        }
}

@Serializable
data class AutomationCondition(
    val id: String = UUID.randomUUID().toString(),
    val condition: String = "state", // "state", "time", "numeric_state"
    @SerialName("entity_key") val entityKey: String? = null,
    val state: String? = null,
    val after: String? = null,
    val before: String? = null
) {
    val displayTitle: String
        get() = when (condition) {
            "state" -> "${entityKey ?: "Entità"} è '${state ?: "on"}'"
            "time" -> when {
                after != null && before != null -> "Tra le $after e le $before"
                after != null -> "Dopo le $after"
                before != null -> "Prima delle $before"
                else -> "Fascia oraria"
            }
            else -> "Condizione: $condition"
        }

    val displayIcon: String
        get() = when (condition) {
            "state" -> "🛡️"
            "time" -> "⏳"
            else -> "⚙️"
        }
}

@Serializable
data class AutomationAction(
    val id: String = UUID.randomUUID().toString(),
    val type: String = "service", // "service", "delay", "scene"
    val service: String? = "turn_on", // "turn_on", "turn_off", "set_temperature", "notify"
    @SerialName("target_entity_key") val targetEntityKey: String? = null,
    val params: Map<String, String>? = null
) {
    val displayTitle: String
        get() {
            val target = targetEntityKey ?: "Dispositivo"
            return when (service) {
                "turn_on" -> "Accendi / Attiva $target"
                "turn_off" -> "Spegni / Disattiva $target"
                "set_temperature" -> {
                    val t = params?.get("temperature") ?: "20"
                    "Imposta clima a $t°C su $target"
                }
                "notify" -> "Invia notifica: \"${params?.get("message") ?: "Avviso Domus"}\""
                else -> "${service ?: "Azione"} -> $target"
            }
        }

    val displayIcon: String
        get() = when (service) {
            "turn_on" -> "🔌"
            "turn_off" -> "⭕"
            "set_temperature" -> "🌡️"
            "notify" -> "🔔"
            else -> "▶️"
        }
}

@Serializable
data class AutomationRule(
    val id: String = UUID.randomUUID().toString(),
    val name: String,
    val description: String? = null,
    val enabled: Boolean = true,
    val triggers: List<AutomationTrigger> = emptyList(),
    val conditions: List<AutomationCondition> = emptyList(),
    val actions: List<AutomationAction> = emptyList(),
    @SerialName("execution_mode") val executionMode: String = "single",
    @SerialName("last_run_at") val lastRunAt: String? = null,
    @SerialName("last_status") val lastStatus: String? = null
) {
}
