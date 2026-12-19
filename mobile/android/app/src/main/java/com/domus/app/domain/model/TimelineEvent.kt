package com.domus.app.domain.model

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import java.text.SimpleDateFormat
import java.util.*

enum class TimelineCategory(val title: String, val icon: String) {
    ALL("Tutti", "📋"),
    SECURITY("Sicurezza", "🛡️"),
    ACCESS("Accessi", "🚪"),
    CLIMATE_AND_LIGHTS("Luci & Clima", "💡"),
    ENERGY("Energia", "⚡")
}

@Serializable
data class TimelineEvent(
    val id: String = UUID.randomUUID().toString(),
    @SerialName("entity_id") val entityId: String,
    @SerialName("entity_name") val entityName: String,
    val domain: String,
    val state: String,
    val message: String,
    @SerialName("context_type") val contextType: String = "user", // "user", "automation", "system"
    @SerialName("context_name") val contextName: String? = null,
    val timestamp: Long = System.currentTimeMillis()
) {
    val category: TimelineCategory
        get() = when (domain) {
            "alarm_control_panel", "camera", "binary_sensor" -> TimelineCategory.SECURITY
            "lock", "cover" -> TimelineCategory.ACCESS
            "light", "climate" -> TimelineCategory.CLIMATE_AND_LIGHTS
            "sensor" -> if (entityId.contains("power") || entityId.contains("energy") || entityId.contains("potenza")) {
                TimelineCategory.ENERGY
            } else {
                TimelineCategory.SECURITY
            }
            else -> TimelineCategory.SECURITY
        }

    val formattedTime: String
        get() {
            val sdf = SimpleDateFormat("HH:mm", Locale.getDefault())
            return sdf.format(Date(timestamp))
        }
}
