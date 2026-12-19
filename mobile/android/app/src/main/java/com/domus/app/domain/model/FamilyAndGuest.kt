package com.domus.app.domain.model

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import java.util.UUID

enum class UserAccessRole(val displayName: String, val description: String, val icon: String) {
    ADMIN(
        "Amministratore",
        "Accesso completo a tutti i dispositivi, allarmi, impostazioni e backup.",
        "🔑"
    ),
    FAMILY(
        "Membro Famiglia",
        "Controllo di tutta la casa e allarme. Nessun accesso a impostazioni di sistema.",
        "👥"
    ),
    CHILD(
        "Bambino",
        "Controllo limitato alla camera da letto e salotto. Allarme e serrature bloccati.",
        "👶"
    ),
    GUEST(
        "Ospite Temporaneo",
        "Accesso limitato alle stanze selezionate, con scadenza temporale automatica.",
        "🎟️"
    )
}

data class DomusUserAccount(
    val id: String = UUID.randomUUID().toString(),
    var name: String,
    var role: UserAccessRole,
    var allowedRooms: List<String> = emptyList(),
    var canDisarmAlarm: Boolean = false,
    var canViewCameras: Boolean = false,
    var expiresAtMillis: Long? = null
) {
}

@Serializable
data class FamilyMemberDto(
    val id: String,
    val username: String,
    val email: String? = null,
    val role: String? = "family",
    val enabled: Boolean? = true,
    @SerialName("created_at") val createdAt: String? = null
)

@Serializable
data class FamilyMembersResponseDto(
    val members: List<FamilyMemberDto> = emptyList(),
    val total: Int? = null
)

@Serializable
data class FamilyInviteDto(
    val id: String,
    // Present only in the create response; list endpoints never return it
    // (invites are hashed at rest).
    val token: String? = null,
    val role: String,
    @SerialName("expires_at") val expiresAt: String? = null,
    @SerialName("invite_url") val inviteUrl: String? = null
)

@Serializable
data class FamilyInvitesResponseDto(
    val invites: List<FamilyInviteDto> = emptyList(),
    val total: Int? = null
)

@Serializable
data class CreateInviteRequestDto(
    val role: String,
    @SerialName("expires_in_hours") val expiresInHours: Int
)
