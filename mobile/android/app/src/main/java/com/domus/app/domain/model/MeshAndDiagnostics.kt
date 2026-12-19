package com.domus.app.domain.model

import androidx.compose.ui.graphics.Color
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

@Serializable
data class MeshNodeDto(
    val id: String,
    val name: String,
    @SerialName("protocol") val protocolType: String,
    val type: String = "end_device",
    val lqi: Int = 200,
    val battery: Int? = null,
    @SerialName("parent_id") val parentId: String? = null
)

@Serializable
data class MeshTopologyDto(
    @SerialName("protocol") val protocolType: String? = null,
    val nodes: List<MeshNodeDto> = emptyList()
)

@Serializable
data class SystemHealthDto(
    val status: String = "ok",
    val version: String? = "Domus Core 1.0",
    @SerialName("uptime_s") val uptimeSeconds: Long? = 0,
    val database: String? = "healthy"
)

data class MeshNodeDiagnostic(
    val id: String,
    val name: String,
    val room: String,
    val protocolType: String, // "Zigbee 3.0", "Thread / Matter", "Z-Wave Plus", "BLE Proxy"
    val lqi: Int, // 0-255
    val rssi: Int? = null, // dBm when measured; null = unknown
    val batteryLevel: Int? = null,
    val isRouter: Boolean = false
) {
    val signalQuality: String
        get() = when {
            rssi == null -> "Sconosciuto"
            rssi >= -60 -> "Eccellente"
            rssi >= -75 -> "Buono"
            rssi >= -85 -> "Accettabile"
            else -> "Critico"
        }

    val signalColor: Color
        get() = when {
            rssi == null -> Color(0xFF94A3B8)
            rssi >= -60 -> Color(0xFF10B981)
            rssi >= -75 -> Color(0xFF06B6D4)
            rssi >= -85 -> Color(0xFFF59E0B)
            else -> Color(0xFFEF4444)
        }
}
