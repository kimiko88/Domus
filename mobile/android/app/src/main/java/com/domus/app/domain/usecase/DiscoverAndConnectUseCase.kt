package com.domus.app.domain.usecase

import com.domus.app.domain.model.ServerConnection
import com.domus.app.domain.model.TransportMode
import com.domus.app.domain.repository.ConnectionRepository

class DiscoverAndConnectUseCase(
    private val connectionRepository: ConnectionRepository
) {
    suspend operator fun invoke(
        preferLocal: Boolean = true,
        discoveryTimeoutMs: Long = 1500L
    ): Result<ServerConnection> {
        if (preferLocal) {
            // A discovered hub is an unauthenticated mDNS hint: it is only
            // connected to if it is already the paired (saved, fingerprint-
            // confirmed) endpoint. First-time pairing happens in the login
            // UI with explicit user confirmation, never silently here with
            // a bearer token attached.
            val paired = connectionRepository.getCurrentConnection().activeUrl
            val localHub = connectionRepository.discoverLocalHub(discoveryTimeoutMs)
            if (localHub != null && paired != null && localHub == paired) {
                val connectResult = connectionRepository.connect(TransportMode.LOCAL_LAN)
                if (connectResult.isSuccess) {
                    return Result.success(connectionRepository.getCurrentConnection())
                }
            } else {
                // Already-paired endpoint may still be reachable without mDNS.
                val connectResult = connectionRepository.connect(TransportMode.LOCAL_LAN)
                if (connectResult.isSuccess) {
                    return Result.success(connectionRepository.getCurrentConnection())
                }
            }
        }

        // Fallback to Remote
        val remoteResult = connectionRepository.connect(TransportMode.REMOTE_TLS)
        return if (remoteResult.isSuccess) {
            Result.success(connectionRepository.getCurrentConnection())
        } else {
            Result.failure(remoteResult.exceptionOrNull() ?: Exception("Impossibile connettersi né in locale né da remoto"))
        }
    }
}
