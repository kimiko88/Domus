package com.domus.app.data.repository

import com.domus.app.data.mdns.MdnsDiscoveryEngine
import com.domus.app.data.network.DomusApiClient
import com.domus.app.data.network.DualTransportManager
import com.domus.app.data.network.HubEndpointPolicy
import com.domus.app.data.storage.TokenStorage
import com.domus.app.domain.model.AuthSession
import com.domus.app.domain.model.ServerConnection
import com.domus.app.domain.model.TransportMode
import com.domus.app.domain.repository.AuthRepository
import com.domus.app.domain.repository.ConnectionRepository
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow

class DefaultConnectionRepository(
    private val mdnsEngine: MdnsDiscoveryEngine,
    private val transportManager: DualTransportManager,
    private val tokenStorage: TokenStorage
) : ConnectionRepository {

    override val connectionFlow: Flow<ServerConnection> = transportManager.connectionFlow

    override suspend fun discoverLocalHub(timeoutMs: Long): String? {
        // mDNS is unauthenticated: return the candidate for the pairing UI
        // only. It is saved (trusted) after the user confirms the hub
        // certificate fingerprint and logs in; never auto-saved here.
        return mdnsEngine.discoverLocalHub(timeoutMs)?.httpsBaseUrl
    }

    override suspend fun connect(targetMode: TransportMode?): Result<Unit> {
        val mode = targetMode ?: TransportMode.LOCAL_LAN
        val token = tokenStorage.getToken()

        val stored = when (mode) {
            TransportMode.REMOTE_TLS -> tokenStorage.getRemoteEndpoint()
            else -> tokenStorage.getLocalEndpoint() ?: tokenStorage.getRemoteEndpoint()
        }
        val endpoint = HubEndpointPolicy.normalizeSecureEndpoint(stored)
            ?: return Result.failure(
                IllegalStateException(
                    "Nessun hub accoppiato: scopri o inserisci l'indirizzo HTTPS dell'hub e conferma la sua impronta TLS."
                )
            )

        transportManager.connect(mode, endpoint, token)
        return Result.success(Unit)
    }

    override suspend fun disconnect() {
        transportManager.disconnect()
    }

    override suspend fun setEndpoints(localAddress: String?, remoteAddress: String?) {
        // Only secure endpoints are ever persisted; cleartext LAN URLs are dropped.
        HubEndpointPolicy.normalizeSecureEndpoint(localAddress)?.let { tokenStorage.saveLocalEndpoint(it) }
        HubEndpointPolicy.normalizeSecureEndpoint(remoteAddress)?.let { tokenStorage.saveRemoteEndpoint(it) }
    }

    override fun getCurrentConnection(): ServerConnection {
        return transportManager.connectionFlow.value
    }
}

class DefaultAuthRepository(
    private val apiClient: DomusApiClient,
    private val tokenStorage: TokenStorage,
    private val connectionRepository: ConnectionRepository
) : AuthRepository {

    private val _sessionFlow = MutableStateFlow(AuthSession())
    override val sessionFlow: Flow<AuthSession> = _sessionFlow.asStateFlow()

    override suspend fun login(username: String, password: String, twoFactorCode: String?): Result<AuthSession> {
        val activeUrl = HubEndpointPolicy.normalizeSecureEndpoint(
            connectionRepository.getCurrentConnection().activeUrl
                ?: tokenStorage.getLocalEndpoint()
                ?: tokenStorage.getRemoteEndpoint()
        ) ?: return Result.failure(
            IllegalStateException("Nessun endpoint HTTPS configurato: accoppia prima l'hub.")
        )

        val res = apiClient.login(activeUrl, username, password, twoFactorCode)
        if (res.isSuccess) {
            val session = res.getOrThrow()
            tokenStorage.saveToken(session.token)
            _sessionFlow.value = session
            // Reconnect transport with newly acquired token
            connectionRepository.connect(connectionRepository.getCurrentConnection().mode)
            return Result.success(session)
        }
        return res
    }

    override suspend fun logout() {
        tokenStorage.clear()
        _sessionFlow.value = AuthSession()
        connectionRepository.disconnect()
    }

    override suspend fun getSavedToken(): String? {
        return tokenStorage.getToken()
    }

    override suspend fun restoreSession(): AuthSession {
        val token = tokenStorage.getToken()
        val session = if (!token.isNullOrBlank()) {
            val endpoint = HubEndpointPolicy.normalizeSecureEndpoint(
                tokenStorage.getLocalEndpoint() ?: tokenStorage.getRemoteEndpoint()
            )
            if (endpoint == null) {
                // No paired secure endpoint: keep the token, stay logged out
                // rather than probing a guessed/cleartext address.
                _sessionFlow.value = AuthSession()
                return AuthSession()
            }
            val validation = apiClient.validateSession(endpoint, token)
            validation.getOrElse { error ->
                val statusCode = (error as? com.domus.app.data.network.ApiHttpException)?.statusCode
                if (statusCode == 401 || statusCode == 403) {
                    // Only an explicit authentication/authorization rejection
                    // invalidates the persisted credential. Network and server
                    // errors are transient and must not force a new login.
                    tokenStorage.saveToken(null)
                }
                AuthSession()
            }
        } else AuthSession()
        _sessionFlow.value = session
        return session
    }
}
